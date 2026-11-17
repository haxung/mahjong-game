package riichi

import (
	"encoding/json"
	"slices"

	api "mahjong/pkg/engineapi"
)

type visiblePlayer struct {
	Seat      api.SeatID  `json:"seat"`
	Points    int         `json:"points"`
	HandCount int         `json:"hand_count"`
	Hand      []TileID    `json:"hand,omitempty"`
	Melds     []tableMeld `json:"melds"`
	Discards  []discard   `json:"discards"`
	Riichi    bool        `json:"riichi"`
	Double    bool        `json:"double_riichi"`
}
type publicView struct {
	FinalSettlement    *SettlementBreakdown `json:"final_settlement,omitempty"`
	HandID             string               `json:"hand_id"`
	Dealer             api.SeatID           `json:"dealer"`
	Round              int                  `json:"hand_number"`
	Honba              int                  `json:"honba"`
	Pool               int                  `json:"riichi_sticks"`
	Remaining          int                  `json:"remaining"`
	Turn               api.SeatID           `json:"turn"`
	Phase              string               `json:"phase"`
	DecisionID         string               `json:"decision_id,omitempty"`
	Players            [4]visiblePlayer     `json:"players"`
	IndicatorPositions []int                `json:"indicator_positions"`
	Indicators         []TileID             `json:"indicators"`
	UraIndicators      []TileID             `json:"ura_indicators,omitempty"`
	Result             *handView            `json:"result,omitempty"`
	Final              []standingView       `json:"final,omitempty"`
	KanProposal        *struct {
		Seat api.SeatID
		Kind string
		Tile TileType
	} `json:"kan_proposal,omitempty"`
}

func (e *Engine) Observe(v api.State, viewer api.Viewer) (api.Observation, error) {
	s, err := checkedState(v)
	if err != nil {
		return api.Observation{}, err
	}
	seat := -1
	if viewer.Public {
		if viewer.SeatID != "" {
			return api.Observation{}, engineError("INVALID_PARAMETERS")
		}
	} else {
		seat = s.seat(viewer.SeatID)
		if seat < 0 {
			return api.Observation{}, engineError("INVALID_PARAMETERS")
		}
	}
	pub := publicView{FinalSettlement: s.FinalSettlement, HandID: s.handID(), Dealer: s.Seats[s.Dealer], Round: s.HandNumber, Honba: s.Honba, Pool: s.Pool, Remaining: s.Wall.Remaining(), Turn: s.Seats[s.Turn], Phase: s.Phase, Result: s.handView(), Final: s.standingsView()}
	indicators, ura, err := s.indicatorTiles()
	if err != nil {
		return api.Observation{}, err
	}
	pub.Indicators = indicators
	pub.IndicatorPositions = []int{}
	for position, revealed := range s.Revealed {
		if revealed {
			pub.IndicatorPositions = append(pub.IndicatorPositions, position)
		}
	}
	if s.Phase == "turn" || s.Phase == "response" {
		pub.DecisionID = s.id("decision")
	}
	if s.Pending != nil && s.Pending.Kind != "discard" {
		pub.KanProposal = &struct {
			Seat api.SeatID
			Kind string
			Tile TileType
		}{s.Seats[s.Pending.Seat], s.Pending.Kind, s.Pending.Tile.Type()}
	}
	for i, p := range s.Players {
		pub.Players[i] = visiblePlayer{Seat: s.Seats[i], Points: s.Points[i], HandCount: len(p.Hand), Melds: p.Melds, Discards: p.Discards, Riichi: p.Riichi, Double: p.Double}
		if s.Result != nil && s.Result.Reveal[i] {
			pub.Players[i].Hand = slices.Clone(p.Hand)
			if s.Result.WinningTile != nil && slices.Contains(s.Result.Winners, i) && !slices.Contains(pub.Players[i].Hand, *s.Result.WinningTile) {
				pub.Players[i].Hand = append(pub.Players[i].Hand, *s.Result.WinningTile)
			}
			if p.Riichi && slices.Contains(s.Result.Winners, i) && s.Result.Reason != "nagashi" {
				pub.UraIndicators = ura
			}
		}
	}
	public, err := json.Marshal(pub)
	if err != nil {
		return api.Observation{}, err
	}
	observation := api.Observation{Version: engineSchema, Public: public}
	if seat >= 0 {
		status, err := s.privateView(seat)
		if err != nil {
			return api.Observation{}, err
		}
		private, err := json.Marshal(status)
		if err != nil {
			return api.Observation{}, err
		}
		observation.Private = private
		observation.Actions, err = s.options(seat)
		if err != nil {
			return api.Observation{}, err
		}
	}
	return observation, nil
}

type privateView struct {
	DiscardWaits map[TileID][]TileType `json:"discard_waits"`
	Hand         []TileID              `json:"hand"`
	Drawn        int                   `json:"drawn"`
	Tenpai       bool                  `json:"tenpai"`
	Waits        []TileType            `json:"waits"`
	Furiten      furitenView           `json:"furiten"`
}
type furitenView struct {
	Discard   bool       `json:"discard"`
	Temporary bool       `json:"temporary"`
	Riichi    bool       `json:"riichi"`
	Tiles     []TileType `json:"tiles"`
}

func (s *tableState) privateView(seat int) (privateView, error) {
	p := s.Players[seat]
	out := privateView{Hand: p.Hand, Drawn: p.Drawn, Furiten: furitenView{Temporary: p.Temporary, Riichi: p.Permanent}}
	if s.Phase == "turn" && s.Turn == seat && len(p.Hand)+3*len(p.Melds) == 14 {
		out.DiscardWaits = make(map[TileID][]TileType)
		byType := make(map[TileType][]TileType)
		for _, tile := range p.Hand {
			waits, exists := byType[tile.Type()]
			if !exists {
				hand, _ := without(p.Hand, tile)
				var err error
				waits, err = Waits(hand, s.melds(seat))
				if err != nil {
					return out, err
				}
				byType[tile.Type()] = waits
			}
			if len(waits) > 0 {
				out.DiscardWaits[tile] = waits
			}
		}
	}
	hand := p.Hand
	// On a draw, describe the standing hand so tenpai remains stable until discard.
	if len(hand)+3*len(p.Melds) == 14 && p.Drawn >= 0 {
		var ok bool
		hand, ok = without(hand, TileID(p.Drawn))
		if !ok {
			return out, engineError("CORRUPT_STATE")
		}
	}
	if len(hand)+3*len(p.Melds) != 13 {
		return out, nil
	}
	waits, err := Waits(hand, s.melds(seat))
	if err != nil {
		return out, err
	}
	out.Waits = waits
	out.Tenpai = len(waits) > 0
	for _, wait := range waits {
		for _, discard := range p.Discards {
			if discard.Tile.Type() == wait {
				out.Furiten.Tiles = append(out.Furiten.Tiles, wait)
				break
			}
		}
	}
	out.Furiten.Discard = len(out.Furiten.Tiles) > 0
	return out, nil
}
