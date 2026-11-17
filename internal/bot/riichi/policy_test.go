package riichi

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	api "mahjong/pkg/engineapi"
	rules "mahjong/rules/riichi"
)

func ids(t *testing.T, text string) []int {
	t.Helper()
	tiles, err := rules.ParseTiles(text)
	if err != nil {
		t.Fatal(err)
	}
	out := []int{}
	for _, v := range tiles {
		out = append(out, int(v))
	}
	return out
}
func countTiles(ids []int) counts {
	var c counts
	for _, id := range ids {
		c[id/4]++
	}
	return c
}
func TestShantenGoldens(t *testing.T) {
	for _, tc := range []struct {
		text        string
		melds, want int
	}{
		{"123m123p123s111z2z", 0, 0}, {"123m123p123s111z22z", 0, -1},
		{"11m22m33p44p55s66s7z", 0, 0}, {"11m22m33p44p55s66s77z", 0, -1},
		{"19m19p19s1234567z", 0, 0}, {"119m19p19s1234567z", 0, -1},
		{"123m456p789s1z", 1, 0}, {"", 0, 8},
	} {
		s := solver{ctx: context.Background(), cache: map[[35]uint8]int{}}
		if got := s.shanten(countTiles(ids(t, tc.text)), tc.melds); got != tc.want {
			t.Errorf("%s: got %d want %d", tc.text, got, tc.want)
		}
	}
}
func TestUkeireUsesVisibleCopies(t *testing.T) {
	c := countTiles(ids(t, "123m123p123s111z2z"))
	visible := c
	visible[28] = 3
	s := solver{ctx: context.Background(), cache: map[[35]uint8]int{}}
	if got := s.ukeire(c, 0, 0, visible); got != 1 {
		t.Fatal("unseen-copy count", got)
	}
}
func fixture(t *testing.T, text string) (table, []int, []api.ActionOption) {
	hand := ids(t, text)
	pub := table{Dealer: "0", Turn: "0", Remaining: 50}
	for _, seat := range []api.SeatID{"0", "1", "2", "3"} {
		pub.Players = append(pub.Players, player{Seat: seat, Points: 25000})
	}
	actions := []api.ActionOption{}
	for _, id := range hand {
		p, _ := json.Marshal(parameters{Tiles: []int{id}})
		actions = append(actions, api.ActionOption{ID: string(rune('a' + len(actions))), Type: "riichi.discard", Parameters: p})
	}
	return pub, hand, actions
}
func choose(t *testing.T, pub table, hand []int, actions []api.ActionOption) api.ActionOption {
	t.Helper()
	public, _ := json.Marshal(pub)
	priv, _ := json.Marshal(private{Hand: hand})
	ctx, cancel := context.WithTimeout(context.Background(), botTestBudget)
	defer cancel()
	result, err := (Policy{}).Choose(ctx, "0", api.Observation{Version: "riichi/v1.0.0", Public: public, Private: priv, Actions: actions})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

const botTestBudget = 2 * time.Second

func TestDefenseFoldsToGenbutsu(t *testing.T) {
	pub, hand, actions := fixture(t, "13579m147p258s123z")
	pub.Players[1].Riichi = true
	pub.Players[1].Discards = []discard{{Tile: 109}}
	result := choose(t, pub, hand, actions)
	var p parameters
	_ = json.Unmarshal(result.Parameters, &p)
	if p.Tiles[0]/4 != 27 {
		t.Fatal("did not fold to declared player's discard", p)
	}
}
func TestWinsAndLegalOptionOnly(t *testing.T) {
	pub, hand, actions := fixture(t, "123m123p123s111z22z")
	win := api.ActionOption{ID: "win", Type: "riichi.tsumo"}
	actions = append(actions, win)
	if result := choose(t, pub, hand, actions); result.ID != "win" {
		t.Fatal(result)
	}
	if result := choose(t, pub, hand, actions[:1]); result.ID != actions[0].ID {
		t.Fatal("fabricated action", result)
	}
}
func TestCalledTilesCountedOnce(t *testing.T) {
	pub, hand, _ := fixture(t, "123m123p123s111z3z")
	pub.Players[1].Discards = []discard{{Tile: 112, Called: true}}
	var m meld
	m.Meld.Kind = "pon"
	m.Meld.Tiles = []int{112, 113, 114}
	pub.Players[2].Melds = []meld{m}
	visible, err := visibleTiles(pub, hand)
	if err != nil || visible[28] != 3 {
		t.Fatal("called tile counted twice", visible[28], err)
	}
}
func TestPolicyHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Policy{}).Choose(ctx, "0", api.Observation{}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestPolicyPlaysCompleteHand(t *testing.T) {
	e, err := rules.NewEngine(rules.ImplementationDigest)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := e.Normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := e.Start(api.StartRequest{SessionID: "bot-hand", HandID: "bot-hand/hand/1", Seats: []api.SeatID{"0", "1", "2", "3"}, Rules: spec, RandomMaterial: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	for step := range 1000 {
		for _, life := range tr.LifecycleChanges {
			if life.Kind == "hand_ended" {
				return
			}
		}
		input := api.Input{ID: strconv.Itoa(step), ExpectedRevision: tr.NextRevision}
		switch {
		case len(tr.Runtime.Decisions) > 0:
			input.Kind = "player_action"
			for _, dec := range tr.Runtime.Decisions {
				for _, seat := range dec.Actors {
					obs, err := e.Observe(tr.NextState, api.Viewer{SeatID: seat})
					if err != nil {
						t.Fatal(err)
					}
					if len(obs.Actions) == 0 {
						continue
					}
					bounded, cancel := context.WithTimeout(context.Background(), botTestBudget)
					a, err := (Policy{}).Choose(bounded, seat, obs)
					cancel()
					if err != nil {
						t.Fatal("decision", step, err)
					}
					input.Action = &api.PlayerAction{SeatID: seat, DecisionID: dec.ID, ActionID: a.ID, Parameters: a.Parameters}
					break
				}
				if input.Action != nil {
					break
				}
			}
			if input.Action == nil {
				t.Fatal("no actor could choose", step)
			}
		case tr.Runtime.Continue != nil:
			input.Kind = "continue"
			input.ContinueID = tr.Runtime.Continue.ID
		case tr.Runtime.Entropy != nil:
			input.Kind = "entropy"
			input.Entropy = &api.Entropy{RequestID: tr.Runtime.Entropy.ID, Material: make([]byte, tr.Runtime.Entropy.Size)}
		default:
			t.Fatal("stalled", step)
		}
		tr, err = e.Handle(tr.NextState, input)
		if err != nil {
			t.Fatal("illegal bot action", step, err)
		}
	}
	t.Fatal("hand did not end")
}
