package leping

import (
	"testing"

	"mahjong/rules/tiles"
)

func parse(t *testing.T, s string) []Tile {
	t.Helper()
	v, err := tiles.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func has(e Evaluation, name string) bool {
	for _, p := range e.Patterns {
		if p.Name == name {
			return true
		}
	}
	return false
}
func TestHandPatterns(t *testing.T) {
	cases := []struct {
		name, hand string
		bonus      Type
		pattern    string
		natural    bool
	}{
		{"natural bonus retains own face", "123m123p123s111z55z", 0, "plain", true},
		{"wild pair", "123m123p123s111z5z9s", 26, "plain", false},
		{"wind chi", "123m123p123s123z55z", 26, "plain", true},
		{"arrows chi", "123m123p123s567z11z", 26, "plain", true},
		{"four copies count twice", "111122m3344p5566s", 26, "seven_pairs", true},
		{"unconnected arbitrary gaps", "148m259p36s123456z", 26, "unconnected", true},
		{"seven actual honors", "147m258p1s1234567z", 26, "seven_honors", true},
		{"missing honor wildcard not seven honors", "147m258p11s123456z", 18, "unconnected", false},
		{"all honors", "11122233344455z", 26, "all_honors", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, err := Evaluate(parse(t, c.hand), nil, c.bonus, Context{})
			if err != nil || !has(e, c.pattern) || e.Natural != c.natural {
				t.Fatalf("evaluation=%+v err=%v", e, err)
			}
			if c.name == "missing honor wildcard not seven honors" && has(e, "seven_honors") {
				t.Fatal("wildcard awarded seven actual honors")
			}
		})
	}
}
func TestInvalidHands(t *testing.T) {
	for _, s := range []string{"123m123p123s123z5z", "112m258p369s12345z", "124m258p369s12345z"} {
		if _, err := Evaluate(parse(t, s), nil, 33, Context{}); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	h := parse(t, "123m123p123s111z55z")
	h[1] = h[0]
	if _, err := Evaluate(h, nil, 33, Context{}); err == nil {
		t.Fatal("duplicate physical ID accepted")
	}
}
func TestPaymentHighestThenBonusAndCap(t *testing.T) {
	e := Evaluation{Natural: true, Patterns: []Pattern{{"half_flush", 8, true}, {"all_triplets", 20, false}}}
	n, err := Payment(e, 0, 1, 0, 0, 0, DefaultPaymentCap)
	if err != nil || n != 20 {
		t.Fatalf("got %d %v", n, err)
	}
	n, err = Payment(e, 0, 1, 0, 1, 2, DefaultPaymentCap)
	if err != nil || n != 40 {
		t.Fatalf("cap got %d %v", n, err)
	}
	e.Patterns = []Pattern{{"plain", 2, true}}
	n, err = Payment(e, 1, 0, 0, 1, 1, DefaultPaymentCap)
	if err != nil || n != 24 {
		t.Fatalf("dealer plus both bonuses got %d %v", n, err)
	}
}
func TestBonusCycle(t *testing.T) {
	for a, b := range map[Type]Type{8: 0, 17: 9, 26: 18, 27: 28, 28: 29, 29: 30, 30: 27, 31: 33, 33: 32, 32: 31} {
		got, err := NextBonus(a)
		if err != nil || got != b {
			t.Fatalf("%d -> %d, wanted %d", a, got, b)
		}
	}
}
func TestSevenPairsCannotKanWin(t *testing.T) {
	e, err := Evaluate(parse(t, "1122m3344p5566s77z"), nil, 26, Context{Kan: true})
	if err == nil && has(e, "seven_pairs") {
		t.Fatal("kan seven pairs accepted")
	}
}

func TestClaimedBonusCannotBecomeWildcard(t *testing.T) {
	h := parse(t, "123m123p123s111z5z9s")
	if _, err := Evaluate(h, nil, 26, Context{}); err != nil {
		t.Fatal("concealed bonus should complete pair", err)
	}
	if _, err := Evaluate(h, nil, 26, Context{ClaimedBonus: true}); err == nil {
		t.Fatal("discarded bonus used as wildcard")
	}
	h = parse(t, "123m123p123s111z99s")
	e, err := Evaluate(h, nil, 26, Context{ClaimedBonus: true})
	if err != nil || !e.Natural {
		t.Fatal("natural claimed bonus pair rejected", err)
	}
}
