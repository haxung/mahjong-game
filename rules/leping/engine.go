package leping

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"

	api "mahjong/pkg/engineapi"
)

const schema = "leping/v1.0.0"
const EngineVersion = "v1.0.0"

type Engine struct{ digest string }

var _ api.Engine = (*Engine)(nil)

func NewEngine(digest string) (*Engine, error) {
	b, err := hex.DecodeString(digest)
	if err != nil || len(b) != 32 || digest != hex.EncodeToString(b) {
		return nil, fault("INVALID_CONFIG")
	}
	return &Engine{digest}, nil
}
func fault(code string) error { return &api.Error{Code: code} }
func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fault("INVALID_PARAMETERS")
	}
	return nil
}

type config struct {
	Hands      int `json:"hands"`
	PaymentCap int `json:"payment_cap"`
}

func (e *Engine) Describe() api.Descriptor {
	return api.Descriptor{ImplementationID: "leping/v1.0.0", DealProtocol: api.DealProtocol, EngineID: "leping", EngineVersion: EngineVersion, ArtifactDigest: e.digest, APIVersion: api.Version, StateVersion: schema, EventVersion: schema, ViewVersion: schema, MinSeats: 4, MaxSeats: 4, ConfigSchema: json.RawMessage(`{"type":"object","properties":{"hands":{"enum":[16,24]},"payment_cap":{"type":"integer","minimum":1,"maximum":10000,"default":40}},"additionalProperties":false}`)}
}
func (e *Engine) Normalize(raw json.RawMessage) (api.RuleSpec, error) {
	c := config{Hands: 16, PaymentCap: DefaultPaymentCap}
	if len(raw) > 0 {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || strict(raw, &c) != nil {
			return api.RuleSpec{}, fault("INVALID_CONFIG")
		}
	}
	var fields map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return api.RuleSpec{}, fault("INVALID_CONFIG")
		}
		if bytes.Equal(bytes.TrimSpace(fields["hands"]), []byte("null")) || bytes.Equal(bytes.TrimSpace(fields["payment_cap"]), []byte("null")) {
			return api.RuleSpec{}, fault("INVALID_CONFIG")
		}
	}
	if (c.Hands != 16 && c.Hands != 24) || c.PaymentCap < 1 || c.PaymentCap > MaxPaymentCap {
		return api.RuleSpec{}, fault("INVALID_CONFIG")
	}
	b, err := json.Marshal(c)
	if err != nil {
		return api.RuleSpec{}, err
	}
	hash := api.Digest(b)
	return api.RuleSpec{RulesetID: Ruleset, RulesetVersion: RuleVersion, Config: b, ConfigHash: hash, MatchKey: Ruleset + ":" + RuleVersion + ":" + hash, SeatCount: 4, InitializationSchema: json.RawMessage(`{"type":"object","properties":{"dealer":{"type":"integer","minimum":0,"maximum":3}},"additionalProperties":false}`)}, nil
}

type riverTile struct {
	Tile   Tile
	Called bool
}
type player struct {
	Hand          []Tile
	Melds         []Meld
	River         []riverTile
	Drawn         int
	BonusDiscards int
	Draws         int
	BlockWin      bool
	MissedPon     [34]bool
	MissedWin     [34]bool
}
type action struct {
	Kind  string
	Tiles []Tile
	Meld  int
}
type pending struct {
	Kind string
	Seat int
	Tile Tile
	Meld int
}
type result struct {
	HandID    string         `json:"hand_id"`
	Reason    string         `json:"reason"`
	Winners   []int          `json:"winners"`
	Source    int            `json:"source"`
	Tile      *Tile          `json:"tile,omitempty"`
	Transfers []api.Transfer `json:"transfers"`
	Scores    []Evaluation   `json:"scores,omitempty"`
}
type state struct {
	PaymentCap                            int
	Version                               string
	Session                               string
	Seats                                 [4]api.SeatID
	Revision                              uint64
	Limit, Hand, Dealer, NextDealer, Turn int
	Points                                [4]int
	Wall                                  wall
	Players                               [4]player
	Phase                                 string
	Sequence, Generation                  uint64
	Actors                                [4]bool
	Choices                               [4]*action
	Pending                               *pending
	Interrupted                           bool
	KanTurn                               bool
	Result                                *result
	LastInput                             string
}

func next(seat int) int                 { return (seat + 3) % 4 }
func (s *state) id(kind string) string  { return fmt.Sprintf("%s/%s/%d", s.Session, kind, s.Sequence) }
func (s *state) handID() string         { return fmt.Sprintf("%s/hand/%d", s.Session, s.Hand) }
func (s *state) seat(id api.SeatID) int { return slices.Index(s.Seats[:], id) }
func (s *state) bonus() Type            { b, _ := NextBonus(s.Wall.indicator().Type()); return b }
func (s *state) progress() *api.Progress {
	return &api.Progress{HandID: s.handID(), Dealer: s.Seats[s.Dealer], RoundLabel: fmt.Sprintf("%d/%d", s.Hand, s.Limit)}
}
func (s *state) open(phase string, actors [4]bool) {
	s.Phase = phase
	s.Sequence++
	s.Generation = s.Revision
	s.Actors = actors
	s.Choices = [4]*action{}
}
func one(seat int) (a [4]bool) { a[seat] = true; return }
func (s *state) turn()         { s.open("turn", one(s.Turn)) }
func (s *state) responses() {
	var actors [4]bool
	for i := range actors {
		actors[i] = i != s.Pending.Seat
	}
	s.open("response", actors)
}
func (s *state) clearBlocks(seat int) {
	p := &s.Players[seat]
	p.BlockWin = false
	p.MissedPon = [34]bool{}
	p.MissedWin = [34]bool{}
}

// Calls clear skipped players here; the caller also clears its own limits on
// gaining the turn, even when it calls before the normal draw order returns.
func (s *state) advance(source, target int) {
	for i := next(source); i != target; i = next(i) {
		s.clearBlocks(i)
	}
}
func (s *state) draw(seat int, kan bool) error {
	var t Tile
	var err error
	if kan {
		s.Wall, t, err = s.Wall.supplement()
	} else {
		s.Wall, t, err = s.Wall.draw()
	}
	if err != nil {
		return err
	}
	s.clearBlocks(seat)
	p := &s.Players[seat]
	p.Hand = append(p.Hand, t)
	slices.Sort(p.Hand)
	p.Drawn = int(t)
	p.Draws++
	s.Turn = seat
	s.KanTurn = kan
	s.turn()
	return nil
}
func (s *state) deal(seed []byte) error {
	w, err := makeWall(seed, s.Dealer)
	if err != nil {
		return err
	}
	s.Wall = w
	s.Players = [4]player{}
	s.Result = nil
	s.Pending = nil
	s.Interrupted = false
	s.KanTurn = false
	for i := range s.Players {
		s.Players[i].Drawn = -1
	}
	take := func(seat, n int) error {
		for range n {
			nw, t, err := s.Wall.draw()
			if err != nil {
				return err
			}
			s.Wall = nw
			s.Players[seat].Hand = append(s.Players[seat].Hand, t)
		}
		return nil
	}
	for range 3 {
		for seat, n := s.Dealer, 0; n < 4; seat, n = next(seat), n+1 {
			if err := take(seat, 4); err != nil {
				return err
			}
		}
	}
	for seat, n := s.Dealer, 0; n < 4; seat, n = next(seat), n+1 {
		if err := take(seat, 1); err != nil {
			return err
		}
	}
	for i := range s.Players {
		slices.Sort(s.Players[i].Hand)
	}
	return s.draw(s.Dealer, false)
}
func (e *Engine) Start(r api.StartRequest) (api.Transition, error) {
	spec, err := e.Normalize(r.Rules.Config)
	if err != nil || !reflect.DeepEqual(spec, r.Rules) || len(r.Seats) != 4 || len(r.RandomMaterial) != 32 || r.SessionID == "" || len(r.SessionID) > 128 || r.HandID != r.SessionID+"/hand/1" {
		return api.Transition{}, fault("INVALID_CONFIG")
	}
	var init struct {
		Dealer *int `json:"dealer"`
	}
	if bytes.Equal(bytes.TrimSpace(r.Initialization), []byte("null")) || strict(r.Initialization, &init) != nil || (init.Dealer != nil && (*init.Dealer < 0 || *init.Dealer > 3)) {
		return api.Transition{}, fault("INVALID_CONFIG")
	}
	var c config
	if err := strict(spec.Config, &c); err != nil {
		return api.Transition{}, err
	}
	dealerDice := newStream(r.RandomMaterial, "leping/initial-dealer/v1.0.0/")
	dealer := (int(dealerDice.below(6)) + int(dealerDice.below(6)) + 1) % 4
	dealer = (4 - dealer) % 4
	if init.Dealer != nil {
		dealer = *init.Dealer
	}
	s := &state{Version: RuleVersion, Session: r.SessionID, Revision: 1, Limit: c.Hands, PaymentCap: c.PaymentCap, Hand: 1, Dealer: dealer}
	seen := map[api.SeatID]bool{}
	for i, id := range r.Seats {
		if id == "" || len(id) > 128 || seen[id] {
			return api.Transition{}, fault("INVALID_CONFIG")
		}
		seen[id] = true
		s.Seats[i] = id
	}
	if err := s.deal(r.RandomMaterial); err != nil {
		return api.Transition{}, err
	}
	t := api.Transition{NextRevision: 1, LifecycleChanges: []api.Lifecycle{{Kind: "session_started"}, {Kind: "hand_started", Progress: s.progress()}}}
	for _, id := range s.Seats {
		t.InitialAccounts = append(t.InitialAccounts, api.Account{ID: string(id), Unit: "points"})
	}
	return e.commit(nil, s, t)
}
func checked(v api.State) (*state, error) {
	s, ok := v.(*state)
	if !ok || s == nil || s.validate() != nil {
		return nil, fault("CORRUPT_STATE")
	}
	return s, nil
}
func clone(s *state) (*state, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var n state
	if err := strict(b, &n); err != nil {
		return nil, err
	}
	return &n, nil
}
func (s *state) runtime() api.Runtime {
	switch s.Phase {
	case "turn", "response", "kan_choice":
		var actors []api.SeatID
		for i, a := range s.Actors {
			if a && s.Choices[i] == nil {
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
		return api.Runtime{Entropy: &api.EntropyRequest{ID: s.id("entropy"), HandID: s.handID(), Size: 32}}
	}
	return api.Runtime{}
}
func (e *Engine) commit(old, s *state, t api.Transition) (api.Transition, error) {
	if s.validate() != nil {
		return api.Transition{}, fault("ENGINE_INVARIANT_BROKEN")
	}
	b, err := e.Encode(s)
	if err != nil {
		return api.Transition{}, err
	}
	c := checkpoint{State: b.Data}
	if old != nil {
		b, err := e.Encode(old)
		if err != nil {
			return api.Transition{}, err
		}
		c.Previous = b.Digest
	}
	data, err := json.Marshal(c)
	if err != nil {
		return api.Transition{}, err
	}
	t.NextState = s
	t.Runtime = s.runtime()
	t.Events = []api.Event{{Type: "leping.checkpoint", Version: schema, Data: data}}
	return t, nil
}

type checkpoint struct {
	Previous string
	State    json.RawMessage
}

func (e *Engine) Encode(v api.State) (api.StateBlob, error) {
	s, err := checked(v)
	if err != nil {
		return api.StateBlob{}, err
	}
	return api.NewStateBlob(schema, s)
}
func (e *Engine) Decode(b api.StateBlob) (api.State, error) {
	if b.Version != schema {
		return nil, fault("UNSUPPORTED_SCHEMA")
	}
	if !b.Valid(schema) {
		return nil, fault("CORRUPT_STATE")
	}
	var s state
	if strict(b.Data, &s) != nil || s.validate() != nil {
		return nil, fault("CORRUPT_STATE")
	}
	return &s, nil
}
func (e *Engine) Reduce(v api.State, event api.Event) (api.State, error) {
	if event.Version != schema || event.Type != "leping.checkpoint" {
		return nil, fault("UNSUPPORTED_SCHEMA")
	}
	var c checkpoint
	var s state
	if strict(event.Data, &c) != nil || strict(c.State, &s) != nil || s.validate() != nil {
		return nil, fault("CORRUPT_STATE")
	}
	if v == nil {
		if c.Previous != "" || s.Revision != 1 {
			return nil, fault("REVISION_MISMATCH")
		}
	} else {
		old, err := checked(v)
		if err != nil {
			return nil, err
		}
		b, err := e.Encode(old)
		if err != nil {
			return nil, err
		}
		if c.Previous != b.Digest || s.Revision != old.Revision+1 || s.Session != old.Session || s.Seats != old.Seats || s.Limit != old.Limit || s.PaymentCap != old.PaymentCap {
			return nil, fault("REVISION_MISMATCH")
		}
	}
	return &s, nil
}
