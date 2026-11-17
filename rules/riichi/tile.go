// Package riichi implements deterministic calculations for the project's riichi preset.
// It performs no IO and does not acquire entropy or time.
package riichi

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strconv"

	commontiles "mahjong/rules/tiles"
)

const Ruleset = "riichi-modern"

// CalculationVersion identifies the calculation contract separately from EngineVersion.
const CalculationVersion = "v1.0.0"

type TileType uint8
type TileID uint8

// MarshalJSON keeps tile collections as numeric arrays rather than byte strings.
func (t TileID) MarshalJSON() ([]byte, error) { return strconv.AppendUint(nil, uint64(t), 10), nil }

func (t TileID) Type() TileType   { return TileType(t / 4) }
func (t TileID) Valid() bool      { return t < 136 }
func (t TileID) Red() bool        { return TileSet().Red(commontiles.ID(t)) }
func (t TileType) Honor() bool    { return t >= 27 }
func (t TileType) Terminal() bool { return t < 27 && (t%9 == 0 || t%9 == 8) }
func (t TileType) Outside() bool  { return t.Honor() || t.Terminal() }
func (t TileType) Dora() (TileType, error) {
	if t >= 34 {
		return 0, errors.New("invalid indicator")
	}
	return nextDora(t), nil
}
func nextDora(t TileType) TileType {
	if t < 27 {
		return t/9*9 + (t%9+1)%9
	}
	if t < 31 {
		return 27 + (t-27+1)%4
	}
	return 31 + (t-31+1)%3
}

// TileSet returns the frozen preset's shared tile profile by value.
func TileSet() commontiles.Set {
	set := commontiles.Standard136()
	set.RedFives = [3]uint8{1, 1, 1}
	return set
}

// ParseTiles uses the common notation with the frozen riichi red-five profile.
// IDs are allocated per call; callers combining hands must avoid duplicate IDs.
func ParseTiles(text string) ([]TileID, error) {
	parsed, err := commontiles.ParseWithSet(text, TileSet())
	if err != nil {
		return nil, err
	}
	if parsed == nil {
		return nil, nil
	}
	out := make([]TileID, len(parsed))
	for i, id := range parsed {
		out[i] = TileID(id)
	}
	return out, nil
}

// Wall owns the permutation. Live draws move from the front; kan replacement
// draws move one live tail tile into the dead wall, preserving its size of 14.
type Wall struct {
	Tiles                     [136]TileID
	Front, Tail, Replacements int
}

// NewWall uses SHA-256 counter blocks and rejection-sampled Fisher-Yates.
// The algorithm is fixed as sha256-fy/v1.0.0; seeds must remain private.
func NewWall(seed []byte) (Wall, error) {
	if len(seed) != 32 {
		return Wall{}, errors.New("random material must contain 32 bytes")
	}
	var w Wall
	for i := range w.Tiles {
		w.Tiles[i] = TileID(i)
	}
	var counter uint64
	next := func() uint64 {
		var b [40]byte
		copy(b[:32], seed)
		binary.BigEndian.PutUint64(b[32:], counter)
		counter++
		h := sha256.Sum256(b[:])
		return binary.BigEndian.Uint64(h[:8])
	}
	for i := 135; i > 0; i-- {
		n := uint64(i + 1)
		threshold := -n % n
		v := next()
		for v < threshold {
			v = next()
		}
		j := int(v % n)
		w.Tiles[i], w.Tiles[j] = w.Tiles[j], w.Tiles[i]
	}
	w.Tail = 122
	return w, nil
}
func (w Wall) Remaining() int { return w.Tail - w.Front }
func (w Wall) validate() error {
	if w.Front < 0 || w.Tail > 122 || w.Replacements < 0 || w.Replacements > 4 || w.Tail != 122-w.Replacements || w.Front > w.Tail {
		return errors.New("corrupt wall")
	}
	var seen [136]bool
	for _, t := range w.Tiles {
		if !t.Valid() || seen[t] {
			return errors.New("invalid wall permutation")
		}
		seen[t] = true
	}
	return nil
}

// Draw returns a new wall; an error leaves the input unchanged.
func (w Wall) Draw() (Wall, TileID, error) {
	if err := w.validate(); err != nil {
		return w, 0, err
	}
	if w.Remaining() == 0 {
		return w, 0, errors.New("live wall exhausted")
	}
	t := w.Tiles[w.Front]
	w.Front++
	return w, t, nil
}
func (w Wall) Rinshan() (Wall, TileID, error) {
	if err := w.validate(); err != nil {
		return w, 0, err
	}
	if w.Remaining() == 0 || w.Replacements == 4 {
		return w, 0, errors.New("kan unavailable")
	}
	index := 122 + w.Replacements
	t := w.Tiles[index]
	w.Tail--
	w.Tiles[index], w.Tiles[w.Tail] = w.Tiles[w.Tail], w.Tiles[index]
	w.Replacements++
	return w, t, nil
}

// Indicators returns fresh slices; ura must only be used for established riichi.
func (w Wall) Indicators(revealed int) ([]TileID, []TileID, error) {
	if err := w.validate(); err != nil {
		return nil, nil, err
	}
	if revealed < 1 || revealed > 1+w.Replacements {
		return nil, nil, errors.New("invalid indicator count")
	}
	d, u := make([]TileID, revealed), make([]TileID, revealed)
	for i := range d {
		d[i] = w.Tiles[126+i*2]
		u[i] = w.Tiles[127+i*2]
	}
	return d, u, nil
}
