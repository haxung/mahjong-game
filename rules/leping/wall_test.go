package leping

import (
	"bytes"
	"reflect"
	"testing"
)

func TestWallPermutationDiceAndReserve(t *testing.T) {
	for seed := byte(0); seed < 32; seed++ {
		material := bytes.Repeat([]byte{seed}, 32)
		w, err := makeWall(material, 0)
		if err != nil {
			t.Fatal(err)
		}
		again, err := makeWall(material, 0)
		if err != nil || !reflect.DeepEqual(w, again) {
			t.Fatal("nondeterministic wall")
		}
		n := w.Dice[0][0] + w.Dice[0][1]
		m := w.Dice[1][0] + w.Dice[1][1]
		roller := (4 - (n-1)%4) % 4
		wantStart := ((4-roller)%4*17 + n + m) % 68
		if w.StartStack != wantStart || w.IndicatorStack != (wantStart+51)%68 {
			t.Fatal("wrong opening position")
		}
		seen := [136]bool{}
		for i := 0; i < 102; i++ {
			var tile Tile
			w, tile, err = w.draw()
			if err != nil || seen[tile] {
				t.Fatal("duplicate draw")
			}
			seen[tile] = true
		}
		if _, _, err := w.draw(); err == nil {
			t.Fatal("drew indicator or reserve")
		}
		// Supplements start at the indicator and take only upper tiles of columns.
		w.Front = 53
		for i := 0; i < 17; i++ {
			var tile Tile
			w, tile, err = w.supplement()
			if err != nil || seen[tile] || tile != w.Tiles[102+2*i] {
				t.Fatal("wrong supplement")
			}
			seen[tile] = true
		}
		if _, _, err := w.supplement(); err == nil {
			t.Fatal("supplement crossed reserve")
		}
	}
}
