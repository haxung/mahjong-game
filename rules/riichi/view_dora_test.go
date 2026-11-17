package riichi

import (
	"encoding/json"
	"slices"
	"testing"

	api "mahjong/pkg/engineapi"
)

func TestPublicIndicatorPositionsPreserveDelayedGaps(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"11z", "999m111s222s333s4z", "888m111p222p333p4z", "777m999p999s666z5z"}, 0)
	fixtureMeld(t, s, 0, 1, AddedKan, "0555m")
	fixtureMeld(t, s, 0, -1, ClosedKan, "6666m")
	fixtureMeld(t, s, 0, -1, ClosedKan, "7777p")
	fixtureMeld(t, s, 0, -1, ClosedKan, "8888s")
	rebuildWall(t, s)
	s.DelayedIndicators = 1
	s.Revealed = [5]bool{true, false, true, true, true}
	s.Indicators = 4
	before, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var view publicView
	if err := json.Unmarshal(observation.Public, &view); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.IndicatorPositions, []int{0, 2, 3, 4}) || len(view.Indicators) != 4 || len(view.UraIndicators) != 0 {
		t.Fatal("delayed position or hidden ura leaked", view.IndicatorPositions)
	}
	visible := slices.Clone(view.Indicators)
	after, err := e.Encode(s)
	if err != nil || before.Digest != after.Digest {
		t.Fatal("observation mutated state", err)
	}
	s.Revealed[1] = true
	s.DelayedIndicators = 0
	s.Indicators = 5
	observation, err = e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(observation.Public, &view); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.IndicatorPositions, []int{0, 1, 2, 3, 4}) || !slices.Equal([]TileID{view.Indicators[0], view.Indicators[2], view.Indicators[3], view.Indicators[4]}, visible) {
		t.Fatal("existing indicator positions changed")
	}
}
func TestUraPublicOnlyAfterRiichiWin(t *testing.T) {
	for _, declared := range []bool{false, true} {
		e := testEngine(t)
		s := scenario(t, [4]string{"123m456p789s11z123p", "", "", ""}, 0)
		s.Players[0].Riichi = declared
		if declared {
			s.Points[0] -= 1000
			s.Pool++
		}
		observation, err := e.Observe(s, api.Viewer{Public: true})
		if err != nil {
			t.Fatal(err)
		}
		var live publicView
		if err := json.Unmarshal(observation.Public, &live); err != nil {
			t.Fatal(err)
		}
		if len(live.UraIndicators) != 0 {
			t.Fatal("ura before win")
		}
		s = act(t, e, s, 0, "tsumo")
		observation, err = e.Observe(s, api.Viewer{Public: true})
		if err != nil {
			t.Fatal(err)
		}
		var result publicView
		if err := json.Unmarshal(observation.Public, &result); err != nil {
			t.Fatal(err)
		}
		if (len(result.UraIndicators) > 0) != declared || len(result.IndicatorPositions) != len(result.Indicators) {
			t.Fatal("ura eligibility", declared)
		}
	}
}

func TestDiscardWaitsFollowSelectedHand(t *testing.T) {
	s := scenario(t, [4]string{"123m123p123s11z456m", "", "", ""}, 0)
	before := slices.Clone(s.Players[0].Hand)
	view, err := s.privateView(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tile := range before {
		hand, _ := without(before, tile)
		expected, err := Waits(hand, s.melds(0))
		if err != nil || !slices.Equal(expected, view.DiscardWaits[tile]) {
			t.Fatal("selected discard waits", tile, err)
		}
	}
	if !slices.Equal(before, s.Players[0].Hand) {
		t.Fatal("hint mutated hand")
	}
	tile := tiles(t, "6m")[0]
	if !slices.Equal(view.DiscardWaits[tile], []TileType{2, 5}) {
		t.Fatal("two-sided wait", view.DiscardWaits[tile])
	}
	s.Turn = 1
	view, err = s.privateView(0)
	if err != nil || len(view.DiscardWaits) != 0 {
		t.Fatal("inactive discard hints", err)
	}
}
