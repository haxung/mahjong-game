package leping

import (
	"testing"

	"mahjong/rules/tiles"
)

func BenchmarkSelectedDiscardWaitHints(b *testing.B) {
	hand, err := tiles.Parse("123m123p123s11z456m")
	if err != nil {
		b.Fatal(err)
	}
	s := &state{Phase: "turn"}
	s.Wall.Tiles[102] = 101
	s.Players[0].Hand = hand
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if len(s.discardWaits(0)) == 0 {
			b.Fatal("missing hints")
		}
	}
}
