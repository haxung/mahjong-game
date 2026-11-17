package riichi

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	api "mahjong/pkg/engineapi"
)

func without(hand []TileID, tiles ...TileID) ([]TileID, bool) {
	out := slices.Clone(hand)
	for _, t := range tiles {
		i := slices.Index(out, t)
		if i < 0 {
			return nil, false
		}
		out = append(out[:i], out[i+1:]...)
	}
	return out, true
}
func (s *tableState) context(seat int, tsumo bool) (Context, error) {
	p := s.Players[seat]
	ctx := Context{SeatWind: TileType(27 + (seat-s.Dealer+4)%4), RoundWind: TileType(27 + s.HandNumber/4), Tsumo: tsumo, Riichi: p.Riichi, DoubleRiichi: p.Double, Ippatsu: p.Ippatsu, TemporaryFuriten: p.Temporary, RiichiFuriten: p.Permanent}
	d, u, err := s.indicatorTiles()
	if err != nil {
		return ctx, err
	}
	for _, t := range d {
		ctx.Indicators = append(ctx.Indicators, t.Type())
	}
	if p.Riichi {
		for _, t := range u {
			ctx.UraIndicators = append(ctx.UraIndicators, t.Type())
		}
	}
	if tsumo {
		ctx.Rinshan = p.Rinshan
		ctx.Haitei = s.Wall.Remaining() == 0 && !p.Rinshan
		first := !s.Interrupted && p.Draws == 1 && len(p.Discards) == 0
		ctx.Tenhou = first && seat == s.Dealer
		ctx.Chiihou = first && seat != s.Dealer
	} else {
		if s.Pending == nil {
			return ctx, engineError("ENGINE_INVARIANT_BROKEN")
		}
		ctx.Chankan = s.Pending.Kind == "kakan"
		ctx.Houtei = s.Pending.Kind == "discard" && s.Wall.Remaining() == 0
		history := make([]TileType, len(p.Discards))
		for i, d := range p.Discards {
			history[i] = d.Tile.Type()
		}
		ctx.DiscardFuriten, err = DiscardFuriten(p.Hand, s.melds(seat), history)
		if err != nil {
			return ctx, err
		}
	}
	return ctx, nil
}
func (s *tableState) evaluate(seat int, tsumo bool) (Evaluation, error) {
	ctx, err := s.context(seat, tsumo)
	if err != nil {
		return Evaluation{}, err
	}
	p := s.Players[seat]
	tiles := slices.Clone(p.Hand)
	var win TileID
	if tsumo {
		if p.Drawn < 0 {
			return Evaluation{}, engineError("ILLEGAL_ACTION")
		}
		win = TileID(p.Drawn)
	} else {
		win = s.Pending.Tile
		tiles = append(tiles, win)
	}
	score, err := Evaluate(Hand{Tiles: tiles, Melds: s.melds(seat), WinningTile: win, Context: ctx})
	if err != nil {
		return Evaluation{}, err
	}
	if !tsumo && s.Pending.Kind == "ankan" && !hasYaku(score, "kokushi") {
		return Evaluation{}, engineError("ILLEGAL_ACTION")
	}
	return score, nil
}
func hasYaku(e Evaluation, name string) bool {
	for _, y := range e.Yaku {
		if y.Name == name {
			return true
		}
	}
	return false
}
func (s *tableState) legal(seat int) ([]action, error) {
	if seat < 0 || seat > 3 || !s.Decision.Actors[seat] || s.Decision.Choices[seat] != nil {
		return nil, nil
	}
	p := s.Players[seat]
	out := []action{}
	if s.Phase == "response" {
		out = append(out, action{Kind: "pass"})
		if _, err := s.evaluate(seat, false); err == nil {
			out = append(out, action{Kind: "ron"})
		}
		pending := s.Pending
		if pending.Kind != "discard" || p.Riichi || s.Wall.Remaining() == 0 {
			return out, nil
		}
		same := []TileID{}
		for _, t := range p.Hand {
			if t.Type() == pending.Tile.Type() {
				same = append(same, t)
			}
		}
		for i := 0; i < len(same); i++ {
			for j := i + 1; j < len(same); j++ {
				ts := []TileID{same[i], same[j]}
				if s.canDiscardAfterCall(seat, Pon, ts) {
					out = append(out, action{Kind: "pon", Tiles: ts})
				}
			}
		}
		if len(same) == 3 && s.canKan() {
			out = append(out, action{Kind: "minkan", Tiles: same})
		}
		t := int(pending.Tile.Type())
		if seat == (pending.Seat+1)%4 && t < 27 {
			for base := t - 2; base <= t; base++ {
				if base < 0 || base >= 27 || base/9 != t/9 || base%9 > 6 {
					continue
				}
				var types []TileType
				for n := base; n < base+3; n++ {
					if n != t {
						types = append(types, TileType(n))
					}
				}
				for _, a := range p.Hand {
					if a.Type() != types[0] {
						continue
					}
					for _, b := range p.Hand {
						if b.Type() == types[1] {
							ts := []TileID{a, b}
							if s.canDiscardAfterCall(seat, Chi, ts) {
								out = append(out, action{Kind: "chi", Tiles: ts})
							}
						}
					}
				}
			}
		}
		return out, nil
	}
	if s.Phase != "turn" || seat != s.Turn {
		return nil, nil
	}
	if p.Drawn >= 0 {
		if _, err := s.evaluate(seat, true); err == nil {
			out = append(out, action{Kind: "tsumo"})
		}
	}
	for _, t := range p.Hand {
		if p.Riichi && int(t) != p.Drawn {
			continue
		}
		if s.discardForbidden(t.Type()) {
			continue
		}
		out = append(out, action{Kind: "discard", Tiles: []TileID{t}})
		if !p.Riichi && closed(s.melds(seat)) && s.Points[seat] >= 1000 && s.Wall.Remaining() >= 4 {
			rest, ok := without(p.Hand, t)
			if !ok {
				return nil, engineError("ENGINE_INVARIANT_BROKEN")
			}
			waits, err := Waits(rest, s.melds(seat))
			if err != nil {
				return nil, err
			}
			if len(waits) > 0 {
				out = append(out, action{Kind: "riichi_discard", Tiles: []TileID{t}})
			}
		}
	}
	if p.Drawn >= 0 && !s.Interrupted && p.Draws == 1 && len(p.Discards) == 0 {
		var kinds [34]bool
		n := 0
		for _, t := range p.Hand {
			if t.Type().Outside() && !kinds[t.Type()] {
				kinds[t.Type()] = true
				n++
			}
		}
		if n >= 9 {
			out = append(out, action{Kind: "kyuushu"})
		}
	}
	if p.Drawn >= 0 && s.canKan() {
		for typ := TileType(0); typ < 34; typ++ {
			var ts []TileID
			for _, t := range p.Hand {
				if t.Type() == typ {
					ts = append(ts, t)
				}
			}
			if len(ts) == 4 {
				allowed := !p.Riichi
				if p.Riichi {
					var err error
					allowed, err = strictRiichiKan(p.Hand, s.melds(seat), TileID(p.Drawn))
					if err != nil {
						return nil, err
					}
					allowed = allowed && TileID(p.Drawn).Type() == typ
				}
				if allowed {
					out = append(out, action{Kind: "ankan", Tiles: ts})
				}
			}
			if !p.Riichi {
				for i, m := range p.Melds {
					if m.Meld.Kind == Pon && m.Meld.Tiles[0].Type() == typ {
						for _, t := range ts {
							out = append(out, action{Kind: "kakan", Tiles: []TileID{t}, MeldIndex: i})
						}
					}
				}
			}
		}
	}
	return out, nil
}
func (s *tableState) canKan() bool {
	return s.Wall.Remaining() > 0 && s.Wall.Replacements < 4 && len(s.KanOwners) < 4
}
func (s *tableState) discardForbidden(t TileType) bool {
	p := s.Players[s.Turn]
	if p.Drawn >= 0 || len(p.Melds) == 0 {
		return false
	}
	last := p.Melds[len(p.Melds)-1]
	if last.Meld.Kind != Chi && last.Meld.Kind != Pon {
		return false
	}
	called := s.Players[last.From].Discards[last.Discard].Tile.Type()
	forbidden, err := Kuikae(last.Meld, called)
	return err != nil || slices.Contains(forbidden, t)
}
func (s *tableState) canDiscardAfterCall(seat int, kind MeldKind, used []TileID) bool {
	rest, ok := without(s.Players[seat].Hand, used...)
	if !ok {
		return false
	}
	m := Meld{Kind: kind, Tiles: append(slices.Clone(used), s.Pending.Tile)}
	forbidden, err := Kuikae(m, s.Pending.Tile.Type())
	if err != nil {
		return false
	}
	for _, t := range rest {
		if !slices.Contains(forbidden, t.Type()) {
			return true
		}
	}
	return false
}
func shapeKey(s shape, remove TileType) (string, bool) {
	if s.special != "" {
		return "", false
	}
	keys := []string{}
	removed := false
	for _, g := range s.groups {
		if !removed && !g.open && !g.kan && !g.sequence && g.tile == remove {
			removed = true
			continue
		}
		keys = append(keys, fmt.Sprintf("%02d/%t/%t/%t", g.tile, g.sequence, g.open, g.kan))
	}
	sort.Strings(keys)
	return fmt.Sprintf("%02d:%s", s.pair, strings.Join(keys, ",")), removed
}

// strictRiichiKan compares all complete structural interpretations for each wait.
// The newly drawn fourth copy is the only possible kan candidate after riichi.
func strictRiichiKan(hand []TileID, melds []Meld, drawn TileID) (bool, error) {
	if _, err := validateHand(hand, melds, 14); err != nil {
		return false, err
	}
	before, ok := without(hand, drawn)
	if !ok {
		return false, engineError("INVALID_PARAMETERS")
	}
	typ := drawn.Type()
	var triple []TileID
	for _, t := range before {
		if t.Type() == typ {
			triple = append(triple, t)
		}
	}
	if len(triple) != 3 {
		return false, nil
	}
	waits, err := Waits(before, melds)
	if err != nil {
		return false, err
	}
	if len(waits) == 0 {
		return false, nil
	}
	after, ok := without(before, triple...)
	if !ok {
		return false, engineError("ENGINE_INVARIANT_BROKEN")
	}
	afterMelds := append(slices.Clone(melds), Meld{Kind: ClosedKan, Tiles: append(slices.Clone(triple), drawn)})
	afterWaits, err := Waits(after, afterMelds)
	if err != nil {
		return false, err
	}
	if !slices.Equal(waits, afterWaits) {
		return false, nil
	}
	var beforeCounts, afterCounts [34]int
	for _, t := range before {
		beforeCounts[t.Type()]++
	}
	for _, t := range after {
		afterCounts[t.Type()]++
	}
	for _, w := range waits {
		a, b := beforeCounts, afterCounts
		a[w]++
		b[w]++
		oldKeys := map[string]bool{}
		for _, s := range decompositions(a, melds) {
			key, removed := shapeKey(s, typ)
			if !removed {
				return false, nil
			}
			oldKeys[key] = true
		}
		newKeys := map[string]bool{}
		for _, s := range decompositions(b, afterMelds) {
			filtered := s
			filtered.groups = nil
			for _, g := range s.groups {
				if g.kan && g.tile == typ {
					continue
				}
				filtered.groups = append(filtered.groups, g)
			}
			key, _ := shapeKey(filtered, 34)
			newKeys[key] = true
		}
		if len(oldKeys) != len(newKeys) {
			return false, nil
		}
		for k := range oldKeys {
			if !newKeys[k] {
				return false, nil
			}
		}
	}
	return true, nil
}
func (s *tableState) actionID(seat, index int) string {
	return fmt.Sprintf("%s/%d/%d", s.id("decision"), seat, index)
}
func (s *tableState) options(seat int) ([]api.ActionOption, error) {
	actions, err := s.legal(seat)
	if err != nil {
		return nil, err
	}
	out := make([]api.ActionOption, len(actions))
	for i, a := range actions {
		params, err := actionParameters(a)
		if err != nil {
			return nil, err
		}
		out[i] = api.ActionOption{ID: s.actionID(seat, i), Type: "riichi." + a.Kind, Parameters: params}
	}
	return out, nil
}

func (s *tableState) indicatorTiles() ([]TileID, []TileID, error) {
	d, u, err := s.Wall.Indicators(1 + len(s.KanOwners))
	if err != nil {
		return nil, nil, err
	}
	visible, ura := []TileID{}, []TileID{}
	for i := range d {
		if s.Revealed[i] {
			visible = append(visible, d[i])
			ura = append(ura, u[i])
		}
	}
	return visible, ura, nil
}

func actionParameters(a action) ([]byte, error) {
	return json.Marshal(struct {
		Tiles     []TileID `json:"tiles,omitempty"`
		MeldIndex int      `json:"meld_index,omitempty"`
	}{a.Tiles, a.MeldIndex})
}
