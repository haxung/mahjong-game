package leping

import (
	"encoding/json"
	"slices"
	"testing"

	api "mahjong/pkg/engineapi"
	"mahjong/rules/tiles"
)

// fixture allocates IDs across all hands and reconstructs the consumed prefix;
// production never accepts caller-provided hands or a wall permutation.
func fixture(t *testing.T, hands [4]string, turn int, indicator Type) (*Engine, *state) {
	t.Helper()
	e, tr, _ := start(t, 16, 4)
	s := tr.NextState.(*state)
	s.Turn = turn
	s.Players = [4]player{}
	var used [136]bool
	allocate := func(typ Type) Tile {
		for copy := 0; copy < 4; copy++ {
			id := Tile(int(typ)*4 + copy)
			if !used[id] {
				used[id] = true
				return id
			}
		}
		t.Fatalf("too many copies of %d", typ)
		return 0
	}
	for i, text := range hands {
		parsed, err := tiles.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range parsed {
			s.Players[i].Hand = append(s.Players[i].Hand, allocate(id.Type()))
		}
	}
	ind := allocate(indicator)
	for i := range s.Players {
		want := 13
		if i == turn {
			want++
		}
		for len(s.Players[i].Hand) < want {
			for id := Tile(0); id < 136; id++ {
				if !used[id] {
					used[id] = true
					s.Players[i].Hand = append(s.Players[i].Hand, id)
					break
				}
			}
		}
		slices.Sort(s.Players[i].Hand)
		s.Players[i].Drawn = -1
	}
	s.Players[turn].Drawn = int(s.Players[turn].Hand[len(s.Players[turn].Hand)-1])
	s.Players[turn].Draws = 1
	var prefix []Tile
	for _, p := range s.Players {
		prefix = append(prefix, p.Hand...)
	}
	copy(s.Wall.Tiles[:], prefix)
	s.Wall.Front = len(prefix)
	s.Wall.Supplement = 0
	remaining := []Tile{}
	for id := Tile(0); id < 136; id++ {
		if !used[id] {
			remaining = append(remaining, id)
		}
	}
	pos := len(prefix)
	for _, id := range remaining {
		if pos == 102 {
			pos++
		}
		s.Wall.Tiles[pos] = id
		pos++
	}
	s.Wall.Tiles[102] = ind
	s.Pending = nil
	s.Result = nil
	s.KanTurn = false
	s.turn()
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	return e, s
}
func chooseTile(t *testing.T, e *Engine, s *state, seat int, typ Type) *state {
	t.Helper()
	for _, o := range s.options(seat) {
		var a action
		if err := strict(o.Parameters, &a); err != nil {
			t.Fatal(err)
		}
		if a.Kind == "discard" && a.Tiles[0].Type() == typ {
			return apply(t, e, s, api.Input{ID: s.id("test") + "/discard", ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: o.ID, Parameters: o.Parameters}})
		}
	}
	t.Fatal("discard unavailable")
	return nil
}
func passOthers(t *testing.T, e *Engine, s *state, except int) *state {
	t.Helper()
	for seat := 0; seat < 4; seat++ {
		if s.Phase == "response" && s.Actors[seat] && s.Choices[seat] == nil && seat != except {
			s = apply(t, e, s, inputAction(t, e, s, seat, "pass"))
		}
	}
	return s
}
func TestMinkanBeforeRonAndSupplementBeforeRob(t *testing.T) {
	for _, win := range []bool{true, false} {
		name := "decline"
		if win {
			name = "kan_win"
		}
		t.Run(name, func(t *testing.T) {
			e, s := fixture(t, [4]string{"5m", "", "123m456p123s333z9s", "555m123p123s111z8s"}, 0, 25)
			s = chooseTile(t, e, s, 0, 4)
			s = apply(t, e, s, inputAction(t, e, s, 2, "ron"))
			s = apply(t, e, s, inputAction(t, e, s, 3, "minkan"))
			s = passOthers(t, e, s, -1)
			if s.Phase != "kan_choice" || s.Turn != 3 || s.Wall.Supplement != 1 || s.Players[3].Drawn != int(s.Wall.indicator()) {
				t.Fatal("did not supplement before rob")
			}
			if win {
				s = apply(t, e, s, inputAction(t, e, s, 3, "tsumo"))
				if s.Result.Reason != "tsumo" || s.Result.Winners[0] != 3 {
					t.Fatal("kan winner lost")
				}
				if len(s.options(2)) != 0 {
					t.Fatal("rob available after kan win")
				}
			} else {
				drawn := s.Players[3].Drawn
				s = apply(t, e, s, inputAction(t, e, s, 3, "pass"))
				s = apply(t, e, s, inputAction(t, e, s, 2, "ron"))
				s = passOthers(t, e, s, -1)
				if s.Result.Reason != "rob" || s.Result.Source != 3 || s.Result.Winners[0] != 2 || !slices.Contains(s.Players[3].Hand, Tile(drawn)) {
					t.Fatal("rob did not preserve supplement")
				}
				for _, p := range s.Result.Transfers {
					if p.From != "D" || p.To != "C" {
						t.Fatal("rob payer incorrect")
					}
				}
			}
		})
	}
}
func TestBonusDiscardBlocksUntilDrawOpportunity(t *testing.T) {
	e, s := fixture(t, [4]string{"9s", "", "", ""}, 0, 25)
	s = chooseTile(t, e, s, 0, 26)
	if !s.Players[0].BlockWin || s.Players[0].BonusDiscards != 1 {
		t.Fatal("draw-discard bonus did not block")
	}
	s.advance(1, 3) // counterclockwise path 1 -> 0 -> 3 skips A's draw
	if s.Players[0].BlockWin {
		t.Fatal("skipped draw did not clear block")
	}
}
func TestRewardAndAutomaticRewardDealerAndPayments(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		_, s := fixture(t, [4]string{"9999s", "", "", ""}, 0, 25)
		var tr api.Transition
		if automatic {
			// Set the exhausted hand to 13 tiles; the removed tile becomes a discard.
			tile := s.Players[0].Hand[0]
			s.Players[0].Hand = s.Players[0].Hand[1:]
			s.Players[0].River = append(s.Players[0].River, riverTile{Tile: tile})
			s.Players[0].Drawn = -1
			if err := s.exhaustive(&tr); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := s.choose(0, action{Kind: "reward"}, &tr); err != nil {
				t.Fatal(err)
			}
		}
		if s.Points != [4]int{30, -10, -10, -10} {
			t.Fatalf("reward points %v", s.Points)
		}
		want := 0
		if automatic {
			want = 3
		}
		if s.NextDealer != want {
			t.Fatalf("automatic=%v dealer=%d", automatic, s.NextDealer)
		}
	}
}
func TestSettlementMultiRonBonusCapAndDealerOrder(t *testing.T) {
	_, s := fixture(t, [4]string{}, 0, 25)
	s.Dealer = 2
	s.Players[0].BonusDiscards = 2
	s.Players[2].BonusDiscards = 1
	s.Players[3].BonusDiscards = 3
	score := Evaluation{Natural: true, Patterns: []Pattern{{"plain", 4, true}}}
	var tr api.Transition
	tile := Tile(0)
	if err := s.finish("ron", []int{3, 2}, 0, &tile, []Evaluation{score, score}, &tr); err != nil {
		t.Fatal(err)
	}
	if s.NextDealer != 1 {
		t.Fatal("farther dealer retained")
	}
	if len(tr.LedgerBatches) != 1 || len(tr.LedgerBatches[0].Transfers) != 2 {
		t.Fatal("missing multi-ron payments")
	}
	got := tr.LedgerBatches[0].Transfers
	if got[0].Amount != 40 || got[1].Amount != 38 {
		t.Fatalf("payments %+v", got)
	}
}
func TestNoIndependentKanPaymentsAndNaturalBonusCall(t *testing.T) {
	e, s := fixture(t, [4]string{"9s", "", "", "999s"}, 0, 25)
	s = chooseTile(t, e, s, 0, 26)
	s = apply(t, e, s, inputAction(t, e, s, 3, "minkan"))
	s = passOthers(t, e, s, -1)
	if s.Players[3].BonusDiscards != 0 || s.Points != [4]int{} {
		t.Fatal("natural bonus meld counted as discard or kan payment")
	}
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestFirstCircleDrawRules(t *testing.T) {
	_, s := fixture(t, [4]string{}, 0, 25)
	// Use distinct physical copies of a non-indicator type as references; this
	// calculation test isolates the first-discard predicate from tile ownership.
	for i := 0; i < 4; i++ {
		s.Players[i].River = []riverTile{{Tile: Tile(i)}}
	}
	if got := s.specialDraw(); got != "four_identical" {
		t.Fatal(got)
	}
	s.Interrupted = true
	if s.specialDraw() != "" {
		t.Fatal("calls still trigger first circle draw")
	}
	s.Interrupted = false
	for i := 0; i < 4; i++ {
		s.Players[i].River = nil
	}
	for _, seat := range []int{0, 2, 1} {
		s.Players[seat].River = []riverTile{{Tile: Tile(25*4 + seat)}}
	}
	s.Players[3].River = []riverTile{{Tile: 4}}
	if got := s.specialDraw(); got != "three_indicators" {
		t.Fatal("nonconsecutive indicators did not draw", got)
	}
}
func TestExhaustiveAndSpecialDrawOppositePayments(t *testing.T) {
	for _, reason := range []string{"exhaustive", "four_identical", "three_indicators"} {
		_, s := fixture(t, [4]string{}, 0, 25)
		var tr api.Transition
		if err := s.finish(reason, nil, -1, nil, nil, &tr); err != nil {
			t.Fatal(err)
		}
		want := [4]int{6, -2, -2, -2}
		if reason != "exhaustive" {
			want = [4]int{-6, 2, 2, 2}
		}
		if s.Points != want || s.NextDealer != 3 {
			t.Fatal(reason, s.Points, s.NextDealer)
		}
	}
}
func TestMissedPonAndWinSameTileOnly(t *testing.T) {
	e, s := fixture(t, [4]string{"5m", "", "123m456p123s333z9s", "55m"}, 0, 25)
	s = chooseTile(t, e, s, 0, 4)
	s = apply(t, e, s, inputAction(t, e, s, 2, "pass"))
	if !s.Players[2].MissedWin[4] || s.Players[2].MissedWin[5] {
		t.Fatal("missed win not same tile only")
	}
	s = apply(t, e, s, inputAction(t, e, s, 3, "pass"))
	if !s.Players[3].MissedPon[4] {
		t.Fatal("missed pon missing")
	}
	s.clearBlocks(2)
	s.clearBlocks(3)
	if s.Players[2].MissedWin[4] || s.Players[3].MissedPon[4] {
		t.Fatal("crossing circle did not clear")
	}
}

func TestOwnEarlyPonClearsCircleAndCallDiscardDoesNotBlock(t *testing.T) {
	e, s := fixture(t, [4]string{"55m99s", "", "", "5m"}, 0, 25)
	s = chooseTile(t, e, s, 0, 26)
	if !s.Players[0].BlockWin {
		t.Fatal("missing bonus block")
	}
	s = passOthers(t, e, s, -1)
	if s.Turn != 3 {
		t.Fatal("not next counterclockwise seat")
	}
	s = chooseTile(t, e, s, 3, 4)
	s = apply(t, e, s, inputAction(t, e, s, 0, "pon"))
	s = passOthers(t, e, s, -1)
	if s.Turn != 0 || s.Players[0].BlockWin || s.Players[0].Drawn != -1 {
		t.Fatal("early own pon did not clear circle")
	}
	s = chooseTile(t, e, s, 0, 26)
	if s.Players[0].BlockWin || s.Players[0].BonusDiscards != 2 {
		t.Fatal("call-discard created a new circle restriction")
	}
}

func TestConcealedKanFacesRemainPrivateUntilSettlement(t *testing.T) {
	e, s := fixture(t, [4]string{"1111m", "", "", ""}, 0, 25)
	s = apply(t, e, s, inputAction(t, e, s, 0, "ankan"))
	public, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var pub struct{ Players [4]visiblePlayer }
	if err := json.Unmarshal(public.Public, &pub); err != nil {
		t.Fatal(err)
	}
	if len(pub.Players[0].Melds) != 1 || len(pub.Players[0].Melds[0].Tiles) != 0 {
		t.Fatal("closed kan leaked")
	}
	own, err := e.Observe(s, api.Viewer{SeatID: s.Seats[0]})
	if err != nil {
		t.Fatal(err)
	}
	var private struct{ Melds []Meld }
	if err := json.Unmarshal(own.Private, &private); err != nil {
		t.Fatal(err)
	}
	if len(private.Melds) != 1 || len(private.Melds[0].Tiles) != 4 {
		t.Fatal("owner lost closed kan")
	}
	if len(s.Players[0].Melds[0].Tiles) != 4 {
		t.Fatal("observe changed authoritative meld")
	}
}

func TestConfiguredPaymentCapEachWinnerAndPayer(t *testing.T) {
	for _, cap := range []int{5, 20, 80} {
		_, s := fixture(t, [4]string{}, 0, 25)
		s.PaymentCap = cap
		s.Players[0].BonusDiscards = 1
		s.Players[2].BonusDiscards = 1
		s.Players[3].BonusDiscards = 1
		score := Evaluation{Natural: true, Patterns: []Pattern{{"all_honors", 32, true}}}
		tile := Tile(0)
		var tr api.Transition
		if err := s.finish("ron", []int{3, 2}, 0, &tile, []Evaluation{score, score}, &tr); err != nil {
			t.Fatal(err)
		}
		if len(s.Result.Transfers) != 2 {
			t.Fatal("missing winners")
		}
		for _, p := range s.Result.Transfers {
			if p.Amount != int64(min(cap, 84)) {
				t.Fatalf("cap %d payment %d", cap, p.Amount)
			}
		}
	}
	_, s := fixture(t, [4]string{}, 0, 25)
	s.PaymentCap = 5
	var tr api.Transition
	if err := s.finish("reward", []int{0}, 0, nil, nil, &tr); err != nil {
		t.Fatal(err)
	}
	if s.Points[0] != 15 {
		t.Fatal("reward bypassed pair cap")
	}
}
