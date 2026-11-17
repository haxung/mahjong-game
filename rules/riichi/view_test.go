package riichi

import (
	"encoding/json"
	"slices"
	"testing"

	api "mahjong/pkg/engineapi"
)

func TestPrivateTenpaiAndFuritenReasons(t *testing.T) {
	s := &tableState{}
	p := &s.Players[0]
	p.Hand = tiles(t, "123m123p123s77z45m")
	p.Drawn = -1
	p.Discards = []discard{{Tile: 11, Called: true}}
	p.Temporary = true
	p.Permanent = true
	got, err := s.privateView(0)
	if err != nil || !got.Tenpai || !slices.Equal(got.Waits, []TileType{2, 5}) || !got.Furiten.Discard || !got.Furiten.Temporary || !got.Furiten.Riichi || !slices.Equal(got.Furiten.Tiles, []TileType{2}) {
		t.Fatal(got, err)
	}
	p.Drawn = 52
	p.Hand = append(p.Hand, 52)
	drawn, err := s.privateView(0)
	if err != nil || !drawn.Tenpai || !slices.Equal(got.Waits, drawn.Waits) || !drawn.Furiten.Discard {
		t.Fatal("draw changed standing hand hints", drawn, err)
	}
	p.Hand = tiles(t, "123p123s77z45m")
	p.Drawn = -1
	p.Melds = []tableMeld{{Meld: Meld{Kind: Chi, Tiles: tiles(t, "123m")}}}
	open, err := s.privateView(0)
	if err != nil || !open.Tenpai || !slices.Equal(open.Waits, got.Waits) {
		t.Fatal("open hand tenpai", open, err)
	}
	p.Discards = nil
	p.Temporary = false
	p.Permanent = false
	clean, err := s.privateView(0)
	if err != nil || clean.Furiten.Discard || len(clean.Furiten.Tiles) > 0 || clean.Furiten.Temporary || clean.Furiten.Riichi {
		t.Fatal(clean, err)
	}
}
func TestObservationHintsArePrivateAndDoNotMutateState(t *testing.T) {
	e := testEngine(t)
	s := startEngine(t, e, 7).NextState.(*tableState)
	before, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var public map[string]any
	if err := json.Unmarshal(pub.Public, &public); err != nil {
		t.Fatal(err)
	}
	if public["furiten"] != nil || public["waits"] != nil || public["tenpai"] != nil || len(pub.Private) > 0 {
		t.Fatal("public hints exposed")
	}
	for _, seat := range s.Seats {
		obs, err := e.Observe(s, api.Viewer{SeatID: seat})
		if err != nil {
			t.Fatal(err)
		}
		var private privateView
		if err := json.Unmarshal(obs.Private, &private); err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(obs.Private, &fields); err != nil {
			t.Fatal(err)
		}
		if fields["furiten"] == nil || fields["tenpai"] == nil {
			t.Fatal("missing private hints")
		}
	}
	after, err := e.Encode(s)
	if err != nil || before.Digest != after.Digest {
		t.Fatal("view changed rule state", err)
	}
}
