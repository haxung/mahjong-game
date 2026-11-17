package riichi

import (
	"bytes"
	"slices"

	api "mahjong/pkg/engineapi"
)

func (e *Engine) Handle(v api.State, in api.Input) (api.Transition, error) {
	old, err := checkedState(v)
	if err != nil {
		return api.Transition{}, err
	}
	if in.ExpectedRevision != old.Revision {
		return api.Transition{}, engineError("REVISION_MISMATCH")
	}
	if in.ID == "" || len(in.ID) > 256 || in.ID == old.LastInput {
		return api.Transition{}, engineError("INVALID_PARAMETERS")
	}
	s, err := cloneState(old)
	if err != nil {
		return api.Transition{}, err
	}
	t := api.Transition{BaseRevision: old.Revision, NextRevision: old.Revision + 1}
	s.Revision++
	s.LastInput = in.ID
	switch in.Kind {
	case "player_action":
		if in.Action == nil || in.Timeout != nil || in.Entropy != nil || in.ContinueID != "" {
			return api.Transition{}, engineError("INVALID_PARAMETERS")
		}
		a := in.Action
		seat := s.seat(a.SeatID)
		if seat < 0 {
			return api.Transition{}, engineError("ILLEGAL_ACTION")
		}
		if (s.Phase != "turn" && s.Phase != "response") || a.DecisionID != s.id("decision") {
			return api.Transition{}, engineError("STALE_DECISION")
		}
		choices, err := s.legal(seat)
		if err != nil {
			return api.Transition{}, err
		}
		index := -1
		for i := range choices {
			if s.actionID(seat, i) == a.ActionID {
				index = i
				break
			}
		}
		if index < 0 {
			return api.Transition{}, engineError("ILLEGAL_ACTION")
		}
		// IDs select concrete tile choices; parameters cannot override them.
		if !emptyObject(a.Parameters) {
			expected, err := actionParameters(choices[index])
			if err != nil {
				return api.Transition{}, err
			}
			expected, err = api.CanonicalJSON(expected)
			if err != nil {
				return api.Transition{}, err
			}
			actual, err := api.CanonicalJSON(a.Parameters)
			if err != nil || !bytes.Equal(expected, actual) {
				return api.Transition{}, engineError("INVALID_PARAMETERS")
			}
		}
		if err = s.choose(seat, choices[index], &t); err != nil {
			return api.Transition{}, err
		}
	case "timeout":
		if in.Timeout == nil || in.Action != nil || in.Entropy != nil || in.ContinueID != "" {
			return api.Transition{}, engineError("INVALID_PARAMETERS")
		}
		if (s.Phase != "turn" && s.Phase != "response") || in.Timeout.DecisionID != s.id("decision") || in.Timeout.Generation != s.Decision.Generation {
			return api.Transition{}, engineError("STALE_DECISION")
		}
		number := s.Sequence
		for seat := 0; seat < 4; seat++ {
			if s.Sequence != number || !s.Decision.Actors[seat] || s.Decision.Choices[seat] != nil {
				continue
			}
			choices, err := s.legal(seat)
			if err != nil {
				return api.Transition{}, err
			}
			choice, ok := s.defaultAction(seat, choices)
			if !ok {
				return api.Transition{}, engineError("ENGINE_INVARIANT_BROKEN")
			}
			if err = s.choose(seat, choice, &t); err != nil {
				return api.Transition{}, err
			}
		}
	case "continue":
		if in.Action != nil || in.Timeout != nil || in.Entropy != nil || s.Phase != "settlement" || in.ContinueID != s.id("continue") {
			return api.Transition{}, engineError("STALE_DECISION")
		}
		previousDealer := s.Dealer
		s.Dealer = s.NextDealer
		s.HandNumber = s.NextHandNumber
		s.Honba = s.NextHonba
		s.HandSerial++
		if previousDealer != s.Dealer {
			t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "dealer_changed", Progress: s.progress()})
		}
		s.Phase = "entropy"
		s.Sequence++
	case "entropy":
		if in.Action != nil || in.Timeout != nil || in.ContinueID != "" || in.Entropy == nil || s.Phase != "entropy" || in.Entropy.RequestID != s.id("entropy") || len(in.Entropy.Material) != 32 {
			return api.Transition{}, engineError("INVALID_PARAMETERS")
		}
		if err = s.deal(in.Entropy.Material); err != nil {
			return api.Transition{}, err
		}
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "hand_started", Progress: s.progress()})
	default:
		return api.Transition{}, engineError("INVALID_PARAMETERS")
	}
	return e.commit(old, s, t)
}
func (s *tableState) defaultAction(seat int, choices []action) (action, bool) {
	for _, a := range choices {
		if a.Kind == "tsumo" || a.Kind == "ron" {
			return a, true
		}
	}
	for _, a := range choices {
		if a.Kind == "pass" {
			return a, true
		}
	}
	for _, a := range choices {
		if a.Kind == "discard" && len(a.Tiles) == 1 && int(a.Tiles[0]) == s.Players[seat].Drawn {
			return a, true
		}
	}
	for _, a := range choices {
		if a.Kind == "discard" {
			return a, true
		}
	}
	return action{}, false
}
func (s *tableState) choose(seat int, a action, t *api.Transition) error {
	if s.Phase == "response" {
		copyAction := a
		s.Decision.Choices[seat] = &copyAction
		for i, actor := range s.Decision.Actors {
			if actor && s.Decision.Choices[i] == nil {
				return nil
			}
		}
		return s.resolve(t)
	}
	p := &s.Players[seat]
	switch a.Kind {
	case "discard", "riichi_discard":
		tile := a.Tiles[0]
		rest, ok := without(p.Hand, tile)
		if !ok {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		p.Hand = rest
		p.Drawn = -1
		p.Rinshan = false
		p.Discards = append(p.Discards, discard{Tile: tile, Declaration: a.Kind == "riichi_discard"})
		s.Indicators += s.DelayedIndicators
		s.DelayedIndicators = 0
		for index := 0; index <= len(s.KanOwners); index++ {
			s.Revealed[index] = true
		}
		s.Pending = &pending{Kind: "discard", Seat: seat, Tile: tile, Riichi: a.Kind == "riichi_discard"}
		s.openResponse()
		return nil
	case "tsumo":
		return s.win([]int{seat}, -1, t)
	case "kyuushu":
		return s.drawEnd("kyuushu", seat, t)
	case "ankan", "kakan":
		s.interrupt()
		tile := a.Tiles[0]
		if a.Kind == "ankan" && p.Drawn >= 0 && slices.Contains(a.Tiles, TileID(p.Drawn)) {
			tile = TileID(p.Drawn)
		}
		s.Pending = &pending{Kind: a.Kind, Seat: seat, Tile: tile, Tiles: slices.Clone(a.Tiles), MeldIndex: a.MeldIndex}
		s.openResponse()
		return nil
	}
	return engineError("ILLEGAL_ACTION")
}
func (s *tableState) openResponse() {
	s.Phase = "response"
	s.Sequence++
	s.Decision = decision{Number: s.Sequence, Generation: s.Revision}
	for i := 0; i < 4; i++ {
		s.Decision.Actors[i] = i != s.Pending.Seat
	}
}
func (s *tableState) interrupt() {
	s.Interrupted = true
	for i := range s.Players {
		s.Players[i].Ippatsu = false
	}
}
func (s *tableState) resolve(t *api.Transition) error {
	pending := s.Pending
	winners := []int{}
	for distance := 1; distance <= 3; distance++ {
		seat := (pending.Seat + distance) % 4
		choice := s.Decision.Choices[seat]
		if choice == nil {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		if choice.Kind == "ron" {
			winners = append(winners, seat)
			continue
		}
		waits, err := Waits(s.Players[seat].Hand, s.melds(seat))
		if err != nil {
			return err
		}
		eligible := true
		if pending.Kind == "ankan" {
			eligible = false
			c, err := validateHand(append(slices.Clone(s.Players[seat].Hand), pending.Tile), s.melds(seat), 14)
			if err != nil {
				return err
			}
			for _, shape := range decompositions(c, s.melds(seat)) {
				eligible = eligible || shape.special == "kokushi"
			}
		}
		if eligible && slices.Contains(waits, pending.Tile.Type()) {
			p := &s.Players[seat]
			if p.Riichi {
				p.Permanent = true
			} else {
				p.Temporary = true
			}
		}
	}
	if len(winners) > 0 {
		return s.win(winners, pending.Seat, t)
	}
	if pending.Kind != "discard" {
		return s.finishKan(pending.Seat, *pending)
	}
	source := &s.Players[pending.Seat]
	if pending.Riichi {
		source.Riichi = true
		source.Double = len(source.Discards) == 1 && !s.Interrupted
		source.Ippatsu = true
		if err := s.applyLedger("riichi", []Transfer{{pending.Seat, 4, 1000}}, t); err != nil {
			return err
		}
	}
	riichiCount := 0
	for _, p := range s.Players {
		if p.Riichi {
			riichiCount++
		}
	}
	if riichiCount == 4 {
		return s.drawEnd("four_riichi", -1, t)
	}
	if !s.Interrupted {
		wind := TileType(34)
		four := true
		for _, p := range s.Players {
			if len(p.Discards) != 1 {
				four = false
				break
			}
			face := p.Discards[0].Tile.Type()
			if face < 27 || face > 30 || wind != 34 && face != wind {
				four = false
				break
			}
			wind = face
		}
		if four {
			return s.drawEnd("four_winds", -1, t)
		}
	}
	if len(s.KanOwners) == 4 {
		same := true
		for _, owner := range s.KanOwners {
			same = same && owner == s.KanOwners[0]
		}
		if !same {
			return s.drawEnd("four_kans", -1, t)
		}
	}
	// Resolve at a fixed priority and clockwise order, never arrival order.
	for _, kind := range []string{"pon", "minkan", "chi"} {
		for distance := 1; distance <= 3; distance++ {
			seat := (pending.Seat + distance) % 4
			choice := s.Decision.Choices[seat]
			if choice.Kind != kind {
				continue
			}
			source.Ippatsu = false
			return s.call(seat, *choice)
		}
	}
	if !pending.Riichi {
		source.Ippatsu = false
	}
	s.Pending = nil
	if s.Wall.Remaining() == 0 {
		return s.drawEnd("exhaustive", -1, t)
	}
	return s.draw((pending.Seat+1)%4, false)
}
func (s *tableState) call(seat int, a action) error {
	pending := *s.Pending
	source := &s.Players[pending.Seat]
	index := len(source.Discards) - 1
	source.Discards[index].Called = true
	p := &s.Players[seat]
	rest, ok := without(p.Hand, a.Tiles...)
	if !ok {
		return engineError("ENGINE_INVARIANT_BROKEN")
	}
	p.Hand = rest
	kind := Chi
	if a.Kind == "pon" {
		kind = Pon
	}
	if a.Kind == "minkan" {
		kind = OpenKan
	}
	meld := Meld{Kind: kind, Tiles: append(slices.Clone(a.Tiles), pending.Tile)}
	slices.Sort(meld.Tiles)
	if kind != Chi {
		s.establishResponsibility(seat, pending.Seat, pending.Tile.Type())
	}
	p.Melds = append(p.Melds, tableMeld{Meld: meld, From: pending.Seat, Discard: index})
	p.Drawn = -1
	p.Rinshan = false
	s.interrupt()
	s.Pending = nil
	s.Turn = seat
	if kind == OpenKan {
		s.KanOwners = append(s.KanOwners, seat)
		s.Indicators++
		s.Revealed[len(s.KanOwners)] = true
		return s.draw(seat, true)
	}
	s.Phase = "turn"
	s.openTurn()
	return nil
}
func (s *tableState) establishResponsibility(seat, source int, tile TileType) {
	name := ""
	needed := 0
	if tile >= 31 {
		name = "daisangen"
		needed = 2
	} else if tile >= 27 {
		name = "daisuushii"
		needed = 3
	} else {
		return
	}
	count := 0
	for _, m := range s.Players[seat].Melds {
		if m.Meld.Kind == ClosedKan || m.Meld.Kind == Chi {
			continue
		}
		typ := m.Meld.Tiles[0].Type()
		if name == "daisangen" && typ >= 31 || name == "daisuushii" && typ >= 27 && typ <= 30 {
			count++
		}
	}
	if count == needed {
		if s.Players[seat].Responsibility == nil {
			s.Players[seat].Responsibility = map[string]int{}
		}
		s.Players[seat].Responsibility[name] = source
	}
}
func (s *tableState) finishKan(seat int, proposal pending) error {
	p := &s.Players[seat]
	rest, ok := without(p.Hand, proposal.Tiles...)
	if !ok {
		return engineError("ENGINE_INVARIANT_BROKEN")
	}
	p.Hand = rest
	p.Drawn = -1
	if proposal.Kind == "ankan" {
		p.Melds = append(p.Melds, tableMeld{Meld: Meld{Kind: ClosedKan, Tiles: proposal.Tiles}, From: -1, Discard: -1})
		s.Indicators++
		s.Revealed[len(s.KanOwners)+1] = true
	} else {
		if proposal.MeldIndex < 0 || proposal.MeldIndex >= len(p.Melds) || p.Melds[proposal.MeldIndex].Meld.Kind != Pon {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		m := &p.Melds[proposal.MeldIndex].Meld
		m.Kind = AddedKan
		m.Tiles = append(m.Tiles, proposal.Tile)
		slices.Sort(m.Tiles)
		s.DelayedIndicators++
	}
	s.KanOwners = append(s.KanOwners, seat)
	s.Pending = nil
	return s.draw(seat, true)
}
