package leping

import (
	"encoding/json"
	"slices"

	api "mahjong/pkg/engineapi"
)

type visiblePlayer struct {
	Seat          api.SeatID  `json:"seat"`
	Points        int         `json:"points"`
	HandCount     int         `json:"hand_count"`
	Hand          []Tile      `json:"hand,omitempty"`
	Melds         []Meld      `json:"melds"`
	River         []riverTile `json:"discards"`
	BonusDiscards int         `json:"bonus_discards"`
}

func (e *Engine) Observe(v api.State, viewer api.Viewer) (api.Observation, error) {
	s, err := checked(v)
	if err != nil {
		return api.Observation{}, err
	}
	seat := -1
	if viewer.Public {
		if viewer.SeatID != "" {
			return api.Observation{}, fault("INVALID_PARAMETERS")
		}
	} else {
		seat = s.seat(viewer.SeatID)
		if seat < 0 {
			return api.Observation{}, fault("INVALID_PARAMETERS")
		}
	}
	pub := struct {
		PaymentCap int              `json:"payment_cap"`
		DecisionID string           `json:"decision_id,omitempty"`
		HandID     string           `json:"hand_id"`
		Dealer     api.SeatID       `json:"dealer"`
		Turn       api.SeatID       `json:"turn"`
		HandNumber int              `json:"hand_number"`
		Limit      int              `json:"limit"`
		Phase      string           `json:"phase"`
		Remaining  int              `json:"remaining"`
		Indicator  Tile             `json:"indicator"`
		Bonus      Type             `json:"bonus"`
		Dice       [2][2]int        `json:"dice"`
		Players    [4]visiblePlayer `json:"players"`
		Result     *handResultView  `json:"result,omitempty"`
		Final      []standing       `json:"final,omitempty"`
	}{PaymentCap: s.PaymentCap, HandID: s.handID(), Dealer: s.Seats[s.Dealer], Turn: s.Seats[s.Turn], HandNumber: s.Hand, Limit: s.Limit, Phase: s.Phase, Remaining: s.Wall.remaining(), Indicator: s.Wall.indicator(), Bonus: s.bonus(), Dice: s.Wall.Dice, Result: s.handResult()}
	for i, p := range s.Players {
		pub.Players[i] = visiblePlayer{Seat: s.Seats[i], Points: s.Points[i], HandCount: len(p.Hand), Melds: slices.Clone(p.Melds), River: p.River, BonusDiscards: p.BonusDiscards}
		if s.Result == nil {
			for j, m := range pub.Players[i].Melds {
				if m.Kind == "ankan" {
					pub.Players[i].Melds[j].Tiles = nil
				}
			}
		}
		if s.Result != nil {
			pub.Players[i].Hand = slices.Clone(p.Hand)
		}
	}
	if s.Phase == "ended" {
		pub.Final = s.standings()
	}
	if s.Phase == "turn" || s.Phase == "response" || s.Phase == "kan_choice" {
		pub.DecisionID = s.id("decision")
	}
	public, err := json.Marshal(pub)
	if err != nil {
		return api.Observation{}, err
	}
	out := api.Observation{Version: schema, Public: public}
	if seat >= 0 {
		p := s.Players[seat]
		waits := s.standingWaits(seat)
		private, err := json.Marshal(struct {
			Waits        []Type          `json:"waits"`
			DiscardWaits map[Tile][]Type `json:"discard_waits"`
			Melds        []Meld          `json:"melds"`
			Hand         []Tile          `json:"hand"`
			Tenpai       bool            `json:"tenpai"`
			Drawn        int             `json:"drawn"`
			Blocked      bool            `json:"blocked"`
			MissedPon    [34]bool        `json:"missed_pon"`
			MissedWin    [34]bool        `json:"missed_win"`
		}{waits, s.discardWaits(seat), p.Melds, p.Hand, len(waits) > 0, p.Drawn, p.BlockWin, p.MissedPon, p.MissedWin})
		if err != nil {
			return api.Observation{}, err
		}
		out.Private = private
		out.Actions = s.options(seat)
	}
	return out, nil
}

// Structural readiness ignores temporary win restrictions and uses only the standing hand.
func (s *state) tenpai(seat int) bool {
	return len(s.standingWaits(seat)) > 0
}

func (s *state) standingWaits(seat int) []Type {
	p := s.Players[seat]
	hand := p.Hand
	if len(hand)+3*len(p.Melds) == 14 && p.Drawn >= 0 {
		var ok bool
		hand, ok = without(hand, Tile(p.Drawn))
		if !ok {
			return nil
		}
	}
	if len(hand)+3*len(p.Melds) != 13 {
		return nil
	}
	return s.waits(seat, hand)
}

func (s *state) waits(seat int, hand []Tile) []Type {
	p := s.Players[seat]
	if len(hand)+3*len(p.Melds) != 13 {
		return nil
	}
	var waits []Type
	var c, total [34]uint8
	for _, tile := range hand {
		c[tile.Type()]++
		total[tile.Type()]++
	}
	for _, meld := range p.Melds {
		for _, tile := range meld.Tiles {
			total[tile.Type()]++
		}
	}
	structural := func(counts [34]uint8, wild int) bool {
		return complete(counts, wild, 4-len(p.Melds), false, allTypes()) || len(p.Melds) == 0 && (pairs(counts, wild) || unconnected(counts, wild))
	}
	for tile := range c {
		if total[tile] >= 4 {
			continue
		}
		next := c
		next[tile]++
		if structural(next, 0) {
			waits = append(waits, Type(tile))
			continue
		}
		wild := int(next[s.bonus()])
		next[s.bonus()] = 0
		if wild > 0 && structural(next, wild) {
			waits = append(waits, Type(tile))
		}
	}
	return waits
}

func (s *state) discardWaits(seat int) map[Tile][]Type {
	p := s.Players[seat]
	if s.Phase != "turn" || s.Turn != seat || len(p.Hand)+3*len(p.Melds) != 14 {
		return nil
	}
	out := make(map[Tile][]Type)
	byType := make(map[Type][]Type)
	for _, tile := range p.Hand {
		waits, exists := byType[tile.Type()]
		if !exists {
			hand, _ := without(p.Hand, tile)
			waits = s.waits(seat, hand)
			byType[tile.Type()] = waits
		}
		if len(waits) > 0 {
			out[tile] = waits
		}
	}
	return out
}
