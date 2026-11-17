package riichi

import "fmt"

type FuItem struct {
	Kind  string    `json:"kind"`
	Fu    int       `json:"fu"`
	Tile  *TileType `json:"tile,omitempty"`
	Group *int      `json:"group,omitempty"`
	Open  bool      `json:"open"`
}
type FuBreakdown struct {
	Rule     string   `json:"rule"`
	Items    []FuItem `json:"items"`
	Raw      int      `json:"raw"`
	Rounding int      `json:"rounding"`
	Total    int      `json:"total"`
}
type BonusItem struct {
	Kind      string    `json:"kind"`
	Indicator *TileType `json:"indicator,omitempty"`
	Dora      *TileType `json:"dora,omitempty"`
	Tiles     []TileID  `json:"tiles"`
	Count     int       `json:"count"`
}
type BonusBreakdown struct {
	Items   []BonusItem `json:"items"`
	Dora    int         `json:"dora"`
	KanDora int         `json:"kan_dora"`
	Ura     int         `json:"ura"`
	KanUra  int         `json:"kan_ura"`
	Aka     int         `json:"aka"`
	Counted bool        `json:"counted"`
	Total   int         `json:"total"`
}
type PointTerm struct {
	Kind           string `json:"kind"`
	Payer          string `json:"payer"`
	Multiplier     int    `json:"multiplier"`
	BeforeRounding int    `json:"before_rounding"`
	Rounding       int    `json:"rounding"`
	Amount         int    `json:"amount"`
}
type PointBreakdown struct {
	Formula string      `json:"formula,omitempty"`
	RawBase *int        `json:"raw_base,omitempty"`
	Base    int         `json:"base"`
	Limit   string      `json:"limit"`
	Terms   []PointTerm `json:"terms"`
}
type GroupExplanation struct {
	Kind string   `json:"kind"`
	Tile TileType `json:"tile"`
	Open bool     `json:"open"`
}
type ShapeExplanation struct {
	Special string             `json:"special,omitempty"`
	Pair    *TileType          `json:"pair,omitempty"`
	Groups  []GroupExplanation `json:"groups"`
	// -1 identifies the pair and -2 a special hand.
	WinningGroup int `json:"winning_group"`
}
type ScoreBreakdown struct {
	Version string           `json:"version"`
	YakuHan int              `json:"yaku_han"`
	Han     int              `json:"han"`
	Yakuman int              `json:"yakuman"`
	Shape   ShapeExplanation `json:"shape"`
	Fu      FuBreakdown      `json:"fu"`
	Bonus   BonusBreakdown   `json:"bonus"`
	Points  PointBreakdown   `json:"points"`
}

func newBreakdown(s shape, assignment int, tsumo bool) *ScoreBreakdown {
	d := &ScoreBreakdown{Version: "riichi/score-breakdown/v1.0.0", Shape: ShapeExplanation{Special: s.special, WinningGroup: assignment}}
	if s.special == "" {
		pair := s.pair
		d.Shape.Pair = &pair
	}
	for i, g := range s.groups {
		kind := "triplet"
		if g.sequence {
			kind = "sequence"
		}
		if g.kan {
			kind = "kan"
		}
		open := g.open || !g.sequence && !g.kan && !tsumo && i == assignment
		d.Shape.Groups = append(d.Shape.Groups, GroupExplanation{Kind: kind, Tile: g.tile, Open: open})
	}
	return d
}
func (f *FuBreakdown) add(kind string, value int, tile *TileType, group *int, open bool) {
	if value == 0 {
		return
	}
	f.Items = append(f.Items, FuItem{Kind: kind, Fu: value, Tile: tile, Group: group, Open: open})
	f.Raw += value
}
func (f *FuBreakdown) fixed(rule string, value int) {
	*f = FuBreakdown{Rule: rule}
	f.add(rule, value, nil, nil, false)
	f.Total = value
}
func bonusBreakdown(h Hand, counted bool) BonusBreakdown {
	d := BonusBreakdown{Counted: counted}
	tiles := append([]TileID(nil), h.Tiles...)
	for _, m := range h.Melds {
		tiles = append(tiles, m.Tiles...)
	}
	add := func(kind string, indicator *TileType, red bool) int {
		row := BonusItem{Kind: kind, Indicator: indicator, Tiles: []TileID{}}
		var target TileType
		if indicator != nil {
			target = nextDora(*indicator)
			row.Dora = &target
		}
		for _, tile := range tiles {
			if red && tile.Red() || !red && tile.Type() == target {
				row.Tiles = append(row.Tiles, tile)
			}
		}
		row.Count = len(row.Tiles)
		d.Items = append(d.Items, row)
		return row.Count
	}
	for i, indicator := range h.Context.Indicators {
		kind := "dora"
		if i > 0 {
			kind = "kan_dora"
		}
		n := add(kind, &indicator, false)
		if i == 0 {
			d.Dora += n
		} else {
			d.KanDora += n
		}
	}
	for i, indicator := range h.Context.UraIndicators {
		kind := "ura"
		if i > 0 {
			kind = "kan_ura"
		}
		n := add(kind, &indicator, false)
		if i == 0 {
			d.Ura += n
		} else {
			d.KanUra += n
		}
	}
	d.Aka = add("aka", nil, true)
	if counted {
		d.Total = d.Dora + d.KanDora + d.Ura + d.KanUra + d.Aka
	}
	return d
}
func basicPoints(han, fu, yakuman int) (base int, limit string) {
	switch {
	case yakuman > 0:
		return 8000 * yakuman, "yakuman"
	case han >= 13:
		return 8000, "kazoe_yakuman"
	case han >= 11:
		return 6000, "sanbaiman"
	case han >= 8:
		return 4000, "baiman"
	case han >= 6:
		return 3000, "haneman"
	case han >= 5:
		return 2000, "mangan"
	default:
		base = fu * (1 << (han + 2))
		if base >= 2000 {
			return 2000, "mangan"
		}
		return base, "none"
	}
}
func pointBreakdown(e Evaluation, ctx Context) PointBreakdown {
	base, limit := basicPoints(e.Han, e.Fu, e.Yakuman)
	p := PointBreakdown{Base: base, Limit: limit}
	if e.Yakuman == 0 {
		p.Formula = fmt.Sprintf("%d * 2^(%d+2)", e.Fu, e.Han)
		if e.Han < 13 {
			raw := e.Fu * (1 << (e.Han + 2))
			p.RawBase = &raw
		}
	} else {
		p.Formula = fmt.Sprintf("8000 * %d", e.Yakuman)
	}
	add := func(kind, payer string, multiplier int) {
		raw := base * multiplier
		amount := ceil100(raw)
		p.Terms = append(p.Terms, PointTerm{Kind: kind, Payer: payer, Multiplier: multiplier, BeforeRounding: raw, Rounding: amount - raw, Amount: amount})
	}
	dealer := ctx.SeatWind == 27
	if !ctx.Tsumo {
		multiplier := 4
		if dealer {
			multiplier = 6
		}
		add("ron", "discarder", multiplier)
	} else if dealer {
		add("tsumo", "each_child", 2)
	} else {
		add("tsumo", "dealer", 2)
		add("tsumo", "each_other_child", 1)
	}
	return p
}
