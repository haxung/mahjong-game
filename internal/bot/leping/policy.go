// Package leping chooses legal actions from the player's own observation.
package leping

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	api "mahjong/pkg/engineapi"
)

const Version = "leping-shape/v1.0.0"

type Policy struct{}

func (Policy) ID() string { return Version }

type meld struct {
	Kind  string `json:"kind"`
	Tiles []int  `json:"tiles"`
}
type player struct {
	Seat     api.SeatID           `json:"seat"`
	Melds    []meld               `json:"melds"`
	Discards []struct{ Tile int } `json:"discards"`
}
type table struct {
	Bonus     int      `json:"bonus"`
	Indicator int      `json:"indicator"`
	Remaining int      `json:"remaining"`
	Players   []player `json:"players"`
}
type private struct {
	Hand  []int  `json:"hand"`
	Melds []meld `json:"melds"`
}
type parameters struct {
	Kind  string
	Tiles []int
	Meld  int
}
type counts [34]int

func (Policy) Choose(ctx context.Context, seat api.SeatID, obs api.Observation) (api.ActionOption, error) {
	if err := ctx.Err(); err != nil {
		return api.ActionOption{}, err
	}
	if obs.Version != "leping/v1.0.0" {
		return api.ActionOption{}, errors.New("unsupported bot view")
	}
	var pub table
	var own private
	if json.Unmarshal(obs.Public, &pub) != nil || json.Unmarshal(obs.Private, &own) != nil || len(pub.Players) != 4 || pub.Bonus < 0 || pub.Bonus >= 34 || len(own.Hand) == 0 {
		return api.ActionOption{}, errors.New("invalid bot view")
	}
	found := false
	for _, p := range pub.Players {
		found = found || p.Seat == seat
	}
	if !found {
		return api.ActionOption{}, errors.New("missing bot seat")
	}
	var hand counts
	var seen [136]bool
	var visible counts
	add := func(tile int) bool {
		if tile < 0 || tile >= 136 {
			return false
		}
		if !seen[tile] {
			seen[tile] = true
			visible[tile/4]++
		}
		return true
	}
	for _, tile := range own.Hand {
		if tile < 0 || tile >= 136 || seen[tile] {
			return api.ActionOption{}, errors.New("invalid hand tile")
		}
		if !add(tile) {
			return api.ActionOption{}, errors.New("invalid hand tile")
		}
		hand[tile/4]++
	}
	if !add(pub.Indicator) {
		return api.ActionOption{}, errors.New("invalid indicator")
	}
	for _, p := range pub.Players {
		for _, d := range p.Discards {
			if !add(d.Tile) {
				return api.ActionOption{}, errors.New("invalid discard")
			}
		}
		for _, m := range p.Melds {
			for _, tile := range m.Tiles {
				if !add(tile) {
					return api.ActionOption{}, errors.New("invalid meld")
				}
			}
		}
	}
	options := append([]api.ActionOption(nil), obs.Actions...)
	sort.Slice(options, func(i, j int) bool { return options[i].ID < options[j].ID })
	for _, kind := range []string{"leping.tsumo", "leping.ron", "leping.reward"} {
		for _, option := range options {
			if option.Type == kind {
				return option, nil
			}
		}
	}
	var pass *api.ActionOption
	var best *api.ActionOption
	bestValue, bestSafety, bestTile := -100000, -1, 136
	for _, option := range options {
		if err := ctx.Err(); err != nil {
			return api.ActionOption{}, err
		}
		if option.Type == "leping.pass" {
			copy := option
			pass = &copy
			continue
		}
		if option.Type != "leping.discard" {
			continue
		}
		var p parameters
		if json.Unmarshal(option.Parameters, &p) != nil || p.Kind != "discard" || len(p.Tiles) != 1 {
			return api.ActionOption{}, errors.New("invalid discard option")
		}
		rest, ok := remove(hand, p.Tiles)
		if !ok {
			return api.ActionOption{}, errors.New("discard not in hand")
		}
		tile := p.Tiles[0]
		value := shapeValue(rest, len(own.Melds), pub.Bonus)
		if tile/4 == pub.Bonus {
			value -= 100
		}
		safety := visible[tile/4]
		if best == nil || value > bestValue || value == bestValue && (safety > bestSafety || safety == bestSafety && tile < bestTile) {
			copy := option
			best = &copy
			bestValue = value
			bestSafety = safety
			bestTile = tile
		}
	}
	baseline := shapeValue(hand, len(own.Melds), pub.Bonus)
	for _, option := range options {
		if err := ctx.Err(); err != nil {
			return api.ActionOption{}, err
		}
		var p parameters
		if json.Unmarshal(option.Parameters, &p) != nil || option.Type != "leping."+p.Kind {
			continue
		}
		rest, ok := remove(hand, p.Tiles)
		if !ok {
			continue
		}
		usesBonus := false
		for _, tile := range p.Tiles {
			usesBonus = usesBonus || tile/4 == pub.Bonus
		}
		if usesBonus {
			continue
		}
		switch p.Kind {
		case "ankan", "kakan":
			if best == nil || pub.Remaining < 6 {
				continue
			}
			n := len(own.Melds)
			if p.Kind == "ankan" {
				n++
			}
			if shapeValue(rest, n, pub.Bonus) >= bestValue {
				return option, nil
			}
		case "chi", "pon", "minkan":
			if pass == nil {
				continue
			}
			value := shapeValue(rest, len(own.Melds)+1, pub.Bonus)
			if p.Kind != "minkan" {
				value = -100000
				for tile, count := range rest {
					if count == 0 {
						continue
					}
					c := rest
					c[tile]--
					candidate := shapeValue(c, len(own.Melds)+1, pub.Bonus)
					if tile == pub.Bonus {
						candidate -= 100
					}
					value = max(value, candidate)
				}
			}
			if value > baseline+2 {
				return option, nil
			}
		}
	}
	if best != nil {
		return *best, nil
	}
	if pass != nil {
		return *pass, nil
	}
	return api.ActionOption{}, errors.New("no supported legal option")
}
func remove(hand counts, tiles []int) (counts, bool) {
	out := hand
	for _, tile := range tiles {
		if tile < 0 || tile >= 136 || out[tile/4] == 0 {
			return out, false
		}
		out[tile/4]--
	}
	return out, true
}

// Scores are shape heuristics, not winning-hand validation or payment estimates.
func shapeValue(hand counts, melds, bonus int) int {
	wild := hand[bonus]
	hand[bonus] = 0
	normal := melds*14 + wild*30
	pairs, unconnected, ordinary := 0, 0, 0
	for tile, n := range hand {
		ordinary += n
		normal += n / 3 * 14
		if n%3 == 2 {
			normal += 8
		}
		pairs += n / 2
		if tile >= 27 && n > 0 {
			unconnected++
		}
	}
	for suit := 0; suit < 3; suit++ {
		last := -3
		for value := 0; value < 9; value++ {
			tile := suit*9 + value
			if hand[tile] == 0 {
				continue
			}
			if value < 8 {
				normal += min(hand[tile], hand[tile+1]) * 3
			}
			if value < 7 {
				normal += min(hand[tile], hand[tile+2])
			}
			if value-last >= 3 {
				unconnected++
				last = value
			}
		}
	}
	for _, group := range [][2]int{{27, 31}, {31, 34}} {
		distinct := 0
		for tile := group[0]; tile < group[1]; tile++ {
			if hand[tile] > 0 {
				distinct++
			}
		}
		normal += distinct / 3 * 10
		if distinct%3 == 2 {
			normal += 3
		}
	}
	if melds > 0 {
		return normal
	}
	return max(normal, pairs*12+wild*30, unconnected*12-ordinary*6+wild*30)
}
