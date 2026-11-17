package leping

import (
	"encoding/json"
	"slices"
	"testing"

	api "mahjong/pkg/engineapi"
)

func TestPrivateTenpaiStandingHandAndRestrictions(t *testing.T) {
	for _, tc := range []struct {
		hand  string
		ready bool
	}{
		{"123m123p123s11z45m", true}, {"123m123p123s12z55z", true}, {"1122m3344p5566s7z", true}, {"147m258p369s1234z", true}, {"112m145p268s1245z", false},
	} {
		t.Run(tc.hand, func(t *testing.T) {
			s := &state{}
			s.Wall.Tiles[102] = 101
			p := &s.Players[0]
			p.Hand = parse(t, tc.hand)
			p.Drawn = -1
			if got := s.tenpai(0); got != tc.ready {
				t.Fatal("readiness", got, tc.ready)
			}
			p.BlockWin = true
			for i := range p.MissedWin {
				p.MissedWin[i] = true
			}
			if got := s.tenpai(0); got != tc.ready {
				t.Fatal("temporary restriction changed structural readiness")
			}
			p.Hand = append(p.Hand, 107)
			p.Drawn = 107
			if got := s.tenpai(0); got != tc.ready {
				t.Fatal("draw changed standing readiness")
			}
		})
	}
	s := &state{}
	s.Wall.Tiles[102] = 101
	s.Players[0].Hand = parse(t, "123p123s11z45m")
	s.Players[0].Drawn = -1
	s.Players[0].Melds = []Meld{{Kind: "chi", Tiles: parse(t, "123m")}}
	if !s.tenpai(0) {
		t.Fatal("open hand readiness")
	}
}
func TestTenpaiHintMatchesCompletionAndRemainsPrivate(t *testing.T) {
	for seed := byte(1); seed < 15; seed++ {
		e, tr, _ := start(t, 16, seed)
		s := tr.NextState.(*state)
		before, err := e.Encode(s)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := e.Observe(s, api.Viewer{Public: true})
		if err != nil || len(pub.Private) != 0 {
			t.Fatal("public private fields", err)
		}
		for seat, p := range s.Players {
			hand := p.Hand
			if p.Drawn >= 0 {
				hand, _ = without(hand, Tile(p.Drawn))
			}
			used := map[Tile]bool{}
			for _, tile := range hand {
				used[tile] = true
			}
			for _, meld := range p.Melds {
				for _, tile := range meld.Tiles {
					used[tile] = true
				}
			}
			expected := false
			for typ := 0; typ < 34; typ++ {
				for copy := 0; copy < 4; copy++ {
					tile := Tile(typ*4 + copy)
					if used[tile] {
						continue
					}
					candidate := append(append([]Tile(nil), hand...), tile)
					if _, err := Evaluate(candidate, p.Melds, s.bonus(), Context{}); err == nil {
						expected = true
					}
					break
				}
			}
			if s.tenpai(seat) != expected {
				t.Fatal("readiness differs from completion", seed, seat)
			}
			obs, err := e.Observe(s, api.Viewer{SeatID: s.Seats[seat]})
			if err != nil {
				t.Fatal(err)
			}
			var private struct {
				Tenpai bool   `json:"tenpai"`
				Waits  []Type `json:"waits"`
			}
			if err := json.Unmarshal(obs.Private, &private); err != nil || private.Tenpai != expected || !slices.Equal(private.Waits, s.standingWaits(seat)) {
				t.Fatal("private hint", err)
			}
		}
		after, err := e.Encode(s)
		if err != nil || after.Digest != before.Digest {
			t.Fatal("view mutated state", err)
		}
	}
}

func TestSelectedDiscardWaitsMatchEvaluation(t *testing.T) {
	s := &state{Phase: "turn"}
	s.Wall.Tiles[102] = 101
	p := &s.Players[0]
	p.Hand = parse(t, "123m123p123s11z456m")
	p.Drawn = -1
	before := append([]Tile(nil), p.Hand...)
	hints := s.discardWaits(0)
	if len(hints) == 0 {
		t.Fatal("missing ready discards")
	}
	for _, discarded := range p.Hand {
		hand, _ := without(p.Hand, discarded)
		used := map[Tile]bool{}
		for _, tile := range hand {
			used[tile] = true
		}
		for typ := 0; typ < 34; typ++ {
			expected := false
			for copy := 0; copy < 4; copy++ {
				tile := Tile(typ*4 + copy)
				if used[tile] {
					continue
				}
				candidate := append(append([]Tile(nil), hand...), tile)
				_, err := Evaluate(candidate, nil, s.bonus(), Context{})
				expected = err == nil
				break
			}
			if slices.Contains(hints[discarded], Type(typ)) != expected {
				t.Fatal("discard completion differs", discarded, typ)
			}
		}
	}
	if !slices.Equal(before, p.Hand) {
		t.Fatal("hint mutated hand")
	}
	s.Turn = 1
	if len(s.discardWaits(0)) != 0 {
		t.Fatal("inactive discard hints")
	}
}

func TestPrivateStandingWaits(t *testing.T) {
	s := &state{}
	s.Wall.Tiles[102] = 101
	s.Players[0].Hand = parse(t, "123m123p123s11z45m")
	s.Players[0].Drawn = -1
	want := s.standingWaits(0)
	if len(want) == 0 {
		t.Fatal("fixture must be ready")
	}
	s.Players[0].Hand = append(s.Players[0].Hand, 107)
	s.Players[0].Drawn = 107
	if !slices.Equal(s.standingWaits(0), want) {
		t.Fatal("standing waits changed after draw")
	}
}
