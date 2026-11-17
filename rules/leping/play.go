package leping

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	api "mahjong/pkg/engineapi"
)

func without(hand []Tile, remove ...Tile) ([]Tile, bool) {
	out := slices.Clone(hand)
	for _, t := range remove {
		i := slices.Index(out, t)
		if i < 0 {
			return nil, false
		}
		out = append(out[:i], out[i+1:]...)
	}
	return out, true
}
func (s *state) evaluate(seat int, self bool) (Evaluation, error) {
	p := s.Players[seat]
	if p.BlockWin {
		return Evaluation{}, fault("ILLEGAL_ACTION")
	}
	hand := slices.Clone(p.Hand)
	ctx := Context{}
	if self {
		if p.Drawn < 0 {
			return Evaluation{}, fault("ILLEGAL_ACTION")
		}
		ctx.Kan = s.KanTurn
		ctx.Heaven = seat == s.Dealer && !s.Interrupted && len(p.River) == 0 && p.Draws == 1
	} else {
		if s.Pending == nil {
			return Evaluation{}, fault("ILLEGAL_ACTION")
		}
		if p.MissedWin[s.Pending.Tile.Type()] {
			return Evaluation{}, fault("ILLEGAL_ACTION")
		}
		hand = append(hand, s.Pending.Tile)
		ctx.ClaimedBonus = s.Pending.Tile.Type() == s.bonus()
		ctx.Rob = s.Pending.Kind == "rob"
		ctx.Earth = s.Pending.Kind == "discard" && !s.Interrupted && s.Pending.Seat == s.Dealer && len(s.Players[s.Dealer].River) == 1 && s.totalDiscards() == 1
	}
	return Evaluate(hand, p.Melds, s.bonus(), ctx)
}
func (s *state) totalDiscards() int {
	n := 0
	for _, p := range s.Players {
		n += len(p.River)
	}
	return n
}
func (s *state) legal(seat int) []action {
	if seat < 0 || seat > 3 || !s.Actors[seat] || s.Choices[seat] != nil {
		return nil
	}
	p := s.Players[seat]
	out := []action{}
	if s.Phase == "response" {
		out = append(out, action{Kind: "pass"})
		if _, err := s.evaluate(seat, false); err == nil {
			out = append(out, action{Kind: "ron"})
		}
		if s.Pending.Kind != "discard" || s.Wall.remaining() == 0 {
			return out
		}
		typ := s.Pending.Tile.Type()
		var same []Tile
		for _, t := range p.Hand {
			if t.Type() == typ {
				same = append(same, t)
			}
		}
		if !p.MissedPon[typ] {
			for i := 0; i < len(same); i++ {
				for j := i + 1; j < len(same); j++ {
					out = append(out, action{Kind: "pon", Tiles: []Tile{same[i], same[j]}})
				}
			}
		}
		if len(same) == 3 && s.Wall.Supplement < 17 {
			out = append(out, action{Kind: "minkan", Tiles: same})
		}
		if seat == next(s.Pending.Seat) {
			for i, a := range p.Hand {
				for _, b := range p.Hand[i+1:] {
					if chiTypes(a.Type(), b.Type(), typ) {
						out = append(out, action{Kind: "chi", Tiles: []Tile{a, b}})
					}
				}
			}
		}
		return out
	}
	if s.Phase != "turn" && s.Phase != "kan_choice" {
		return nil
	}
	if _, err := s.evaluate(seat, true); err == nil {
		out = append(out, action{Kind: "tsumo"})
	}
	if s.Phase == "kan_choice" {
		return append(out, action{Kind: "pass"})
	}
	bonus := 0
	for _, t := range p.Hand {
		if t.Type() == s.bonus() {
			bonus++
		}
	}
	if bonus == 4 && p.Drawn >= 0 {
		out = append(out, action{Kind: "reward"})
	}
	for _, t := range p.Hand {
		out = append(out, action{Kind: "discard", Tiles: []Tile{t}})
	}
	if s.Wall.remaining() > 0 && s.Wall.Supplement < 17 {
		for typ := Type(0); typ < 34; typ++ {
			var same []Tile
			for _, t := range p.Hand {
				if t.Type() == typ {
					same = append(same, t)
				}
			}
			if len(same) == 4 {
				out = append(out, action{Kind: "ankan", Tiles: same})
			}
		}
		for i, m := range p.Melds {
			if m.Kind == "pon" {
				for _, t := range p.Hand {
					if t.Type() == m.Tiles[0].Type() {
						out = append(out, action{Kind: "kakan", Tiles: []Tile{t}, Meld: i})
					}
				}
			}
		}
	}
	return out
}
func (s *state) options(seat int) []api.ActionOption {
	var out []api.ActionOption
	for i, a := range s.legal(seat) {
		b, _ := json.Marshal(a)
		out = append(out, api.ActionOption{ID: fmt.Sprintf("%s/%d/%d", s.id("decision"), seat, i), Type: "leping." + a.Kind, Parameters: b})
	}
	return out
}
func (e *Engine) Handle(v api.State, in api.Input) (api.Transition, error) {
	old, err := checked(v)
	if err != nil {
		return api.Transition{}, err
	}
	if in.ExpectedRevision != old.Revision {
		return api.Transition{}, fault("REVISION_MISMATCH")
	}
	if in.ID == "" || in.ID == old.LastInput {
		return api.Transition{}, fault("INVALID_PARAMETERS")
	}
	s, err := clone(old)
	if err != nil {
		return api.Transition{}, err
	}
	s.Revision++
	s.LastInput = in.ID
	t := api.Transition{BaseRevision: old.Revision, NextRevision: s.Revision}
	switch in.Kind {
	case "player_action":
		if in.Action == nil || in.Timeout != nil || in.Entropy != nil || in.ContinueID != "" {
			return api.Transition{}, fault("INVALID_PARAMETERS")
		}
		a := in.Action
		seat := s.seat(a.SeatID)
		if a.DecisionID != s.id("decision") {
			return api.Transition{}, fault("STALE_DECISION")
		}
		found := false
		for i, opt := range s.options(seat) {
			if a.ActionID == opt.ID {
				want := s.legal(seat)[i]
				var actual action
				if strict(a.Parameters, &actual) != nil || !reflect.DeepEqual(actual, want) {
					return api.Transition{}, fault("INVALID_PARAMETERS")
				}
				if err := s.choose(seat, want, &t); err != nil {
					return api.Transition{}, err
				}
				found = true
				break
			}
		}
		if !found {
			return api.Transition{}, fault("ILLEGAL_ACTION")
		}
	case "timeout":
		if in.Timeout == nil || in.Action != nil || in.Entropy != nil || in.ContinueID != "" {
			return api.Transition{}, fault("INVALID_PARAMETERS")
		}
		if in.Timeout.DecisionID != s.id("decision") || in.Timeout.Generation != s.Generation {
			return api.Transition{}, fault("STALE_DECISION")
		}
		switch s.Phase {
		case "response":
			for i, a := range s.Actors {
				if a && s.Choices[i] == nil {
					s.recordMisses(i, action{Kind: "pass"})
					s.Choices[i] = &action{Kind: "pass"}
				}
			}
			if err := s.resolve(&t); err != nil {
				return api.Transition{}, err
			}
		case "kan_choice":
			if err := s.choose(s.Turn, action{Kind: "pass"}, &t); err != nil {
				return api.Transition{}, err
			}
		case "turn":
			p := s.Players[s.Turn]
			tile := p.Hand[len(p.Hand)-1]
			if p.Drawn >= 0 {
				tile = Tile(p.Drawn)
			}
			if err := s.choose(s.Turn, action{Kind: "discard", Tiles: []Tile{tile}}, &t); err != nil {
				return api.Transition{}, err
			}
		default:
			return api.Transition{}, fault("STALE_DECISION")
		}
	case "continue":
		if in.Action != nil || in.Timeout != nil || in.Entropy != nil || s.Phase != "settlement" || in.ContinueID != s.id("continue") {
			return api.Transition{}, fault("STALE_DECISION")
		}
		s.Hand++
		s.Dealer = s.NextDealer
		s.Sequence++
		s.Phase = "entropy"
	case "entropy":
		if in.Action != nil || in.Timeout != nil || in.ContinueID != "" || in.Entropy == nil || s.Phase != "entropy" || in.Entropy.RequestID != s.id("entropy") || len(in.Entropy.Material) != 32 {
			return api.Transition{}, fault("INVALID_PARAMETERS")
		}
		if err := s.deal(in.Entropy.Material); err != nil {
			return api.Transition{}, err
		}
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "hand_started", Progress: s.progress()})
	default:
		return api.Transition{}, fault("INVALID_PARAMETERS")
	}
	return e.commit(old, s, t)
}
func (s *state) recordMisses(seat int, a action) {
	if s.Phase != "response" {
		return
	}
	typ := s.Pending.Tile.Type()
	for _, option := range s.legal(seat) {
		if option.Kind == "ron" && a.Kind != "ron" {
			s.Players[seat].MissedWin[typ] = true
		}
		if option.Kind == "pon" && a.Kind != "pon" && a.Kind != "minkan" {
			s.Players[seat].MissedPon[typ] = true
		}
	}
}
func (s *state) choose(seat int, a action, t *api.Transition) error {
	if s.Phase == "response" {
		s.recordMisses(seat, a)
		s.Choices[seat] = &a
		for i, active := range s.Actors {
			if active && s.Choices[i] == nil {
				return nil
			}
		}
		return s.resolve(t)
	}
	p := &s.Players[seat]
	switch a.Kind {
	case "tsumo":
		score, err := s.evaluate(seat, true)
		if err != nil {
			return err
		}
		tile := Tile(p.Drawn)
		return s.finish("tsumo", []int{seat}, seat, &tile, []Evaluation{score}, t)
	case "reward":
		return s.finish("reward", []int{seat}, seat, nil, nil, t)
	case "pass":
		if s.Phase != "kan_choice" {
			return fault("ILLEGAL_ACTION")
		}
		if _, err := s.evaluate(seat, true); err == nil {
			p.MissedWin[Tile(p.Drawn).Type()] = true
		}
		s.responses()
		return nil
	case "discard":
		tile := a.Tiles[0]
		if _, err := s.evaluate(seat, true); err == nil {
			p.MissedWin[Tile(p.Drawn).Type()] = true
		}
		hand, ok := without(p.Hand, tile)
		if !ok {
			return fault("ILLEGAL_ACTION")
		}
		p.Hand = hand
		if tile.Type() == s.bonus() {
			p.BonusDiscards++
			if p.Drawn >= 0 {
				p.BlockWin = true
			}
		}
		p.Drawn = -1
		p.River = append(p.River, riverTile{Tile: tile})
		s.Pending = &pending{Kind: "discard", Seat: seat, Tile: tile}
		s.KanTurn = false
		if reason := s.specialDraw(); reason != "" {
			return s.finish(reason, nil, seat, nil, nil, t)
		}
		s.responses()
		return nil
	case "ankan", "kakan":
		s.Interrupted = true
		if a.Kind == "ankan" {
			hand, ok := without(p.Hand, a.Tiles...)
			if !ok {
				return fault("ILLEGAL_ACTION")
			}
			p.Hand = hand
			p.Melds = append(p.Melds, Meld{Kind: "ankan", Tiles: slices.Clone(a.Tiles), From: -1, Discard: -1})
		} else {
			hand, ok := without(p.Hand, a.Tiles...)
			if !ok {
				return fault("ILLEGAL_ACTION")
			}
			p.Hand = hand
			p.Melds[a.Meld].Kind = "kakan"
			p.Melds[a.Meld].Tiles = append(p.Melds[a.Meld].Tiles, a.Tiles[0])
		}
		if err := s.draw(seat, true); err != nil {
			return err
		}
		if a.Kind == "kakan" {
			s.Pending = &pending{Kind: "rob", Seat: seat, Tile: a.Tiles[0], Meld: a.Meld}
			s.open("kan_choice", one(seat))
		}
		return nil
	}
	return fault("ILLEGAL_ACTION")
}
func (s *state) resolve(t *api.Transition) error {
	source := s.Pending.Seat
	if s.Pending.Kind == "discard" {
		for seat := next(source); seat != source; seat = next(seat) {
			if a := s.Choices[seat]; a != nil && a.Kind == "minkan" {
				return s.call(seat, *a)
			}
		}
	}
	var winners []int
	var scores []Evaluation
	for seat := next(source); seat != source; seat = next(seat) {
		if a := s.Choices[seat]; a != nil && a.Kind == "ron" {
			score, err := s.evaluate(seat, false)
			if err != nil {
				return err
			}
			winners = append(winners, seat)
			scores = append(scores, score)
		}
	}
	if len(winners) > 0 {
		tile := s.Pending.Tile
		reason := "ron"
		if s.Pending.Kind == "rob" {
			reason = "rob"
		}
		return s.finish(reason, winners, source, &tile, scores, t)
	}
	if s.Pending.Kind == "rob" {
		s.Pending = nil
		s.turn()
		return nil
	}
	for _, kind := range []string{"pon", "chi"} {
		for seat := next(source); seat != source; seat = next(seat) {
			if a := s.Choices[seat]; a != nil && a.Kind == kind {
				return s.call(seat, *a)
			}
		}
	}
	s.Pending = nil
	if s.Wall.remaining() == 0 {
		return s.exhaustive(t)
	}
	return s.draw(next(source), false)
}
func (s *state) call(seat int, a action) error {
	source := s.Pending.Seat
	tile := s.Pending.Tile
	p := &s.Players[seat]
	hand, ok := without(p.Hand, a.Tiles...)
	if !ok {
		return fault("ILLEGAL_ACTION")
	}
	p.Hand = hand
	p.Drawn = -1
	s.advance(source, seat)
	s.clearBlocks(seat)
	s.Interrupted = true
	index := len(s.Players[source].River) - 1
	s.Players[source].River[index].Called = true
	ts := append(slices.Clone(a.Tiles), tile)
	slices.Sort(ts)
	p.Melds = append(p.Melds, Meld{Kind: a.Kind, Tiles: ts, From: source, Discard: index})
	s.Turn = seat
	s.Pending = nil
	if a.Kind == "minkan" {
		if err := s.draw(seat, true); err != nil {
			return err
		}
		s.Pending = &pending{Kind: "rob", Seat: seat, Tile: tile, Meld: len(p.Melds) - 1}
		s.open("kan_choice", one(seat))
		return nil
	}
	s.KanTurn = false
	s.turn()
	return nil
}
func (s *state) specialDraw() string {
	if s.Interrupted {
		return ""
	}
	var first []Tile
	for seat, n := s.Dealer, 0; n < 4; seat, n = next(seat), n+1 {
		r := s.Players[seat].River
		if len(r) > 1 {
			return ""
		}
		if len(r) == 1 {
			first = append(first, r[0].Tile)
		}
	}
	count := 0
	for _, t := range first {
		if t.Type() == s.Wall.indicator().Type() {
			count++
		}
	}
	if count == 3 {
		return "three_indicators"
	}
	if len(first) == 4 {
		typ := first[0].Type()
		for _, t := range first {
			if t.Type() != typ {
				return ""
			}
		}
		return "four_identical"
	}
	return ""
}
func (s *state) exhaustive(t *api.Transition) error {
	for i, p := range s.Players {
		n := 0
		for _, tile := range p.Hand {
			if tile.Type() == s.bonus() {
				n++
			}
		}
		if n == 4 {
			return s.finish("exhaustive_reward", []int{i}, i, nil, nil, t)
		}
	}
	return s.finish("exhaustive", nil, -1, nil, nil, t)
}
