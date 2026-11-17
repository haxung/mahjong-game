package riichi

import "testing"

func BenchmarkSelectedDiscardWaitHints(b *testing.B) {
	hand, err := ParseTiles("123m123p123s11z456m")
	if err != nil {
		b.Fatal(err)
	}
	s := &tableState{Phase: "turn"}
	s.Players[0].Hand = hand
	s.Players[0].Drawn = int(hand[len(hand)-1])
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		view, err := s.privateView(0)
		if err != nil || len(view.DiscardWaits) == 0 {
			b.Fatal("missing hints", err)
		}
	}
}
