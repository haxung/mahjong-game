package riichi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"

	api "mahjong/pkg/engineapi"
)

const RuleVersion = "v1.0.0"
const engineSchema = "riichi/v1.0.0"
const EngineVersion = "v1.0.0"

type Engine struct{ digest string }

var _ api.Engine = (*Engine)(nil)

// NewEngine binds the implementation to the caller-supplied rule source manifest digest.
func NewEngine(artifactDigest string) (*Engine, error) {
	b, err := hex.DecodeString(artifactDigest)
	if err != nil || len(b) != 32 || artifactDigest != hex.EncodeToString(b) {
		return nil, engineError("INVALID_CONFIG")
	}
	return &Engine{digest: artifactDigest}, nil
}
func engineError(code string) error { return &api.Error{Code: code} }
func (e *Engine) Describe() api.Descriptor {
	return api.Descriptor{ImplementationID: "riichi/" + RuleVersion, DealProtocol: api.DealProtocol, EngineID: "riichi", EngineVersion: EngineVersion, ArtifactDigest: e.digest, APIVersion: api.Version, StateVersion: engineSchema, EventVersion: engineSchema, ViewVersion: engineSchema, MinSeats: 4, MaxSeats: 4, ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)}
}
func emptyObject(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return false
	}
	return len(m) == 0
}
func (e *Engine) Normalize(raw json.RawMessage) (api.RuleSpec, error) {
	if !emptyObject(raw) {
		return api.RuleSpec{}, engineError("INVALID_CONFIG")
	}
	config := json.RawMessage(`{}`)
	hash := api.Digest(config)
	return api.RuleSpec{RulesetID: Ruleset, RulesetVersion: RuleVersion, Config: config, ConfigHash: hash, MatchKey: Ruleset + ":" + RuleVersion + ":" + hash, SeatCount: 4, InitializationSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)}, nil
}

type discard struct {
	Tile                TileID
	Called, Declaration bool
}
type tableMeld struct {
	Meld          Meld
	From, Discard int
}
type player struct {
	Hand                                          []TileID
	Melds                                         []tableMeld
	Discards                                      []discard
	Riichi, Double, Ippatsu, Temporary, Permanent bool
	Draws                                         int
	Drawn                                         int
	Rinshan                                       bool
	Responsibility                                map[string]int
}
type action struct {
	Kind      string
	Tiles     []TileID
	MeldIndex int
}
type pending struct {
	Kind      string
	Seat      int
	Tile      TileID
	Tiles     []TileID
	MeldIndex int
	Riichi    bool
}
type decision struct {
	Number     uint64
	Generation uint64
	Actors     [4]bool
	Choices    [4]*action
}
type handResult struct {
	Settlement     *SettlementBreakdown `json:"settlement,omitempty"`
	HandID, Reason string
	Winners        []int
	Scores         []Evaluation
	Tenpai         [4]bool
	Reveal         [4]bool
	WinningTile    *TileID
}
type tableState struct {
	FinalSettlement                             *SettlementBreakdown `json:"final_settlement,omitempty"`
	Version                                     string
	Session                                     string
	Seats                                       [4]api.SeatID
	Initial                                     [4]int
	Revision                                    uint64
	HandNumber, HandSerial, Dealer, Honba, Pool int
	Points                                      [4]int
	Wall                                        Wall
	Players                                     [4]player
	Turn                                        int
	Phase                                       string
	Interrupted                                 bool
	Indicators, DelayedIndicators               int
	Revealed                                    [5]bool
	KanOwners                                   []int
	Decision                                    decision
	Pending                                     *pending
	Sequence                                    uint64
	Result                                      *handResult
	Final                                       []Standing
	NextDealer, NextHandNumber, NextHonba       int
	Robbed                                      *TileID
	LastInput                                   string
}

func (s *tableState) id(kind string) string {
	return fmt.Sprintf("%s/%s/%d", s.Session, kind, s.Sequence)
}
func (s *tableState) handID() string { return fmt.Sprintf("%s/hand/%d", s.Session, s.HandSerial) }
func (s *tableState) melds(seat int) []Meld {
	out := make([]Meld, len(s.Players[seat].Melds))
	for i, m := range s.Players[seat].Melds {
		out[i] = m.Meld
	}
	return out
}
func (s *tableState) seat(id api.SeatID) int {
	for i, v := range s.Seats {
		if v == id {
			return i
		}
	}
	return -1
}
func strictJSON(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return engineError("CORRUPT_STATE")
	}
	return nil
}
func cloneState(s *tableState) (*tableState, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var n tableState
	if err = json.Unmarshal(b, &n); err != nil {
		return nil, err
	}
	return &n, nil
}
func checkedState(v api.State) (*tableState, error) {
	s, ok := v.(*tableState)
	if !ok || s == nil || s.validate() != nil {
		return nil, engineError("CORRUPT_STATE")
	}
	return s, nil
}
func (s *tableState) validate() error {
	bad := func() error { return engineError("CORRUPT_STATE") }
	if s.Version != RuleVersion || s.Session == "" || s.Revision == 0 || s.Dealer < 0 || s.Dealer > 3 || s.Turn < 0 || s.Turn > 3 || s.HandNumber < 0 || s.HandNumber > 7 || s.HandSerial < 1 || s.Honba < 0 || s.Honba > 10000 || s.Pool < 0 || s.Pool > 100 || s.Indicators < 1 || s.Indicators > 5 || s.DelayedIndicators < 0 || s.Indicators+s.DelayedIndicators != 1+len(s.KanOwners) || len(s.KanOwners) > 4 {
		return bad()
	}
	if s.Result != nil {
		r := s.Result
		winnerMask := [4]bool{}
		if len(r.Winners) != len(r.Scores) || len(r.Winners) > 3 {
			return bad()
		}
		for _, seat := range r.Winners {
			if seat < 0 || seat > 3 || winnerMask[seat] {
				return bad()
			}
			winnerMask[seat] = true
		}
		if r.WinningTile != nil && !r.WinningTile.Valid() {
			return bad()
		}
		switch r.Reason {
		case "tsumo", "ron":
			if len(r.Winners) == 0 || r.Reveal != winnerMask || r.WinningTile == nil || r.Reason == "tsumo" && len(r.Winners) != 1 {
				return bad()
			}
		case "exhaustive", "nagashi":
			if r.Reveal != r.Tenpai || r.WinningTile != nil {
				return bad()
			}
		case "kyuushu":
			n := 0
			for _, v := range r.Reveal {
				if v {
					n++
				}
			}
			if n != 1 || len(r.Winners) != 0 {
				return bad()
			}
		case "four_winds", "four_riichi", "four_kans":
			if r.Reveal != [4]bool{} || len(r.Winners) != 0 {
				return bad()
			}
		default:
			return bad()
		}
	}
	if s.Phase == "ended" {
		expected, err := FinalStandings(s.Points, s.Pool, s.Initial)
		if err != nil || s.Pool != 0 || !reflect.DeepEqual(expected, s.Final) {
			return bad()
		}
	} else if len(s.Final) != 0 {
		return bad()
	}
	revealed := 0
	for i, v := range s.Revealed {
		if v {
			if i > len(s.KanOwners) {
				return bad()
			}
			revealed++
		}
	}
	if !s.Revealed[0] || revealed != s.Indicators {
		return bad()
	}
	seenSeats := map[api.SeatID]bool{}
	initial := [4]bool{}
	total := s.Pool * 1000
	for i, id := range s.Seats {
		if id == "" || len(id) > 128 || seenSeats[id] || s.Initial[i] < 0 || s.Initial[i] > 3 || initial[s.Initial[i]] || s.Points[i] < -1000000 || s.Points[i] > 1000000 || s.Points[i]%100 != 0 {
			return bad()
		}
		seenSeats[id] = true
		initial[s.Initial[i]] = true
		total += s.Points[i]
	}
	if total != 100000 || s.Wall.validate() != nil {
		return bad()
	}
	var owned [136]bool
	add := func(t TileID) bool {
		if !t.Valid() || owned[t] {
			return false
		}
		owned[t] = true
		return true
	}
	references := [4]map[int]bool{}
	for i := range references {
		references[i] = map[int]bool{}
	}
	kanCounts := [4]int{}
	for seat, p := range s.Players {
		expected := 13 - 3*len(p.Melds)
		if s.Phase == "turn" && seat == s.Turn || s.Phase == "response" && s.Pending != nil && s.Pending.Kind != "discard" && s.Pending.Seat == seat || s.Result != nil && (s.Result.Reason == "tsumo" && slices.Contains(s.Result.Winners, seat) || s.Result.Reason == "kyuushu" && s.Result.Reveal[seat]) {
			expected++
		}
		if len(p.Hand) != expected || p.Double && !p.Riichi || p.Ippatsu && !p.Riichi || p.Permanent && !p.Riichi || p.Riichi && !closed(s.melds(seat)) {
			return bad()
		}
		for name, source := range p.Responsibility {
			if (name != "daisangen" && name != "daisuushii") || source < 0 || source > 3 || source == seat {
				return bad()
			}
		}
		if len(p.Melds) > 4 || len(p.Hand) > 14 || len(p.Discards) > 100 || p.Drawn < -1 || p.Drawn > 135 || p.Draws < 0 || p.Draws > 100 {
			return bad()
		}
		if p.Drawn >= 0 && !slices.Contains(p.Hand, TileID(p.Drawn)) {
			return bad()
		}
		for _, t := range p.Hand {
			if !add(t) {
				return bad()
			}
		}
		for _, m := range p.Melds {
			if len(m.Meld.Tiles) == 4 {
				kanCounts[seat]++
			}
			if validateMeld(m.Meld) != nil {
				return bad()
			}
			for _, t := range m.Meld.Tiles {
				if !add(t) {
					return bad()
				}
			}
			if m.Meld.Kind != ClosedKan {
				if m.From < 0 || m.From > 3 || m.From == seat || m.Discard < 0 || m.Discard >= len(s.Players[m.From].Discards) {
					return bad()
				}
				if references[m.From][m.Discard] {
					return bad()
				}
				references[m.From][m.Discard] = true
				d := s.Players[m.From].Discards[m.Discard]
				if !d.Called || !slices.Contains(m.Meld.Tiles, d.Tile) {
					return bad()
				}
			}
		}
		for _, d := range p.Discards {
			if !d.Tile.Valid() || !d.Called && !add(d.Tile) {
				return bad()
			}
		}
	}
	for seat, p := range s.Players {
		for index, d := range p.Discards {
			if d.Called != references[seat][index] {
				return bad()
			}
		}
	}
	if s.Wall.Replacements != len(s.KanOwners) {
		return bad()
	}
	for _, owner := range s.KanOwners {
		if owner < 0 || owner > 3 {
			return bad()
		}
		kanCounts[owner]--
	}
	if kanCounts != [4]int{} {
		return bad()
	}
	if s.Robbed != nil && !add(*s.Robbed) {
		return bad()
	}
	consumed := [136]bool{}
	for _, t := range s.Wall.Tiles[:s.Wall.Front] {
		consumed[t] = true
	}
	for _, t := range s.Wall.Tiles[s.Wall.Tail:122] {
		consumed[t] = true
	}
	if owned != consumed {
		return bad()
	}
	switch s.Phase {
	case "turn":
		for seat, actor := range s.Decision.Actors {
			if actor != (seat == s.Turn) || s.Decision.Choices[seat] != nil {
				return bad()
			}
		}
		if s.Result != nil {
			return bad()
		}
		if s.Pending != nil || !s.Decision.Actors[s.Turn] {
			return bad()
		}
	case "response":
		if s.Pending == nil || s.Pending.Seat < 0 || s.Pending.Seat > 3 || !s.Pending.Tile.Valid() {
			return bad()
		}
		if s.Result != nil {
			return bad()
		}
		for seat, actor := range s.Decision.Actors {
			if actor != (seat != s.Pending.Seat) {
				return bad()
			}
			if a := s.Decision.Choices[seat]; a != nil && a.Kind != "pass" && a.Kind != "ron" && a.Kind != "chi" && a.Kind != "pon" && a.Kind != "minkan" {
				return bad()
			}
		}
		switch s.Pending.Kind {
		case "discard":
			history := s.Players[s.Pending.Seat].Discards
			if len(history) == 0 || history[len(history)-1].Tile != s.Pending.Tile {
				return bad()
			}
		case "ankan", "kakan":
			if _, ok := without(s.Players[s.Pending.Seat].Hand, s.Pending.Tiles...); !ok {
				return bad()
			}
		default:
			return bad()
		}

	case "settlement", "ended":
		if s.Result == nil {
			return bad()
		}
	case "entropy":
		if s.Result == nil {
			return bad()
		}
	default:
		return bad()
	}
	if s.Phase == "turn" || s.Phase == "response" {
		if s.Decision.Number != s.Sequence || s.Sequence == 0 || s.Decision.Generation == 0 || s.Decision.Generation > s.Revision {
			return bad()
		}
	}
	return nil
}
func (e *Engine) Start(r api.StartRequest) (api.Transition, error) {
	spec, err := e.Normalize(r.Rules.Config)
	if err != nil || !reflect.DeepEqual(spec, r.Rules) || !emptyObject(r.Initialization) || len(r.Seats) != 4 || r.SessionID == "" || r.HandID != r.SessionID+"/hand/1" || len(r.SessionID) > 128 || len(r.RandomMaterial) != 32 {
		return api.Transition{}, engineError("INVALID_CONFIG")
	}
	s := &tableState{Version: RuleVersion, Session: r.SessionID, Revision: 1, HandSerial: 1, Indicators: 1, Points: [4]int{25000, 25000, 25000, 25000}}
	seen := map[api.SeatID]bool{}
	for _, id := range r.Seats {
		if id == "" || len(id) > 128 || seen[id] || string(id) == s.poolAccount() {
			return api.Transition{}, engineError("INVALID_CONFIG")
		}
		seen[id] = true
	}
	copy(s.Seats[:], r.Seats)
	seed := append([]byte("riichi/dealer/v1.0.0/"), r.RandomMaterial...)
	h := sha256.Sum256(seed)
	s.Dealer = int(h[0]) % 4
	for i := 0; i < 4; i++ {
		s.Initial[i] = (s.Dealer + i) % 4
	}
	if err = s.deal(r.RandomMaterial); err != nil {
		return api.Transition{}, err
	}
	t := api.Transition{BaseRevision: 0, NextRevision: 1, LifecycleChanges: []api.Lifecycle{{Kind: "session_started"}, {Kind: "hand_started", Progress: s.progress()}}}
	for i, id := range s.Seats {
		t.InitialAccounts = append(t.InitialAccounts, api.Account{ID: string(id), Unit: "points", Balance: int64(s.Points[i])})
	}
	t.InitialAccounts = append(t.InitialAccounts, api.Account{ID: s.poolAccount(), Unit: "points"})
	return e.commit(nil, s, t)
}
func (s *tableState) deal(seed []byte) error {
	w, err := NewWall(seed)
	if err != nil {
		return engineError("INVALID_PARAMETERS")
	}
	s.Wall = w
	s.Players = [4]player{}
	for i := range s.Players {
		s.Players[i].Drawn = -1
		s.Players[i].Responsibility = map[string]int{}
	}
	s.Robbed = nil
	s.Revealed = [5]bool{true}
	s.Interrupted = false
	s.Indicators = 1
	s.DelayedIndicators = 0
	s.KanOwners = nil
	s.Pending = nil
	s.Result = nil
	s.Final = nil
	s.Turn = s.Dealer
	for range 13 {
		for n := 0; n < 4; n++ {
			seat := (s.Dealer + n) % 4
			next, t, err := s.Wall.Draw()
			if err != nil {
				return err
			}
			s.Wall = next
			s.Players[seat].Hand = append(s.Players[seat].Hand, t)
		}
	}
	return s.draw(s.Dealer, false)
}
func (s *tableState) draw(seat int, rinshan bool) error {
	var tile TileID
	var err error
	if rinshan {
		s.Wall, tile, err = s.Wall.Rinshan()
	} else {
		s.Wall, tile, err = s.Wall.Draw()
	}
	if err != nil {
		return engineError("ENGINE_INVARIANT_BROKEN")
	}
	p := &s.Players[seat]
	p.Hand = append(p.Hand, tile)
	slices.Sort(p.Hand)
	p.Drawn = int(tile)
	p.Draws++
	p.Rinshan = rinshan
	p.Temporary = false
	s.Turn = seat
	s.Phase = "turn"
	s.Pending = nil
	s.openTurn()
	return nil
}
func (s *tableState) openTurn() {
	s.Sequence++
	s.Decision = decision{Number: s.Sequence, Generation: s.Revision}
	s.Decision.Actors[s.Turn] = true
}
func (s *tableState) poolAccount() string { return s.Session + "/riichi_pool" }
func (s *tableState) progress() *api.Progress {
	details := json.RawMessage(fmt.Sprintf(`{"honba":%d,"pool":%d,"hand_number":%d}`, s.Honba, s.Pool, s.HandNumber))
	return &api.Progress{HandID: s.handID(), Dealer: s.Seats[s.Dealer], RoundLabel: fmt.Sprintf("%d-%d", s.HandNumber/4+1, s.HandNumber%4+1), Details: details}
}

func (s *tableState) runtime() api.Runtime {
	switch s.Phase {
	case "turn", "response":
		var actors []api.SeatID
		for i, v := range s.Decision.Actors {
			if v && s.Decision.Choices[i] == nil {
				actors = append(actors, s.Seats[i])
			}
		}
		class := "turn"
		if s.Phase == "response" {
			class = "response"
		}
		return api.Runtime{Decisions: []api.Decision{{ID: s.id("decision"), Actors: actors, DeadlineClass: class}}}
	case "settlement":
		return api.Runtime{Continue: &api.Continuation{ID: s.id("continue"), DeadlineClass: "settlement"}}
	case "entropy":
		return api.Runtime{Entropy: &api.EntropyRequest{ID: s.id("entropy"), Size: 32, HandID: s.handID()}}
	}
	return api.Runtime{}
}

type checkpoint struct {
	Previous string
	State    json.RawMessage
}

func (e *Engine) commit(before, next *tableState, t api.Transition) (api.Transition, error) {
	if err := next.validate(); err != nil {
		return api.Transition{}, engineError("ENGINE_INVARIANT_BROKEN")
	}
	blob, err := e.Encode(next)
	if err != nil {
		return api.Transition{}, err
	}
	event := checkpoint{State: blob.Data}
	if before != nil {
		b, err := e.Encode(before)
		if err != nil {
			return api.Transition{}, err
		}
		event.Previous = b.Digest
	}
	data, err := json.Marshal(event)
	if err != nil {
		return api.Transition{}, err
	}
	t.NextState = next
	t.Runtime = next.runtime()
	t.Events = []api.Event{{Type: "riichi.checkpoint", Version: engineSchema, Data: data}}
	return t, nil
}
func (e *Engine) Encode(v api.State) (api.StateBlob, error) {
	s, err := checkedState(v)
	if err != nil {
		return api.StateBlob{}, err
	}
	return api.NewStateBlob(engineSchema, s)
}
func (e *Engine) Decode(b api.StateBlob) (api.State, error) {
	if b.Version != engineSchema {
		return nil, engineError("UNSUPPORTED_SCHEMA")
	}
	if !b.Valid(engineSchema) {
		return nil, engineError("CORRUPT_STATE")
	}
	var s tableState
	if strictJSON(b.Data, &s) != nil || s.validate() != nil {
		return nil, engineError("CORRUPT_STATE")
	}
	return &s, nil
}
func (e *Engine) Reduce(v api.State, event api.Event) (api.State, error) {
	if event.Version != engineSchema || event.Type != "riichi.checkpoint" {
		return nil, engineError("UNSUPPORTED_SCHEMA")
	}
	var c checkpoint
	if strictJSON(event.Data, &c) != nil {
		return nil, engineError("CORRUPT_STATE")
	}
	var s tableState
	if strictJSON(c.State, &s) != nil || s.validate() != nil {
		return nil, engineError("CORRUPT_STATE")
	}
	if v == nil {
		if c.Previous != "" || s.Revision != 1 {
			return nil, engineError("REVISION_MISMATCH")
		}
	} else {
		old, err := checkedState(v)
		if err != nil {
			return nil, err
		}
		b, err := e.Encode(old)
		if err != nil {
			return nil, err
		}
		if c.Previous != b.Digest || s.Revision != old.Revision+1 || s.Session != old.Session || s.Seats != old.Seats || s.Initial != old.Initial {
			return nil, engineError("REVISION_MISMATCH")
		}
	}
	return &s, nil
}
