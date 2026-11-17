// Package tiles provides shared tile-set and notation contracts, without game rules.
package tiles

import (
	"errors"
	"strconv"
	"strings"
)

const (
	TypeCount       = 34
	Capacity        = 136
	NotationVersion = "mahjong-notation/v1.0.0"
)

type Type uint8
type ID uint8

func (id ID) Type() Type  { return Type(id / 4) }
func (id ID) Valid() bool { return id < Capacity }

// MarshalJSON preserves numeric arrays for collections of tile IDs.
func (id ID) MarshalJSON() ([]byte, error) { return strconv.AppendUint(nil, uint64(id), 10), nil }

// Set selects physical copies in the shared 136-slot namespace. Copies for each
// type occupy slots 0..n-1; red fives occupy the first RedFives slots of that five.
// Values are owned by the caller, and functions never modify them.
type Set struct {
	Copies   [TypeCount]uint8
	RedFives [3]uint8
}

// Standard136 returns four of each type, without flowers or red markings.
func Standard136() Set {
	var s Set
	for i := range s.Copies {
		s.Copies[i] = 4
	}
	return s
}
func (s Set) Validate() error {
	count := 0
	for _, n := range s.Copies {
		if n > 4 {
			return errors.New("a tile type cannot exceed four copies")
		}
		count += int(n)
	}
	if count == 0 {
		return errors.New("empty tile set")
	}
	for suit, n := range s.RedFives {
		if n > s.Copies[suit*9+4] {
			return errors.New("red fives exceed available copies")
		}
	}
	return nil
}
func (s Set) Count() int {
	n := 0
	for _, v := range s.Copies {
		n += int(v)
	}
	return n
}
func (s Set) Contains(id ID) bool { return id.Valid() && uint8(id%4) < s.Copies[id.Type()] }
func (s Set) Red(id ID) bool {
	t := id.Type()
	return s.Contains(id) && t < 27 && t%9 == 4 && uint8(id%4) < s.RedFives[t/9]
}

// Parse uses Standard136. Returned IDs are distinct within this call only;
// notation does not encode a game's existing physical ownership or melds.
func Parse(text string) ([]ID, error) { return ParseWithSet(text, Standard136()) }

// ParseWithSet accepts 1..9m/p/s and 1..7z; 0 denotes a configured red five.
// ASCII whitespace may separate groups, but cannot split ranks from their suit.
// IDs are allocated in input order, choosing the lowest unused matching copy.
func ParseWithSet(text string, set Set) ([]ID, error) {
	if err := set.Validate(); err != nil {
		return nil, err
	}
	var used [Capacity]bool
	var ranks [Capacity]byte
	size := 0
	var out []ID
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch >= '0' && ch <= '9' {
			if size == len(ranks) {
				return nil, errors.New("too many ranks")
			}
			ranks[size] = ch
			size++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if size != 0 {
				return nil, errors.New("whitespace inside a tile group")
			}
			continue
		}
		base := 0
		switch ch {
		case 'm':
		case 'p':
			base = 9
		case 's':
			base = 18
		case 'z':
			base = 27
		default:
			return nil, errors.New("invalid tile suit")
		}
		if size == 0 {
			return nil, errors.New("missing tile ranks")
		}
		for _, digit := range ranks[:size] {
			rank := int(digit - '0')
			red := rank == 0
			if red {
				rank = 5
			}
			if rank < 1 || rank > 9 || base == 27 && (red || rank > 7) {
				return nil, errors.New("invalid tile rank")
			}
			typ := base + rank - 1
			found := false
			for copyIndex := uint8(0); copyIndex < set.Copies[typ]; copyIndex++ {
				id := ID(typ*4 + int(copyIndex))
				if !used[id] && set.Red(id) == red {
					used[id] = true
					out = append(out, id)
					found = true
					break
				}
			}
			if !found {
				return nil, errors.New("tile absent or matching copies exhausted")
			}
		}
		size = 0
	}
	if size != 0 {
		return nil, errors.New("missing tile suit")
	}
	return out, nil
}

// Format returns canonical grouped notation for Standard136, sorted m/p/s/z
// then rank. Physical copy IDs are intentionally not preserved by text notation.
func Format(ids []ID) (string, error) { return FormatWithSet(ids, Standard136()) }
func FormatWithSet(ids []ID, set Set) (string, error) {
	if err := set.Validate(); err != nil {
		return "", err
	}
	var used [Capacity]bool
	for _, id := range ids {
		if !set.Contains(id) || used[id] {
			return "", errors.New("invalid, absent or duplicate tile ID")
		}
		used[id] = true
	}
	var out strings.Builder
	for suit := 0; suit < 4; suit++ {
		group := false
		limit := 9
		if suit == 3 {
			limit = 7
		}
		for rank := 0; rank < limit; rank++ {
			typ := suit*9 + rank
			for copyIndex := 0; copyIndex < 4; copyIndex++ {
				id := ID(typ*4 + copyIndex)
				if !used[id] {
					continue
				}
				digit := byte('1' + rank)
				if set.Red(id) {
					digit = '0'
				}
				out.WriteByte(digit)
				group = true
			}
		}
		if group {
			out.WriteByte("mpsz"[suit])
		}
	}
	return out.String(), nil
}
