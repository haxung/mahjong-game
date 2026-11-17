package riichi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	api "mahjong/pkg/engineapi"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := NewEngine(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func startEngine(t *testing.T, e *Engine, seed byte) api.Transition {
	t.Helper()
	spec, err := e.Normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := api.StartRequest{SessionID: "session", HandID: "session/hand/1", Seats: []api.SeatID{"a", "b", "c", "d"}, Rules: spec, RandomMaterial: bytes.Repeat([]byte{seed}, 32)}
	out, err := e.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func inputFor(s *tableState) api.Input {
	in := api.Input{ID: fmt.Sprintf("input-%d", s.Revision), ExpectedRevision: s.Revision}
	switch s.Phase {
	case "turn", "response":
		in.Kind = "timeout"
		in.Timeout = &api.Timeout{DecisionID: s.id("decision"), Generation: s.Decision.Generation}
	case "settlement":
		in.Kind = "continue"
		in.ContinueID = s.id("continue")
	case "entropy":
		in.Kind = "entropy"
		in.Entropy = &api.Entropy{RequestID: s.id("entropy"), Material: bytes.Repeat([]byte{byte(s.HandSerial)}, 32)}
	}
	return in
}
func applyInput(t *testing.T, e *Engine, s *tableState, in api.Input) *tableState {
	t.Helper()
	before, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Handle(s, in)
	if err != nil {
		t.Fatalf("%s rev%d: %v", s.Phase, s.Revision, err)
	}
	after, err := e.Encode(s)
	if err != nil || !bytes.Equal(before.Data, after.Data) {
		t.Fatal("input mutated", err)
	}
	repeat, err := e.Handle(s, in)
	if err != nil || !reflect.DeepEqual(out, repeat) {
		t.Fatal("transition replay diverged", err)
	}
	next := out.NextState.(*tableState)
	reduced := api.State(s)
	for _, ev := range out.Events {
		reduced, err = e.Reduce(reduced, ev)
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := e.Encode(reduced)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.Encode(next)
	if err != nil || a.Digest != b.Digest {
		t.Fatal("reduce mismatch", err)
	}
	decoded, err := e.Decode(b)
	if err != nil || !reflect.DeepEqual(decoded, next) {
		t.Fatal("decode mismatch", err)
	}
	return next
}
func act(t *testing.T, e *Engine, s *tableState, seat int, kind string) *tableState {
	t.Helper()
	choices, err := s.legal(seat)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range choices {
		if a.Kind == kind {
			return applyInput(t, e, s, api.Input{ID: fmt.Sprintf("action-%d", s.Revision), ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: s.actionID(seat, i)}})
		}
	}
	t.Fatalf("%s not offered to %d in %s", kind, seat, s.Phase)
	return nil
}
func TestEngineCompleteSessionAndReplay(t *testing.T) {
	e := testEngine(t)
	for _, seed := range []byte{0, 1, 2} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			start := startEngine(t, e, seed)
			replay, err := e.Reduce(nil, start.Events[0])
			if err != nil || !reflect.DeepEqual(replay, start.NextState) {
				t.Fatal(err)
			}
			s := start.NextState.(*tableState)
			steps := 0
			for s.Phase != "ended" && steps < 4000 {
				in := inputFor(s)
				next := applyInput(t, e, s, in)
				s = next
				steps++
			}
			if s.Phase != "ended" || len(s.Final) != 4 {
				t.Fatal("session did not end", steps, s.Phase)
			}
			sum := 0
			for _, r := range s.Final {
				sum += r.ResultHundredths
			}
			if sum != 0 || s.Pool != 0 {
				t.Fatal(s.Final, s.Pool)
			}
		})
	}
}
func TestEngineObservationAndRejections(t *testing.T) {
	e := testEngine(t)
	s := startEngine(t, e, 3).NextState.(*tableState)
	pub, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil || len(pub.Private) != 0 || len(pub.Actions) != 0 {
		t.Fatal(pub, err)
	}
	var view publicView
	if err = json.Unmarshal(pub.Public, &view); err != nil {
		t.Fatal(err)
	}
	for _, p := range view.Players {
		if len(p.Hand) > 0 {
			t.Fatal("private hand exposed")
		}
	}
	for i, id := range s.Seats {
		obs, err := e.Observe(s, api.Viewer{SeatID: id})
		if err != nil {
			t.Fatal(err)
		}
		var private struct{ Hand []TileID }
		if err = json.Unmarshal(obs.Private, &private); err != nil || !slices.Equal(private.Hand, s.Players[i].Hand) {
			t.Fatal(err)
		}
		if i != s.Turn && len(obs.Actions) > 0 {
			t.Fatal("opponent actions")
		}
	}
	before, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	bad := inputFor(s)
	bad.ExpectedRevision++
	if _, err = e.Handle(s, bad); err == nil {
		t.Fatal("revision")
	}
	bad = inputFor(s)
	bad.Timeout.Generation++
	if _, err = e.Handle(s, bad); err == nil {
		t.Fatal("old timer")
	}
	after, err := e.Encode(s)
	if err != nil || !bytes.Equal(before.Data, after.Data) {
		t.Fatal("rejection mutated state")
	}
	blob := before
	blob.Version = "future"
	if _, err = e.Decode(blob); err == nil {
		t.Fatal("unknown version")
	}
	blob = before
	blob.Data = append(slices.Clone(blob.Data), ' ')
	if _, err = e.Decode(blob); err == nil {
		t.Fatal("digest corruption")
	}
	out, err := e.Handle(s, inputFor(s))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Reduce(nil, out.Events[0]); err == nil {
		t.Fatal("noninitial event accepted")
	}
	if _, err = e.Reduce(out.NextState, out.Events[0]); err == nil {
		t.Fatal("duplicate event accepted")
	}
}

// Scenarios allocate physical copies across all seats and construct a test-only
// wall whose consumed region exactly matches the supplied table inventory.
func scenario(t *testing.T, hands [4]string, turn int) *tableState {
	t.Helper()
	e := testEngine(t)
	s := startEngine(t, e, 9).NextState.(*tableState)
	s.Dealer = 0
	s.Initial = [4]int{0, 1, 2, 3}
	s.Turn = turn
	s.Players = [4]player{}
	s.Interrupted = true
	s.Sequence = 1
	s.Decision = decision{Number: 1, Generation: 1}
	s.Decision.Actors[turn] = true
	used := [136]bool{}
	for seat, notation := range hands {
		p := &s.Players[seat]
		p.Drawn = -1
		p.Draws = 1
		p.Responsibility = map[string]int{}
		if notation == "" {
			continue
		}
		parsed := tiles(t, notation)
		for _, want := range parsed {
			found := false
			for k := 0; k < 4; k++ {
				id := TileID(int(want.Type())*4 + k)
				if !used[id] && want.Red() == id.Red() {
					used[id] = true
					p.Hand = append(p.Hand, id)
					found = true
					break
				}
			}
			if !found {
				t.Fatal("fixture exceeds copies", want.Type())
			}
		}
	}
	for seat, notation := range hands {
		if notation != "" {
			continue
		}
		n := 13
		if seat == turn {
			n = 14
		}
		for id := TileID(0); len(s.Players[seat].Hand) < n && id < 136; id++ {
			if !used[id] {
				s.Players[seat].Hand = append(s.Players[seat].Hand, id)
				used[id] = true
			}
		}
	}
	s.Players[turn].Drawn = int(s.Players[turn].Hand[len(s.Players[turn].Hand)-1])
	for i := range s.Players {
		slices.Sort(s.Players[i].Hand)
	}
	rebuildWall(t, s)
	return s
}
func rebuildWall(t *testing.T, s *tableState) {
	t.Helper()
	owned := [136]bool{}
	consumed := []TileID{}
	add := func(id TileID) {
		if owned[id] {
			t.Fatal("duplicate fixture", id)
		}
		owned[id] = true
		consumed = append(consumed, id)
	}
	s.KanOwners = nil
	for seat, p := range s.Players {
		for _, id := range p.Hand {
			add(id)
		}
		for _, m := range p.Melds {
			for _, id := range m.Meld.Tiles {
				add(id)
			}
			if len(m.Meld.Tiles) == 4 {
				s.KanOwners = append(s.KanOwners, seat)
			}
		}
		for _, d := range p.Discards {
			if !d.Called {
				add(d.Tile)
			}
		}
	}
	if s.Robbed != nil {
		add(*s.Robbed)
	}
	k := len(s.KanOwners)
	s.Wall = Wall{Front: len(consumed) - k, Tail: 122 - k, Replacements: k}
	copy(s.Wall.Tiles[:s.Wall.Front], consumed[:s.Wall.Front])
	copy(s.Wall.Tiles[s.Wall.Tail:122], consumed[s.Wall.Front:])
	unused := []TileID{}
	for id := TileID(0); id < 136; id++ {
		if !owned[id] {
			unused = append(unused, id)
		}
	}
	n := copy(s.Wall.Tiles[s.Wall.Front:s.Wall.Tail], unused)
	copy(s.Wall.Tiles[122:], unused[n:])
	s.Indicators = 1 + k - s.DelayedIndicators
	s.Revealed = [5]bool{}
	for i := 0; i < s.Indicators; i++ {
		s.Revealed[i] = true
	}
	// Meld fixtures are assembled after the concealed hands. Intermediate
	// tables deliberately have fewer groups and are never sent to the engine.
	ready := true
	for seat, p := range s.Players {
		expected := 13 - 3*len(p.Melds)
		if seat == s.Turn {
			expected++
		}
		ready = ready && len(p.Hand) == expected
	}
	if ready {
		if err := s.validate(); err != nil {
			t.Fatal("invalid fixture", err)
		}
	}
}
func fixtureMeld(t *testing.T, s *tableState, seat, source int, kind MeldKind, notation string) {
	t.Helper()
	used := [136]bool{}
	for _, p := range s.Players {
		for _, id := range p.Hand {
			used[id] = true
		}
		for _, m := range p.Melds {
			for _, id := range m.Meld.Tiles {
				used[id] = true
			}
		}
		for _, d := range p.Discards {
			used[d.Tile] = true
		}
	}
	m := Meld{Kind: kind}
	for _, want := range tiles(t, notation) {
		found := false
		for k := 0; k < 4; k++ {
			id := TileID(int(want.Type())*4 + k)
			if !used[id] && want.Red() == id.Red() {
				m.Tiles = append(m.Tiles, id)
				used[id] = true
				found = true
				break
			}
		}
		if !found {
			t.Fatal("meld copies exhausted", notation)
		}
	}
	index := -1
	if kind != ClosedKan {
		index = len(s.Players[source].Discards)
		s.Players[source].Discards = append(s.Players[source].Discards, discard{Tile: m.Tiles[0], Called: true})
	}
	s.Players[seat].Melds = append(s.Players[seat].Melds, tableMeld{Meld: m, From: source, Discard: index})
}
func discardType(t *testing.T, e *Engine, s *tableState, seat int, typ TileType, riichi bool) *tableState {
	t.Helper()
	choices, err := s.legal(seat)
	if err != nil {
		t.Fatal(err)
	}
	kind := "discard"
	if riichi {
		kind = "riichi_discard"
	}
	for i, a := range choices {
		if a.Kind == kind && a.Tiles[0].Type() == typ {
			return applyInput(t, e, s, api.Input{ID: fmt.Sprintf("discard-%d", s.Revision), ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: s.actionID(seat, i)}})
		}
	}
	t.Fatal("discard not offered", seat, typ, kind)
	return nil
}
func TestResponsePermutationsAndRiichiRon(t *testing.T) {
	e := testEngine(t)
	base := scenario(t, [4]string{"111m222s333s44z123p", "123m123s789s55z46p", "456m456s789p66z46p", ""}, 0)
	// Put an unused 5p in the source's hand without changing cardinality.
	target := TileID(53)
	base.Players[0].Hand[0] = target
	base.Players[0].Drawn = int(target)
	slices.Sort(base.Players[0].Hand)
	base.Players[1].Riichi = true
	base.Players[2].Riichi = true
	base.Points[1] -= 1000
	base.Points[2] -= 1000
	base.Pool = 2
	rebuildWall(t, base)
	waiting := discardType(t, e, base, 0, 13, false)
	var expected *handResult
	var points [4]int
	for _, order := range [][3]int{{1, 2, 3}, {1, 3, 2}, {2, 1, 3}, {2, 3, 1}, {3, 1, 2}, {3, 2, 1}} {
		s := waiting
		for _, seat := range order {
			kind := "pass"
			if seat == 1 || seat == 2 {
				kind = "ron"
			}
			s = act(t, e, s, seat, kind)
		}
		if expected == nil {
			expected = s.Result
			points = s.Points
		}
		if !reflect.DeepEqual(expected, s.Result) || points != s.Points || s.Pool != 0 || !slices.Equal(s.Result.Winners, []int{1, 2}) {
			t.Fatal("arrival-order-dependent settlement", s.Result, s.Points)
		}
	}
}
func TestStrictRiichiKan(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{{"1111m234456p789s5z", true}, {"11112223334445m", false}} {
		h := tiles(t, tc.s)
		drawn := h[3]
		allowed, err := strictRiichiKan(h, nil, drawn)
		if err != nil || allowed != tc.want {
			t.Fatal(tc.s, allowed, err)
		}
	}
}
func TestRiichiEstablishmentAndIppatsu(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s11z23p9m", "", "", ""}, 0)
	s.Interrupted = false
	s = discardType(t, e, s, 0, 8, true)
	if s.Players[0].Riichi || s.Pool != 0 {
		t.Fatal("riichi established before ron window")
	}
	for _, seat := range []int{1, 2, 3} {
		s = act(t, e, s, seat, "pass")
	}
	if !s.Players[0].Riichi || !s.Players[0].Double || !s.Players[0].Ippatsu || s.Points[0] != 24000 || s.Pool != 1 {
		t.Fatal("riichi establishment", s.Players[0], s.Points, s.Pool)
	}
	// A later call or kan interrupts every player's ippatsu immediately.
	s.interrupt()
	if s.Players[0].Ippatsu || !s.Interrupted {
		t.Fatal("ippatsu survived interruption")
	}
}
func TestRandomLegalSessions(t *testing.T) {
	e := testEngine(t)
	for seed := byte(0); seed < 3; seed++ {
		s := startEngine(t, e, seed+20).NextState.(*tableState)
		steps := 0
		for s.Phase != "ended" && steps < 6000 {
			if s.Phase == "turn" || s.Phase == "response" {
				seat := -1
				for i, actor := range s.Decision.Actors {
					if actor && s.Decision.Choices[i] == nil {
						seat = i
						break
					}
				}
				choices, err := s.legal(seat)
				if err != nil || len(choices) == 0 {
					t.Fatal(err)
				}
				index := (steps*29 + int(seed)) % len(choices)
				for i, a := range choices {
					if a.Kind == "ron" || a.Kind == "tsumo" {
						index = i
						break
					}
				}
				s = applyInput(t, e, s, api.Input{ID: fmt.Sprintf("random-%d", s.Revision), ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: s.actionID(seat, index)}})
			} else {
				s = applyInput(t, e, s, inputFor(s))
			}
			steps++
		}
		if s.Phase != "ended" {
			t.Fatal("simulation budget exhausted", seed, s.Phase)
		}
	}
}

func passWindow(t *testing.T, e *Engine, s *tableState) *tableState {
	t.Helper()
	for seat := 0; seat < 4; seat++ {
		if s.Phase == "response" && s.Decision.Actors[seat] && s.Decision.Choices[seat] == nil {
			s = act(t, e, s, seat, "pass")
		}
	}
	return s
}
func TestRiichiRonDoesNotEstablish(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456m789s11z46p5p", "123s789p333m22z46p", "", ""}, 0)
	s.Players[1].Riichi = true
	s.Points[1] -= 1000
	s.Pool = 1
	rebuildWall(t, s)
	s = discardType(t, e, s, 0, 13, true)
	s = act(t, e, s, 1, "ron")
	s = act(t, e, s, 2, "pass")
	s = act(t, e, s, 3, "pass")
	if s.Result == nil || s.Players[0].Riichi || s.Pool != 0 || s.Points[0] != 25000-s.Result.Scores[0].Payment.Ron {
		t.Fatal(s.Result, s.Points, s.Pool)
	}
}
func TestKanTransactionsAndDelayedIndicators(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"1111m234456p789s5z", "", "", ""}, 0)
	s = act(t, e, s, 0, "ankan")
	if len(s.Players[0].Melds) != 0 || s.Wall.Replacements != 0 || s.Indicators != 1 {
		t.Fatal("kan applied before robbery closes")
	}
	s = passWindow(t, e, s)
	if len(s.Players[0].Melds) != 1 || s.Wall.Replacements != 1 || s.Indicators != 2 || !s.Players[0].Rinshan {
		t.Fatal("closed kan", s.Indicators, s.Wall)
	}
	// Existing pon, then adding the fourth physical copy. Use distant filler
	// hands so the fixture's extra meld tiles are available.
	s = scenario(t, [4]string{"5m123p456s77z78p", "999m111s222s333s4z", "888m111p222p333p4z", "777m999p999s666z5z"}, 0)
	fixtureMeld(t, s, 0, 1, Pon, "055m")
	s.Players[0].Drawn = int(s.Players[0].Hand[0])
	rebuildWall(t, s)
	s = act(t, e, s, 0, "kakan")
	if s.Players[0].Melds[0].Meld.Kind != Pon {
		t.Fatal("pon replaced before robbery")
	}
	s = passWindow(t, e, s)
	if s.Indicators != 1 || s.DelayedIndicators != 1 || s.Players[0].Melds[0].Meld.Kind != AddedKan {
		t.Fatal("added kan flipped early")
	}
	s = act(t, e, s, 0, "discard")
	if s.Indicators != 2 || s.DelayedIndicators != 0 {
		t.Fatal("added kan did not flip at discard")
	}
}
func TestResponsibilityVisibleSetsOnly(t *testing.T) {
	s := scenario(t, [4]string{"123m55p", "111m222m333m444m5m", "111p222p333p444p6p", "111s222s333s444s5s"}, 0)
	fixtureMeld(t, s, 0, 1, Pon, "555z")
	fixtureMeld(t, s, 0, 2, OpenKan, "6666z")
	s.establishResponsibility(0, 3, 33)
	if s.Players[0].Responsibility["daisangen"] != 3 {
		t.Fatal("visible liability")
	}
	s.Players[0].Responsibility = map[string]int{}
	s.Players[0].Melds[0].Meld.Kind = ClosedKan
	s.establishResponsibility(0, 3, 33)
	if len(s.Players[0].Responsibility) != 0 {
		t.Fatal("concealed set counted")
	}
}
func TestEndRevealPolicy(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
	s = act(t, e, s, 0, "tsumo")
	obs, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var view publicView
	if err = json.Unmarshal(obs.Public, &view); err != nil {
		t.Fatal(err)
	}
	for i, p := range view.Players {
		if (len(p.Hand) > 0) != (i == 0) {
			t.Fatal("win reveal", i, p.Hand)
		}
	}
	for _, reason := range []string{"kyuushu", "four_winds", "four_riichi", "four_kans"} {
		s = scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
		var transition api.Transition
		declarer := -1
		if reason == "kyuushu" {
			declarer = 0
		} else {
			p := &s.Players[0]
			tile := p.Hand[0]
			p.Hand = p.Hand[1:]
			p.Drawn = -1
			p.Discards = append(p.Discards, discard{Tile: tile})
		}
		if err = s.drawEnd(reason, declarer, &transition); err != nil {
			t.Fatal(err)
		}
		obs, err = e.Observe(s, api.Viewer{Public: true})
		if err != nil {
			t.Fatal(err)
		}
		view = publicView{}
		if err = json.Unmarshal(obs.Public, &view); err != nil {
			t.Fatal(err)
		}
		for i, p := range view.Players {
			want := reason == "kyuushu" && i == 0
			if (len(p.Hand) > 0) != want {
				t.Fatal(reason, i, p.Hand)
			}
		}
	}
}
func TestSouthFourAndZeroPointPolicy(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
	s.HandNumber = 7
	s = act(t, e, s, 0, "tsumo")
	if s.Phase != "settlement" || s.NextHandNumber != 7 || s.NextDealer != 0 {
		t.Fatal("dealer agari-yame", s.Phase)
	}
	s = scenario(t, [4]string{"", "123m456p789s11z123p", "", ""}, 1)
	s.HandNumber = 7
	s = act(t, e, s, 1, "tsumo")
	if s.Phase != "ended" || len(s.Final) != 4 {
		t.Fatal("south four did not finish")
	}
	for _, points := range []int{0, -100} {
		s = scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
		s.Points[2] = points
		s.Points[3] += 25000 - points
		var tr api.Transition
		if err := s.drawEnd("four_winds", -1, &tr); err != nil {
			t.Fatal(err)
		}
		if (s.Phase == "ended") != (points < 0) {
			t.Fatal("bankruptcy boundary", points, s.Phase)
		}
	}
}

func TestKokushiRobbingClosedKan(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"1111m234456p789s5z", "9m19p19s1234567z9m", "", ""}, 0)
	s = act(t, e, s, 0, "ankan")
	s = act(t, e, s, 1, "ron")
	s = act(t, e, s, 2, "pass")
	s = act(t, e, s, 3, "pass")
	if s.Result == nil || !hasYaku(s.Result.Scores[0], "kokushi") || len(s.Players[0].Melds) != 0 || s.Wall.Replacements != 0 || s.Robbed == nil {
		t.Fatal("robbed closed kan committed", s.Result)
	}
}
func TestChiSourceAndKuikaeEnforcement(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"99m456m678p222s33z1m", "23m456p789s111z24p", "23m789m789p555z66s", ""}, 0)
	s = discardType(t, e, s, 0, 0, false)
	for _, seat := range []int{2, 3} {
		options, err := s.legal(seat)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range options {
			if a.Kind == "chi" {
				t.Fatal("non-downstream chi offered")
			}
		}
	}
	s = act(t, e, s, 1, "chi")
	s = act(t, e, s, 2, "pass")
	s = act(t, e, s, 3, "pass")
	if s.Turn != 1 || s.Players[1].Drawn != -1 || !s.Players[0].Discards[0].Called {
		t.Fatal("chi transition")
	}
	options, err := s.legal(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range options {
		if a.Kind == "discard" && (a.Tiles[0].Type() == 0 || a.Tiles[0].Type() == 3) {
			t.Fatal("kuikae allowed", a)
		}
	}
}
func TestPassFuritenPersistsThroughCall(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"111m222s333s44z123p", "123m123s789s55z46p", "456m456s789p66z46p", ""}, 0)
	s.Players[0].Hand[0] = 53
	s.Players[0].Drawn = 53
	slices.Sort(s.Players[0].Hand)
	s.Players[2].Riichi = true
	s.Points[2] -= 1000
	s.Pool = 1
	rebuildWall(t, s)
	s = discardType(t, e, s, 0, 13, false)
	s = passWindow(t, e, s)
	// Seat 1's next actual draw has cleared its temporary furiten. Seat 2's
	// riichi pass remains permanent despite subsequently drawing.
	if s.Players[1].Temporary || !s.Players[2].Permanent {
		t.Fatal("furiten timing", s.Players[1], s.Players[2])
	}
	s = act(t, e, s, 1, "discard")
	s = passWindow(t, e, s)
	if !s.Players[2].Permanent {
		t.Fatal("riichi furiten cleared on draw")
	}
	// Calling does not invoke draw, hence cannot clear a temporary pass flag.
	c := scenario(t, [4]string{"99m456m678p222s33z1m", "23m456p789s111z24p", "23m789m789p555z66s", ""}, 0)
	c.Players[1].Temporary = true
	c = discardType(t, e, c, 0, 0, false)
	c = act(t, e, c, 1, "chi")
	c = act(t, e, c, 2, "pass")
	c = act(t, e, c, 3, "pass")
	if !c.Players[1].Temporary {
		t.Fatal("call cleared temporary furiten")
	}
}
func TestIndicatorVisibilityCanHaveGaps(t *testing.T) {
	s := scenario(t, [4]string{"11z", "999m111s222s333s4z", "888m111p222p333p4z", "777m999p999s666z5z"}, 0)
	fixtureMeld(t, s, 0, 1, AddedKan, "0555m")
	fixtureMeld(t, s, 0, -1, ClosedKan, "6666m")
	fixtureMeld(t, s, 0, -1, ClosedKan, "7777p")
	fixtureMeld(t, s, 0, -1, ClosedKan, "8888s")
	s.DelayedIndicators = 1
	rebuildWall(t, s)
	s.Revealed = [5]bool{true, false, true, true, true}
	s.Indicators = 4
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	all, _, err := s.Wall.Indicators(5)
	if err != nil {
		t.Fatal(err)
	}
	visible, _, err := s.indicatorTiles()
	if err != nil || !slices.Equal(visible, []TileID{all[0], all[2], all[3], all[4]}) {
		t.Fatal("delayed indicator revealed by later kan", visible, err)
	}
}

func TestMultipleNagashiAndExhaustiveReveal(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s11z23p9m", "1112223334445m", "", ""}, 0)
	s.Honba = 2
	s.Points[1] -= 1000
	s.Pool = 1
	s = discardType(t, e, s, 0, 8, false)
	provided := false
	for s.Wall.Remaining() > 0 {
		wall, tile, err := s.Wall.Draw()
		if err != nil {
			t.Fatal(err)
		}
		s.Wall = wall
		seat := 2
		if !provided && tile.Type().Outside() {
			seat = 1
			provided = true
		}
		s.Players[seat].Discards = append(s.Players[seat].Discards, discard{Tile: tile})
	}
	if !provided {
		t.Fatal("fixture has no outside tile")
	}
	s = passWindow(t, e, s)
	if s.Result == nil || s.Result.Reason != "nagashi" || !slices.Equal(s.Result.Winners, []int{0, 1}) || s.Points[0] != 33400 || s.Points[1] != 28400 || s.Pool != 1 || s.NextDealer != 0 || s.NextHonba != 3 {
		t.Fatal(s.Result, s.Points, s.Pool)
	}
	observed, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var view publicView
	if err = json.Unmarshal(observed.Public, &view); err != nil {
		t.Fatal(err)
	}
	for seat, p := range view.Players {
		if (len(p.Hand) > 0) != s.Result.Tenpai[seat] {
			t.Fatal("exhaustive hand disclosure", seat)
		}
	}
}

func TestActionParametersAndStableResponseIDs(t *testing.T) {
	e := testEngine(t)
	s := startEngine(t, e, 12).NextState.(*tableState)
	options, err := s.options(s.Turn)
	if err != nil || len(options) == 0 {
		t.Fatal(err)
	}
	selected := options[0]
	for _, option := range options {
		if option.Type == "riichi.discard" {
			selected = option
			break
		}
	}
	in := api.Input{ID: "metadata", ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[s.Turn], DecisionID: s.id("decision"), ActionID: selected.ID, Parameters: selected.Parameters}}
	bad := in
	copyAction := *in.Action
	copyAction.Parameters = json.RawMessage(`{"tiles":[255]}`)
	bad.Action = &copyAction
	if _, err = e.Handle(s, bad); err == nil {
		t.Fatal("action ID overridden with parameters")
	}
	s = applyInput(t, e, s, in)
	source := s.Pending.Seat
	first := (source + 1) % 4
	second := (source + 2) % 4
	before, err := s.options(second)
	if err != nil {
		t.Fatal(err)
	}
	decisionID := s.id("decision")
	generation := s.Decision.Generation
	s = act(t, e, s, first, "pass")
	after, err := s.options(second)
	if err != nil || !reflect.DeepEqual(before, after) || decisionID != s.id("decision") || generation != s.Decision.Generation {
		t.Fatal("response invalidated another seat's actions", err)
	}
}

func TestAbortTriggersAfterRonOpportunity(t *testing.T) {
	e := testEngine(t)
	t.Run("four_riichi", func(t *testing.T) {
		s := scenario(t, [4]string{"123m456p789s11z23p9m", "456m789m123s22z78p", "123p456s789p33z45m", "789m789s456s44z12p"}, 0)
		for seat := 1; seat < 4; seat++ {
			s.Players[seat].Riichi = true
			s.Points[seat] -= 1000
			s.Pool++
		}
		s = discardType(t, e, s, 0, 8, true)
		if s.Result != nil {
			t.Fatal("aborted before responses")
		}
		s = passWindow(t, e, s)
		if s.Result == nil || s.Result.Reason != "four_riichi" || s.Pool != 4 || s.NextHonba != 1 || s.NextDealer != s.Dealer {
			t.Fatal(s.Result, s.Pool)
		}
	})
	t.Run("four_winds", func(t *testing.T) {
		s := scenario(t, [4]string{"", "", "", "123m456p789s11p22s1z"}, 3)
		s.Interrupted = false
		for seat := 0; seat < 3; seat++ {
			s.Players[seat].Discards = []discard{{Tile: TileID(109 + seat)}}
		}
		rebuildWall(t, s)
		s = discardType(t, e, s, 3, 27, false)
		if s.Result != nil {
			t.Fatal("aborted before responses")
		}
		s = passWindow(t, e, s)
		if s.Result == nil || s.Result.Reason != "four_winds" {
			t.Fatal(s.Result)
		}
	})
	t.Run("kyuushu", func(t *testing.T) {
		s := scenario(t, [4]string{"19m19p19s1234567z1m", "", "", ""}, 0)
		s.Interrupted = false
		s = act(t, e, s, 0, "kyuushu")
		if s.Result == nil || s.Result.Reason != "kyuushu" || s.NextDealer != 0 || s.NextHonba != 1 {
			t.Fatal(s.Result)
		}
	})
}

func TestFourthKanAbortAndSingleOwnerException(t *testing.T) {
	e := testEngine(t)
	for _, sameOwner := range []bool{false, true} {
		hands := [4]string{"123m11z789s", "123p678s7z", "999m111s222s333s4z", "888m111p222p444p5z"}
		if sameOwner {
			hands = [4]string{"11z", "999m111s222s333s4z", "888m111p222p444p5z", "123m789s666z77z23p"}
		}
		s := scenario(t, hands, 0)
		fixtureMeld(t, s, 0, -1, ClosedKan, "6666m")
		fixtureMeld(t, s, 0, -1, ClosedKan, "7777p")
		other := 1
		if sameOwner {
			other = 0
		}
		fixtureMeld(t, s, other, -1, ClosedKan, "4444m")
		fixtureMeld(t, s, other, -1, ClosedKan, "0555s")
		rebuildWall(t, s)
		s.Players[0].Rinshan = true
		if s.canKan() {
			t.Fatal("fifth kan permitted")
		}
		s = act(t, e, s, 0, "discard")
		if s.Result != nil {
			t.Fatal("four-kan abort preempted ron")
		}
		s = passWindow(t, e, s)
		if sameOwner {
			if s.Result != nil || s.Phase != "turn" {
				t.Fatal("single-owner four kan aborted")
			}
		} else {
			if s.Result == nil || s.Result.Reason != "four_kans" {
				t.Fatal("distributed four kan did not abort")
			}
		}
	}
}

func TestAddedKanRinshanExcludesDelayedDora(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"5m123p456s77z78p", "999m111s222s333s4z", "888m111p222p333p4z", "777m999p999s666z5z"}, 0)
	fixtureMeld(t, s, 0, 1, Pon, "055m")
	rebuildWall(t, s)
	swapUnused := func(index int, id TileID) {
		position := slices.Index(s.Wall.Tiles[:], id)
		if position < s.Wall.Front || position >= s.Wall.Tail && position < 122 {
			t.Fatal("test attempted to move consumed tile")
		}
		s.Wall.Tiles[index], s.Wall.Tiles[position] = s.Wall.Tiles[position], s.Wall.Tiles[index]
	}
	swapUnused(122, TileID(14*4))
	swapUnused(128, TileID(13*4+1))
	s = act(t, e, s, 0, "kakan")
	s = passWindow(t, e, s)
	score, err := s.evaluate(0, true)
	if err != nil || !hasYaku(score, "rinshan") {
		t.Fatal(score, err)
	}
	ctx, err := s.context(0, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Indicators = append(ctx.Indicators, s.Wall.Tiles[128].Type())
	future, err := Evaluate(Hand{Tiles: s.Players[0].Hand, Melds: s.melds(0), WinningTile: TileID(s.Players[0].Drawn), Context: ctx})
	if err != nil || future.Dora != score.Dora+1 {
		t.Fatal("test did not distinguish delayed dora", score, future, err)
	}
	s = act(t, e, s, 0, "tsumo")
	if s.Result.Scores[0].Dora != score.Dora || s.DelayedIndicators != 1 {
		t.Fatal("delayed dora counted in rinshan win")
	}
}
func TestTileIDsEncodeAsNumbers(t *testing.T) {
	b, err := json.Marshal([]TileID{0, 16, 135})
	if err != nil || string(b) != "[0,16,135]" {
		t.Fatal(string(b), err)
	}
}

func TestRobKanRestrictionsAndRollback(t *testing.T) {
	e := testEngine(t)
	t.Run("ordinary_cannot_rob_closed_kan", func(t *testing.T) {
		s := scenario(t, [4]string{"1111m234456p789s5z", "23m456p789s55z789p", "", ""}, 0)
		s.Players[1].Riichi = true
		s.Points[1] -= 1000
		s.Pool = 1
		s = act(t, e, s, 0, "ankan")
		options, err := s.legal(1)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range options {
			if a.Kind == "ron" {
				t.Fatal("ordinary hand robbed closed kan")
			}
		}
		s = passWindow(t, e, s)
		if s.Players[1].Permanent {
			t.Fatal("ineligible closed-kan response caused furiten")
		}
	})
	t.Run("added_kan_is_rolled_back", func(t *testing.T) {
		s := scenario(t, [4]string{"5m123p456s77z78p", "46m123s789p11z222s", "888m111p222p333p4z", "777m999p999s666z5z"}, 0)
		fixtureMeld(t, s, 0, 2, Pon, "055m")
		s.Players[1].Riichi = true
		s.Points[1] -= 1000
		s.Pool = 1
		rebuildWall(t, s)
		s = act(t, e, s, 0, "kakan")
		s = act(t, e, s, 1, "ron")
		s = act(t, e, s, 2, "pass")
		s = act(t, e, s, 3, "pass")
		if s.Result == nil || !hasYaku(s.Result.Scores[0], "chankan") || s.Players[0].Melds[0].Meld.Kind != Pon || s.Wall.Replacements != 0 || s.Indicators != 1 || s.Robbed == nil {
			t.Fatal("robbed added kan committed", s.Result)
		}
	})
}

func TestDecodeRejectsCorruptResultSeats(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
	s = act(t, e, s, 0, "tsumo")
	s.Result.Winners[0] = 4
	blob, err := api.NewStateBlob(engineSchema, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Decode(blob); err == nil {
		t.Fatal("invalid result seat accepted")
	}
}

func TestStartRequiresExplicitHandID(t *testing.T) {
	e := testEngine(t)
	spec, err := e.Normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	request := api.StartRequest{SessionID: "session", Seats: []api.SeatID{"a", "b", "c", "d"}, Rules: spec, RandomMaterial: bytes.Repeat([]byte{1}, 32)}
	if _, err = e.Start(request); err == nil {
		t.Fatal("missing hand ID accepted")
	}
	request.HandID = "other/hand/1"
	if _, err = e.Start(request); err == nil {
		t.Fatal("mismatched hand ID accepted")
	}
}
