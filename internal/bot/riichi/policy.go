// Package riichi chooses legal actions using only a player's visible information.
package riichi

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	api "mahjong/pkg/engineapi"
)

const Version = "riichi-efficiency/v1.0.0"

type Policy struct{}

func (Policy) ID() string { return Version }

type meld struct {
	Meld struct {
		Kind  string
		Tiles []int
	}
	From, Discard int
}
type discard struct {
	Tile                int
	Called, Declaration bool
}
type player struct {
	Seat     api.SeatID `json:"seat"`
	Points   int        `json:"points"`
	Riichi   bool       `json:"riichi"`
	Melds    []meld     `json:"melds"`
	Discards []discard  `json:"discards"`
	Hand     []int      `json:"hand"`
}
type table struct {
	Players    []player   `json:"players"`
	Dealer     api.SeatID `json:"dealer"`
	Turn       api.SeatID `json:"turn"`
	Round      int        `json:"hand_number"`
	Remaining  int        `json:"remaining"`
	Indicators []int      `json:"indicators"`
}
type private struct {
	Hand []int `json:"hand"`
}
type parameters struct {
	Tiles     []int `json:"tiles"`
	MeldIndex int   `json:"meld_index"`
}
type candidate struct {
	option                          api.ActionOption
	tiles                           []int
	distance, ukeire, danger, value int
}

func (Policy) Choose(ctx context.Context, seat api.SeatID, obs api.Observation) (api.ActionOption, error) {
	if err := ctx.Err(); err != nil {
		return api.ActionOption{}, err
	}
	if obs.Version != "riichi/v1.0.0" {
		return api.ActionOption{}, errors.New("unsupported bot view")
	}
	var pub table
	var own private
	if json.Unmarshal(obs.Public, &pub) != nil || json.Unmarshal(obs.Private, &own) != nil || len(pub.Players) != 4 {
		return api.ActionOption{}, errors.New("invalid bot view")
	}
	index := -1
	for i, p := range pub.Players {
		if p.Seat == seat {
			index = i
		}
	}
	if index < 0 || len(own.Hand) == 0 {
		return api.ActionOption{}, errors.New("missing bot hand")
	}
	visible, err := visibleTiles(pub, own.Hand)
	if err != nil {
		return api.ActionOption{}, err
	}
	threats := []player{}
	for i, p := range pub.Players {
		if i != index && p.Riichi {
			threats = append(threats, p)
		}
	}
	var hand counts
	for _, id := range own.Hand {
		hand[id/4]++
	}
	solve := solver{ctx: ctx, cache: map[[35]uint8]int{}}
	ownMelds := pub.Players[index].Melds
	options := append([]api.ActionOption(nil), obs.Actions...)
	sort.Slice(options, func(i, j int) bool { return options[i].ID < options[j].ID })
	var discards []candidate
	var pass *api.ActionOption
	for _, a := range options {
		if a.Type == "riichi.ron" || a.Type == "riichi.tsumo" {
			return a, nil
		}
		if a.Type == "riichi.pass" {
			copy := a
			pass = &copy
		}
		if a.Type != "riichi.discard" && a.Type != "riichi.riichi_discard" {
			continue
		}
		var params parameters
		if json.Unmarshal(a.Parameters, &params) != nil || len(params.Tiles) != 1 || !seenIn(own.Hand, params.Tiles[0]) {
			return api.ActionOption{}, errors.New("invalid discard option")
		}
		tile := params.Tiles[0]
		c := hand
		c[tile/4]--
		discards = append(discards, candidate{option: a, tiles: params.Tiles, distance: solve.shanten(c, len(ownMelds)), danger: danger(tile/4, threats, visible), value: tileValue(tile, pub.Indicators)})
	}
	bestDistance := 8
	for _, a := range discards {
		bestDistance = min(bestDistance, a.distance)
	}
	bestWait := 0
	for i := range discards {
		a := &discards[i]
		if a.distance != bestDistance {
			continue
		}
		c := hand
		c[a.tiles[0]/4]--
		a.ukeire = solve.ukeire(c, len(ownMelds), a.distance, visible)
		bestWait = max(bestWait, a.ukeire)
	}
	fold := len(threats) > 0 && (bestDistance > 0 || bestWait < 4)
	var best *candidate
	for i := range discards {
		a := &discards[i]
		if a.option.Type == "riichi.riichi_discard" && (len(threats) > 0 || a.ukeire < 4 || pub.Remaining < 12 || pub.Players[index].Points < 2000) {
			continue
		}
		if best == nil || better(*a, *best, fold) {
			best = a
		}
	}
	if err := ctx.Err(); err != nil {
		return api.ActionOption{}, err
	}
	if best != nil {
		// Only open a kan without a riichi threat and without losing efficiency.
		if len(threats) == 0 && pub.Remaining >= 8 {
			for _, a := range options {
				if a.Type != "riichi.ankan" && a.Type != "riichi.kakan" {
					continue
				}
				var p parameters
				if json.Unmarshal(a.Parameters, &p) != nil {
					continue
				}
				c, ok := remove(hand, p.Tiles)
				if !ok {
					continue
				}
				m := len(ownMelds)
				if a.Type == "riichi.ankan" {
					m++
				}
				if solve.shanten(c, m) <= best.distance {
					return a, ctx.Err()
				}
			}
		}
		for _, a := range options {
			if a.Type == "riichi.kyuushu" && bestDistance >= 4 {
				return a, nil
			}
		}
		return best.option, ctx.Err()
	}
	if pass != nil {
		if len(threats) == 0 {
			baseline := solve.shanten(hand, len(ownMelds))
			for _, a := range options {
				if a.Type != "riichi.pon" && a.Type != "riichi.chi" && a.Type != "riichi.minkan" {
					continue
				}
				var p parameters
				if json.Unmarshal(a.Parameters, &p) != nil {
					continue
				}
				c, ok := remove(hand, p.Tiles)
				if !ok {
					continue
				}
				called := -1
				for _, other := range pub.Players {
					if other.Seat == pub.Turn && len(other.Discards) > 0 {
						called = other.Discards[len(other.Discards)-1].Tile
					}
				}
				if called < 0 || !guaranteedYaku(c, ownMelds, p.Tiles, called, pub, index) {
					continue
				}
				distance := 8
				if a.Type == "riichi.minkan" {
					distance = solve.shanten(c, len(ownMelds)+1)
				} else {
					for tile, n := range c {
						if n == 0 || callForbidden(a.Type, called/4, p.Tiles, tile) {
							continue
						}
						c[tile]--
						distance = min(distance, solve.shanten(c, len(ownMelds)+1))
						c[tile]++
					}
				}
				if distance < baseline {
					return a, ctx.Err()
				}
			}
		}
		return *pass, ctx.Err()
	}
	return api.ActionOption{}, errors.New("no supported bot action")
}
func seenIn(ids []int, id int) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
func remove(c counts, ids []int) (counts, bool) {
	for _, id := range ids {
		if id < 0 || id >= 136 || c[id/4] == 0 {
			return c, false
		}
		c[id/4]--
	}
	return c, true
}
func better(a, b candidate, fold bool) bool {
	if fold && a.danger != b.danger {
		return a.danger < b.danger
	}
	if a.distance != b.distance {
		return a.distance < b.distance
	}
	if a.ukeire != b.ukeire {
		return a.ukeire > b.ukeire
	}
	if a.danger != b.danger {
		return a.danger < b.danger
	}
	if a.value != b.value {
		return a.value < b.value
	}
	if (a.option.Type == "riichi.riichi_discard") != (b.option.Type == "riichi.riichi_discard") {
		return a.option.Type == "riichi.riichi_discard"
	}
	return a.option.ID < b.option.ID
}
func danger(tile int, threats []player, visible counts) int {
	total := 0
	for _, p := range threats {
		safe := false
		for _, d := range p.Discards {
			if d.Tile/4 == tile {
				safe = true
				break
			}
		}
		if safe {
			continue
		}
		risk := 10
		if tile >= 27 {
			risk = max(1, 6-int(visible[tile]))
		} else if tile%9 == 0 || tile%9 == 8 {
			risk = 7
		}
		total += risk
	}
	return total
}
func tileValue(id int, indicators []int) int {
	t := id / 4
	value := 0
	if t < 27 {
		value = 4 - abs(t%9-4)
	}
	if id == 16 || id == 52 || id == 88 {
		value += 20
	}
	for _, indicator := range indicators {
		typ := indicator / 4
		next := 0
		switch {
		case typ < 27:
			next = typ/9*9 + (typ+1)%9
		case typ < 31:
			next = 27 + (typ-27+1)%4
		default:
			next = 31 + (typ-31+1)%3
		}
		if t == next {
			value += 15
		}
	}
	return value
}
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func guaranteedYaku(hand counts, melds []meld, used []int, called int, pub table, index int) bool {
	dealer := 0
	for i, p := range pub.Players {
		if p.Seat == pub.Dealer {
			dealer = i
		}
	}
	yakuhai := func(t int) bool { return t >= 31 || t == 27+pub.Round/4 || t == 27+(index-dealer+4)%4 }
	same := true
	for _, id := range used {
		if id/4 != called/4 {
			same = false
		}
	}
	if same && yakuhai(called/4) {
		return true
	}
	simples := func(t int) bool { return t < 27 && t%9 != 0 && t%9 != 8 }
	allSimple := simples(called / 4)
	for t, n := range hand {
		if n > 0 && !simples(t) {
			allSimple = false
		}
	}
	for _, id := range used {
		if !simples(id / 4) {
			allSimple = false
		}
	}
	for _, m := range melds {
		if m.Meld.Kind != "chi" && len(m.Meld.Tiles) > 0 && yakuhai(m.Meld.Tiles[0]/4) {
			return true
		}
		for _, id := range m.Meld.Tiles {
			if !simples(id / 4) {
				allSimple = false
			}
		}
	}
	return allSimple
}
func callForbidden(kind string, called int, used []int, tile int) bool {
	if tile == called {
		return true
	}
	if kind != "riichi.chi" {
		return false
	}
	low, high := called, called
	for _, id := range used {
		low = min(low, id/4)
		high = max(high, id/4)
	}
	return called == low && tile == high+1 && tile < 27 && tile/9 == called/9 || called == high && tile == low-1 && tile >= 0 && tile/9 == called/9
}

func visibleTiles(pub table, hand []int) (counts, error) {
	var visible counts
	var seen [136]bool
	// A called tile appears in both the river and the meld.
	add := func(ids []int) bool {
		for _, id := range ids {
			if id < 0 || id >= 136 {
				return false
			}
			if !seen[id] {
				seen[id] = true
				visible[id/4]++
			}
		}
		return true
	}
	if !add(hand) || !add(pub.Indicators) {
		return visible, errors.New("invalid visible tiles")
	}
	for _, p := range pub.Players {
		if !add(p.Hand) {
			return visible, errors.New("invalid revealed hand")
		}
		for _, m := range p.Melds {
			if !add(m.Meld.Tiles) {
				return visible, errors.New("invalid meld")
			}
		}
		for _, d := range p.Discards {
			if !add([]int{d.Tile}) {
				return visible, errors.New("invalid discard")
			}
		}
	}
	return visible, nil
}
