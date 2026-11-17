package riichi

import (
	"errors"
	"sort"
)

type MeldKind string

const (
	Chi       MeldKind = "chi"
	Pon       MeldKind = "pon"
	OpenKan   MeldKind = "open_kan"
	ClosedKan MeldKind = "closed_kan"
	AddedKan  MeldKind = "added_kan"
)

type Meld struct {
	Kind  MeldKind
	Tiles []TileID
}
type group struct {
	tile                TileType
	sequence, open, kan bool
}
type shape struct {
	pair    TileType
	groups  []group
	special string
}

func validateHand(tiles []TileID, melds []Meld, size int) ([34]int, error) {
	var counts [34]int
	var seen [136]bool
	if len(melds) > 4 || len(tiles) != size-3*len(melds) {
		return counts, errors.New("invalid hand size")
	}
	add := func(t TileID) error {
		if !t.Valid() || seen[t] {
			return errors.New("invalid or duplicate tile ID")
		}
		seen[t] = true
		counts[t.Type()]++
		if counts[t.Type()] > 4 {
			return errors.New("more than four copies")
		}
		return nil
	}
	for _, t := range tiles {
		if err := add(t); err != nil {
			return counts, err
		}
	}
	for _, m := range melds {
		if err := validateMeld(m); err != nil {
			return counts, err
		}
		for _, t := range m.Tiles {
			if err := add(t); err != nil {
				return counts, err
			}
		}
	}
	var concealed [34]int
	for _, t := range tiles {
		concealed[t.Type()]++
	}
	return concealed, nil
}
func validateMeld(m Meld) error {
	n := 3
	if m.Kind == OpenKan || m.Kind == ClosedKan || m.Kind == AddedKan {
		n = 4
	} else if m.Kind != Chi && m.Kind != Pon {
		return errors.New("invalid meld kind")
	}
	if len(m.Tiles) != n {
		return errors.New("invalid meld size")
	}
	ts := make([]int, n)
	for i, t := range m.Tiles {
		if !t.Valid() {
			return errors.New("invalid meld tile")
		}
		ts[i] = int(t.Type())
	}
	sort.Ints(ts)
	if m.Kind == Chi {
		if ts[0] >= 27 || ts[0]/9 != ts[2]/9 || ts[1] != ts[0]+1 || ts[2] != ts[0]+2 {
			return errors.New("invalid sequence")
		}
	} else {
		for _, t := range ts {
			if t != ts[0] {
				return errors.New("invalid triplet or kan")
			}
		}
	}
	return nil
}
func meldGroups(melds []Meld) []group {
	var gs []group
	for _, m := range melds {
		t := m.Tiles[0].Type()
		for _, v := range m.Tiles {
			if v.Type() < t {
				t = v.Type()
			}
		}
		gs = append(gs, group{t, m.Kind == Chi, m.Kind != ClosedKan, len(m.Tiles) == 4})
	}
	return gs
}
func decompositions(c [34]int, melds []Meld) []shape {
	var out []shape
	if len(melds) == 0 {
		pairs := 0
		distinct := 0
		outside := true
		double := false
		for t, n := range c {
			if n == 2 {
				pairs++
			}
			if n > 0 {
				distinct++
				outside = outside && TileType(t).Outside()
				double = double || n >= 2
			}
		}
		if pairs == 7 {
			out = append(out, shape{special: "chiitoitsu"})
		}
		if outside && distinct == 13 && double {
			out = append(out, shape{special: "kokushi"})
		}
	}
	fixed := meldGroups(melds)
	var walk func([34]int, []group, TileType)
	walk = func(left [34]int, gs []group, pair TileType) {
		first := -1
		for i, n := range left {
			if n > 0 {
				first = i
				break
			}
		}
		if first < 0 {
			if len(gs) == 4 {
				out = append(out, shape{pair: pair, groups: append([]group(nil), gs...)})
			}
			return
		}
		if len(gs) >= 4 {
			return
		}
		if left[first] >= 3 {
			next := left
			next[first] -= 3
			walk(next, append(gs, group{tile: TileType(first)}), pair)
		}
		if first < 27 && first%9 <= 6 && left[first+1] > 0 && left[first+2] > 0 {
			next := left
			next[first]--
			next[first+1]--
			next[first+2]--
			walk(next, append(gs, group{tile: TileType(first), sequence: true}), pair)
		}
	}
	for i, n := range c {
		if n >= 2 {
			next := c
			next[i] -= 2
			walk(next, append([]group(nil), fixed...), TileType(i))
		}
	}
	return out
}

// Waits returns structural waits in tile-type order, including hands with no yaku.
// Existing meld tiles count toward the four-copy limit.
func Waits(tiles []TileID, melds []Meld) ([]TileType, error) {
	c, err := validateHand(tiles, melds, 13)
	if err != nil {
		return nil, err
	}
	total := c
	for _, m := range melds {
		for _, t := range m.Tiles {
			total[t.Type()]++
		}
	}
	var out []TileType
	for i := range c {
		if total[i] == 4 {
			continue
		}
		next := c
		next[i]++
		if len(decompositions(next, melds)) > 0 {
			out = append(out, TileType(i))
		}
	}
	return out, nil
}

// DiscardFuriten considers the entire current structural wait set, including
// discarded tiles that were subsequently called by another player.
func DiscardFuriten(tiles []TileID, melds []Meld, history []TileType) (bool, error) {
	waits, err := Waits(tiles, melds)
	if err != nil {
		return false, err
	}
	for _, h := range history {
		if h >= 34 {
			return false, errors.New("invalid discard history")
		}
		for _, w := range waits {
			if h == w {
				return true, nil
			}
		}
	}
	return false, nil
}

// Kuikae returns forbidden tile types for the immediately following discard.
func Kuikae(m Meld, called TileType) ([]TileType, error) {
	if err := validateMeld(m); err != nil {
		return nil, err
	}
	if m.Kind != Chi && m.Kind != Pon {
		return nil, errors.New("kuikae requires chi or pon")
	}
	present := false
	min := TileType(34)
	for _, t := range m.Tiles {
		present = present || t.Type() == called
		if t.Type() < min {
			min = t.Type()
		}
	}
	if !present {
		return nil, errors.New("called tile absent")
	}
	out := []TileType{called}
	if m.Kind == Chi {
		if called == min && min%9 < 6 {
			out = append(out, min+3)
		}
		if called == min+2 && min%9 > 0 {
			out = append(out, min-1)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}
