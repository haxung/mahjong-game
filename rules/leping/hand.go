// Package leping implements deterministic rules for the project's Leping preset.
package leping

import (
	"errors"
	"slices"

	"mahjong/rules/tiles"
)

type Tile = tiles.ID
type Type = tiles.Type

const Ruleset = "leping"
const RuleVersion = "v1.0.0"
const DefaultPaymentCap = 40
const MaxPaymentCap = 10000

type Meld struct {
	Kind    string `json:"kind"`
	Tiles   []Tile `json:"tiles"`
	From    int    `json:"from"`
	Discard int    `json:"discard"`
}

type Context struct{ Kan, Rob, Heaven, Earth, ClaimedBonus bool }
type Pattern struct {
	Name   string `json:"name"`
	Base   int    `json:"base"`
	Dealer bool   `json:"dealer"`
}
type Evaluation struct {
	Natural  bool      `json:"natural"`
	Patterns []Pattern `json:"patterns"`
}

func NextBonus(t Type) (Type, error) {
	if t >= 34 {
		return 0, errors.New("invalid indicator")
	}
	if t < 27 {
		return t/9*9 + (t%9+1)%9, nil
	}
	if t < 31 {
		return 27 + (t-27+1)%4, nil
	}
	switch t {
	case 31:
		return 33, nil
	case 33:
		return 32, nil
	default:
		return 31, nil
	}
}

func validMeld(m Meld) bool {
	if m.Kind == "chi" {
		return len(m.Tiles) == 3 && chiTypes(m.Tiles[0].Type(), m.Tiles[1].Type(), m.Tiles[2].Type())
	}
	if m.Kind != "pon" && m.Kind != "ankan" && m.Kind != "minkan" && m.Kind != "kakan" {
		return false
	}
	n := 3
	if m.Kind != "pon" {
		n = 4
	}
	if len(m.Tiles) != n {
		return false
	}
	for _, t := range m.Tiles {
		if t.Type() != m.Tiles[0].Type() {
			return false
		}
	}
	return true
}
func chiTypes(a, b, c Type) bool {
	ts := []Type{a, b, c}
	slices.Sort(ts)
	if ts[0] == ts[1] || ts[1] == ts[2] {
		return false
	}
	if ts[2] < 27 {
		return ts[0]/9 == ts[2]/9 && ts[1] == ts[0]+1 && ts[2] == ts[0]+2
	}
	return ts[0] >= 27 && ts[2] < 31 || ts[0] == 31 && ts[1] == 32 && ts[2] == 33
}

// Evaluate prefers an entirely natural interpretation before considering wildcards.
// Concealed contains the winning tile; physical IDs must be unique across melds.
func Evaluate(concealed []Tile, melds []Meld, bonus Type, ctx Context) (Evaluation, error) {
	if bonus >= 34 || len(melds) > 4 || len(concealed) != 14-3*len(melds) {
		return Evaluation{}, errors.New("invalid hand size")
	}
	var seen [136]bool
	var counts [34]uint8
	for _, t := range concealed {
		if !t.Valid() || seen[t] {
			return Evaluation{}, errors.New("invalid tile")
		}
		seen[t] = true
		counts[t.Type()]++
	}
	for _, m := range melds {
		if !validMeld(m) {
			return Evaluation{}, errors.New("invalid meld")
		}
		for _, t := range m.Tiles {
			if !t.Valid() || seen[t] {
				return Evaluation{}, errors.New("duplicate tile")
			}
			seen[t] = true
		}
	}
	actualSeven := true
	for t := 27; t < 34; t++ {
		if counts[t] == 0 {
			actualSeven = false
		}
	}
	natural := patterns(counts, 0, melds, ctx, actualSeven)
	if len(natural) > 0 {
		return Evaluation{true, natural}, nil
	}
	wild := int(counts[bonus])
	counts[bonus] = 0
	if ctx.ClaimedBonus {
		if wild == 0 {
			return Evaluation{}, errors.New("missing claimed bonus")
		}
		wild--
		counts[bonus] = 1
	}
	if wild == 0 {
		return Evaluation{}, errors.New("not a winning hand")
	}
	ps := patterns(counts, wild, melds, ctx, actualSeven)
	if len(ps) == 0 {
		return Evaluation{}, errors.New("not a winning hand")
	}
	return Evaluation{false, ps}, nil
}

func patterns(c [34]uint8, w int, ms []Meld, ctx Context, actualSeven bool) []Pattern {
	var out []Pattern
	mult := 1
	if w == 0 {
		mult = 2
	}
	add := func(name string, base int, dealer bool) { out = append(out, Pattern{name, base * mult, dealer}) }
	normal := complete(c, w, 4-len(ms), false, allTypes())
	seven := len(ms) == 0 && !ctx.Kan && pairs(c, w)
	if normal {
		add("plain", 2, true)
	}
	if normal || seven {
		for suit := 0; suit < 3; suit++ {
			mask := allTypes()
			for t := 0; t < 27; t++ {
				mask[t] = t/9 == suit
			}
			if meldsFit(ms, mask) && (complete(c, w, 4-len(ms), false, mask) || seven && countsFit(c, mask)) {
				add("half_flush", 4, true)
				break
			}
		}
		for suit := 0; suit < 4; suit++ {
			var mask [34]bool
			for t := range mask {
				if suit == 3 {
					mask[t] = t >= 27
				} else {
					mask[t] = t < 27 && t/9 == suit
				}
			}
			if meldsFit(ms, mask) && (complete(c, w, 4-len(ms), false, mask) || seven && countsFit(c, mask)) {
				if suit == 3 {
					add("all_honors", 16, true)
				} else {
					add("full_flush", 8, true)
				}
				break
			}
		}
		trip := true
		for _, m := range ms {
			if m.Kind == "chi" {
				trip = false
			}
		}
		if trip && complete(c, w, 4-len(ms), true, allTypes()) {
			add("all_triplets", 10, false)
		}
	}
	if seven {
		if w == 0 {
			out = append(out, Pattern{"seven_pairs", 20, false})
		} else {
			out = append(out, Pattern{"seven_pairs", 4, true})
		}
	}
	scattered := len(ms) == 0 && unconnected(c, w)
	if scattered {
		add("unconnected", 4, true)
		if actualSeven {
			add("seven_honors", 8, true)
		}
	}
	if normal || seven || scattered {
		if ctx.Kan {
			add("kan_win", 10, false)
		}
		if ctx.Rob {
			add("rob_kan", 10, false)
		}
		if ctx.Heaven {
			add("heaven", 10, false)
		}
		if ctx.Earth {
			add("earth", 10, false)
		}
	}
	return out
}
func allTypes() (a [34]bool) {
	for i := range a {
		a[i] = true
	}
	return
}
func countsFit(c [34]uint8, mask [34]bool) bool {
	for t, n := range c {
		if n > 0 && !mask[t] {
			return false
		}
	}
	return true
}
func meldsFit(ms []Meld, mask [34]bool) bool {
	for _, m := range ms {
		for _, t := range m.Tiles {
			if !mask[t.Type()] {
				return false
			}
		}
	}
	return true
}
func pairs(c [34]uint8, w int) bool {
	odd := 0
	n := w
	for _, v := range c {
		odd += int(v % 2)
		n += int(v)
	}
	return n == 14 && odd <= w && (w-odd)%2 == 0
}
func unconnected(c [34]uint8, w int) bool {
	n := w
	capacity := 0
	for t, v := range c {
		if v > 1 {
			return false
		}
		n += int(v)
		if v > 0 && t < 27 {
			for u := t + 1; u < 27 && u/9 == t/9 && u < t+3; u++ {
				if c[u] > 0 {
					return false
				}
			}
		}
	}
	if n != 14 {
		return false
	}
	for suit := 0; suit < 3; suit++ {
		best := 0
		for bits := 0; bits < 512; bits++ {
			ok := true
			count := 0
			last := -3
			for r := 0; r < 9; r++ {
				on := bits&(1<<r) != 0
				if c[suit*9+r] > 0 && !on {
					ok = false
				}
				if on {
					if r-last < 3 {
						ok = false
					}
					last = r
					count++
				}
			}
			if ok && count > best {
				best = count
			}
		}
		capacity += best
	}
	capacity += 7
	return capacity >= 14
}

// complete enumerates natural and wildcard assignments, including arbitrary
// three distinct winds. Memoization bounds repeated pair/meld decompositions.
func complete(c [34]uint8, w, groups int, trip bool, mask [34]bool) bool {
	n := w
	for t, v := range c {
		if v > 0 && !mask[t] {
			return false
		}
		n += int(v)
	}
	if n != groups*3+2 {
		return false
	}
	type key struct {
		C    [34]uint8
		W, G int
		Pair bool
	}
	memo := map[key]bool{}
	known := map[key]bool{}
	var visit func([34]uint8, int, int, bool) bool
	visit = func(c [34]uint8, w, g int, pair bool) bool {
		k := key{c, w, g, pair}
		if known[k] {
			return memo[k]
		}
		known[k] = true
		t := -1
		for i, v := range c {
			if v > 0 {
				t = i
				break
			}
		}
		if t < 0 {
			need := g * 3
			if !pair {
				need += 2
			}
			return w == need
		}
		take := func(types []int, nextG int, nextPair bool) bool {
			d := c
			missing := 0
			for _, v := range types {
				if !mask[v] {
					return false
				}
				if d[v] > 0 {
					d[v]--
				} else {
					missing++
				}
			}
			if missing > w {
				return false
			}
			return visit(d, w-missing, nextG, nextPair)
		}
		ok := false
		if !pair {
			ok = take([]int{t, t}, g, true)
			if !ok && w >= 2 {
				ok = visit(c, w-2, g, true)
			}
		}
		if !ok && g > 0 {
			ok = take([]int{t, t, t}, g-1, pair)
			if !ok && !trip {
				if t < 27 {
					for base := t - 2; base <= t && !ok; base++ {
						if base >= 0 && base/9 == t/9 && base%9 <= 6 {
							ok = take([]int{base, base + 1, base + 2}, g-1, pair)
						}
					}
				} else if t < 31 {
					for a := 27; a < 31 && !ok; a++ {
						for b := a + 1; b < 31 && !ok; b++ {
							if a != t && b != t {
								ok = take([]int{t, a, b}, g-1, pair)
							}
						}
					}
				} else {
					ok = take([]int{31, 32, 33}, g-1, pair)
				}
			}
		}
		memo[k] = ok
		return ok
	}
	return visit(c, w, groups, false)
}

// Payment applies each candidate's dealer multiplier before choosing the maximum.
// Bonus discards from both parties are then added within the per-pair cap.
func Payment(e Evaluation, winner, payer, dealer, winnerBonus, payerBonus, paymentCap int) (int, error) {
	if paymentCap < 1 || paymentCap > MaxPaymentCap || winner < 0 || winner > 3 || payer < 0 || payer > 3 || dealer < 0 || dealer > 3 || winner == payer || winnerBonus < 0 || payerBonus < 0 || winnerBonus > 136 || payerBonus > 136 || len(e.Patterns) == 0 {
		return 0, errors.New("invalid payment")
	}
	best := 0
	for _, p := range e.Patterns {
		if p.Base < 1 || p.Base > 32 {
			return 0, errors.New("invalid pattern")
		}
		n := p.Base
		if p.Dealer && (winner == dealer || payer == dealer) {
			n *= 2
		}
		if n > best {
			best = n
		}
	}
	return min(paymentCap, best+10*(winnerBonus+payerBonus)), nil
}
