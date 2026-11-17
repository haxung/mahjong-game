package leping

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// stream consumes only explicit per-hand entropy. Dice and shuffle are separate
// domains so additional dice draws cannot change the tile permutation.
type stream struct {
	Seed    [32]byte
	Counter uint64
}

func newStream(seed []byte, domain string) stream {
	b := append([]byte(domain), seed...)
	return stream{Seed: sha256.Sum256(b)}
}
func (s *stream) below(n uint64) uint64 {
	for {
		var b [40]byte
		copy(b[:32], s.Seed[:])
		binary.BigEndian.PutUint64(b[32:], s.Counter)
		s.Counter++
		h := sha256.Sum256(b[:])
		v := binary.BigEndian.Uint64(h[:8])
		if v >= -n%n {
			return v % n
		}
	}
}

type wall struct {
	Tiles          [136]Tile
	Front          int
	Supplement     int
	Dice           [2][2]int
	StartStack     int
	IndicatorStack int
}

func makeWall(seed []byte, dealer int) (wall, error) {
	if len(seed) != 32 || dealer < 0 || dealer > 3 {
		return wall{}, errors.New("invalid deal")
	}
	var w wall
	for i := range w.Tiles {
		w.Tiles[i] = Tile(i)
	}
	shuffle := newStream(seed, "leping/shuffle/v1.0.0/")
	for i := 135; i > 0; i-- {
		j := int(shuffle.below(uint64(i + 1)))
		w.Tiles[i], w.Tiles[j] = w.Tiles[j], w.Tiles[i]
	}
	dice := newStream(seed, "leping/dice/v1.0.0/")
	for i := range w.Dice {
		for j := range w.Dice[i] {
			w.Dice[i][j] = 1 + int(dice.below(6))
		}
	}
	n := w.Dice[0][0] + w.Dice[0][1]
	m := w.Dice[1][0] + w.Dice[1][1]
	roller := (dealer - (n-1)%4 + 4) % 4
	// Columns are numbered right-to-left from each owner's viewpoint; sides
	// are stored in counterclockwise order. Rotation puts the break at index 0.
	w.StartStack = ((4-roller)%4*17 + n + m) % 68
	w.IndicatorStack = (w.StartStack + 51) % 68
	original := w.Tiles
	for i := range w.Tiles {
		w.Tiles[i] = original[(w.StartStack*2+i)%136]
	}
	return w, nil
}
func (w wall) remaining() int { return 102 - w.Front }
func (w wall) draw() (wall, Tile, error) {
	if w.Front < 0 || w.Front >= 102 {
		return w, 0, errors.New("wall exhausted")
	}
	t := w.Tiles[w.Front]
	w.Front++
	return w, t, nil
}
func (w wall) supplement() (wall, Tile, error) {
	if w.Supplement < 0 || w.Supplement >= 17 || w.remaining() == 0 {
		return w, 0, errors.New("supplement exhausted")
	}
	t := w.Tiles[102+w.Supplement*2]
	w.Supplement++
	return w, t, nil
}
func (w wall) indicator() Tile { return w.Tiles[102] }
func (w wall) validate() error {
	if w.Front < 53 || w.Front > 102 || w.Supplement < 0 || w.Supplement > 17 || w.StartStack < 0 || w.StartStack >= 68 || w.IndicatorStack != (w.StartStack+51)%68 {
		return errors.New("corrupt wall")
	}
	for _, ds := range w.Dice {
		for _, d := range ds {
			if d < 1 || d > 6 {
				return errors.New("corrupt dice")
			}
		}
	}
	var seen [136]bool
	for _, t := range w.Tiles {
		if !t.Valid() || seen[t] {
			return errors.New("corrupt permutation")
		}
		seen[t] = true
	}
	return nil
}
