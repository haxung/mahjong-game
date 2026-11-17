package riichi

import "errors"

// Payment excludes honba and riichi deposits. Ron is the single discarder
// payment; Dealer and Child are each payer's tsumo payment (zero for the winner).
type Payment struct{ Ron, Dealer, Child int }

func ceil100(n int) int { return (n + 99) / 100 * 100 }

// Points accepts already evaluated han/fu, or an explicit yakuman multiplier.
func Points(han, fu, yakuman int, dealer bool) (Payment, error) {
	if han < 0 || han > 1000 || yakuman < 0 || yakuman > 13 || (yakuman == 0 && (han == 0 || fu < 20 || fu > 110 || (fu != 25 && fu%10 != 0))) {
		return Payment{}, errors.New("invalid scoring input")
	}
	base, _ := basicPoints(han, fu, yakuman)
	if dealer {
		return Payment{Ron: ceil100(base * 6), Child: ceil100(base * 2)}, nil
	}
	return Payment{Ron: ceil100(base * 4), Dealer: ceil100(base * 2), Child: ceil100(base)}, nil
}

type Yaku struct {
	Name         string
	Han, Yakuman int
}

// Context contains situational facts derived by the session engine from history.
type Context struct {
	SeatWind, RoundWind                             TileType
	Tsumo, Riichi, DoubleRiichi, Ippatsu            bool
	Rinshan, Chankan, Haitei, Houtei                bool
	Tenhou, Chiihou                                 bool
	TemporaryFuriten, RiichiFuriten, DiscardFuriten bool
	Indicators, UraIndicators                       []TileType
}
type Hand struct {
	Tiles       []TileID
	Melds       []Meld
	WinningTile TileID
	Context     Context
}
type Evaluation struct {
	Breakdown              *ScoreBreakdown `json:"breakdown,omitempty"`
	Yaku                   []Yaku
	Han, Fu, Yakuman, Dora int
	Payment                Payment
}

func (e Evaluation) income(tsumo, dealer bool) int {
	if !tsumo {
		return e.Payment.Ron
	}
	if dealer {
		return 3 * e.Payment.Child
	}
	return e.Payment.Dealer + 2*e.Payment.Child
}
func closed(melds []Meld) bool {
	for _, m := range melds {
		if m.Kind != ClosedKan {
			return false
		}
	}
	return true
}
func validateContext(h Hand) error {
	c := h.Context
	menzen := closed(h.Melds)
	declaredRiichi := c.Riichi || c.DoubleRiichi
	if c.SeatWind < 27 || c.SeatWind > 30 || c.RoundWind < 27 || c.RoundWind > 30 {
		return errors.New("invalid winds")
	}
	if declaredRiichi && !menzen || c.Ippatsu && !declaredRiichi {
		return errors.New("invalid riichi context")
	}
	if c.Rinshan && (!c.Tsumo || c.Haitei) || c.Chankan && (c.Tsumo || c.Houtei) || c.Haitei && !c.Tsumo || c.Houtei && c.Tsumo {
		return errors.New("incompatible winning contexts")
	}
	if c.Rinshan {
		kan := false
		for _, m := range h.Melds {
			kan = kan || len(m.Tiles) == 4
		}
		if !kan {
			return errors.New("rinshan without kan")
		}
	}
	if c.Tenhou || c.Chiihou {
		if c.Tenhou && c.Chiihou || !c.Tsumo || len(h.Melds) > 0 || declaredRiichi || c.Rinshan || c.Haitei || (c.Tenhou != (c.SeatWind == 27)) {
			return errors.New("invalid first-turn context")
		}
	}
	if len(c.Indicators) > 5 || len(c.UraIndicators) > 5 || (len(c.UraIndicators) > 0 && (!declaredRiichi || len(c.UraIndicators) != len(c.Indicators))) {
		return errors.New("invalid dora context")
	}
	for _, t := range append(append([]TileType(nil), c.Indicators...), c.UraIndicators...) {
		if t >= 34 {
			return errors.New("invalid indicator")
		}
	}
	return nil
}

// Evaluate enumerates every decomposition and winning-tile assignment and
// selects the interpretation with greatest total income. Tiles includes the win.
// No-yaku hands and furiten ron return an error, even when they contain dora.
func Evaluate(h Hand) (Evaluation, error) {
	c, err := validateHand(h.Tiles, h.Melds, 14)
	if err != nil {
		return Evaluation{}, err
	}
	if err = validateContext(h); err != nil {
		return Evaluation{}, err
	}
	present := false
	for _, t := range h.Tiles {
		present = present || t == h.WinningTile
	}
	if !present {
		return Evaluation{}, errors.New("winning tile absent")
	}
	ctx := h.Context
	if !ctx.Tsumo && (ctx.TemporaryFuriten || ctx.RiichiFuriten || ctx.DiscardFuriten) {
		return Evaluation{}, errors.New("furiten")
	}
	best := Evaluation{}
	found := false
	for _, s := range decompositions(c, h.Melds) {
		assignments := []int{}
		if s.special != "" {
			assignments = append(assignments, -2)
		} else {
			if s.pair == h.WinningTile.Type() {
				assignments = append(assignments, -1)
			}
			for i, g := range s.groups {
				if g.open || g.kan {
					continue
				}
				t := h.WinningTile.Type()
				if g.tile == t || g.sequence && t >= g.tile && t <= g.tile+2 {
					assignments = append(assignments, i)
				}
			}
		}
		for _, a := range assignments {
			e := evaluateShape(h, c, s, a)
			if e.Yakuman == 0 && e.Han == 0 {
				continue
			}
			e.Payment, err = Points(e.Han, e.Fu, e.Yakuman, ctx.SeatWind == 27)
			if err != nil {
				return Evaluation{}, err
			}
			e.Breakdown.Han = e.Han
			e.Breakdown.Yakuman = e.Yakuman
			for _, y := range e.Yaku {
				e.Breakdown.YakuHan += y.Han
			}
			e.Breakdown.Points = pointBreakdown(e, ctx)
			if !found || e.income(ctx.Tsumo, ctx.SeatWind == 27) > best.income(ctx.Tsumo, ctx.SeatWind == 27) {
				best = e
				found = true
			}
		}
	}
	if !found {
		return Evaluation{}, errors.New("hand is incomplete or has no yaku")
	}
	return best, nil
}
func evaluateShape(h Hand, concealed [34]int, s shape, assignment int) Evaluation {
	e := Evaluation{Breakdown: newBreakdown(s, assignment, h.Context.Tsumo)}
	ctx := h.Context
	menzen := closed(h.Melds)
	win := h.WinningTile.Type()
	add := func(name string, han int) { e.Yaku = append(e.Yaku, Yaku{Name: name, Han: han}); e.Han += han }
	yak := func(name string) { e.Yaku = append(e.Yaku, Yaku{Name: name, Yakuman: 1}); e.Yakuman++ }
	all := concealed
	for _, m := range h.Melds {
		for _, t := range m.Tiles {
			all[t.Type()]++
		}
	}
	allOutside, allHonor, allTerminal, allGreen, allSimple := true, true, true, true, true
	suits := [3]bool{}
	honors := false
	for t, n := range all {
		if n == 0 {
			continue
		}
		tt := TileType(t)
		allOutside = allOutside && tt.Outside()
		allHonor = allHonor && tt.Honor()
		allTerminal = allTerminal && tt.Terminal()
		allSimple = allSimple && !tt.Outside()
		allGreen = allGreen && (t == 19 || t == 20 || t == 21 || t == 23 || t == 25 || t == 32)
		if t < 27 {
			suits[t/9] = true
		} else {
			honors = true
		}
	}
	if ctx.Tenhou {
		yak("tenhou")
	}
	if ctx.Chiihou {
		yak("chiihou")
	}
	if allHonor {
		yak("tsuuiisou")
	}
	if allTerminal {
		yak("chinroutou")
	}
	if allGreen {
		yak("ryuuiisou")
	}
	if s.special == "kokushi" {
		yak("kokushi")
	}
	triplets, concealedTrips, kans, dragons, winds, sequences := 0, 0, 0, 0, 0, 0
	sequenceCounts := [27]int{}
	tripletTypes := [34]bool{}
	for i, g := range s.groups {
		if g.sequence {
			sequences++
			sequenceCounts[g.tile]++
			continue
		}
		triplets++
		tripletTypes[g.tile] = true
		if !g.open && (ctx.Tsumo || i != assignment || g.kan) {
			concealedTrips++
		}
		if g.kan {
			kans++
		}
		if g.tile >= 31 {
			dragons++
		} else if g.tile >= 27 {
			winds++
		}
	}
	if concealedTrips == 4 {
		yak("suuankou")
	}
	if dragons == 3 {
		yak("daisangen")
	}
	if winds == 4 {
		yak("daisuushii")
	} else if winds == 3 && s.pair >= 27 && s.pair <= 30 {
		yak("shousuushii")
	}
	if kans == 4 {
		yak("suukantsu")
	}
	if menzen && len(h.Melds) == 0 && s.special == "" {
		suit := -1
		valid := !honors
		for i, v := range suits {
			if v {
				if suit >= 0 {
					valid = false
				}
				suit = i
			}
		}
		if valid && suit >= 0 {
			base := suit * 9
			valid = concealed[base] >= 3 && concealed[base+8] >= 3
			for i := 1; i <= 7; i++ {
				valid = valid && concealed[base+i] >= 1
			}
			if valid {
				yak("chuuren")
			}
		}
	}
	if e.Yakuman > 0 {
		e.Han = 0
		e.Yaku = filterYakuman(e.Yaku)
		e.Breakdown.Fu.Rule = "yakuman_not_applicable"
		e.Breakdown.Bonus = bonusBreakdown(h, false)
		return e
	}
	if ctx.DoubleRiichi {
		add("double_riichi", 2)
	} else if ctx.Riichi {
		add("riichi", 1)
	}
	if ctx.Ippatsu {
		add("ippatsu", 1)
	}
	if menzen && ctx.Tsumo {
		add("menzen_tsumo", 1)
	}
	if ctx.Rinshan {
		add("rinshan", 1)
	}
	if ctx.Chankan {
		add("chankan", 1)
	}
	if ctx.Haitei {
		add("haitei", 1)
	}
	if ctx.Houtei {
		add("houtei", 1)
	}
	if allSimple {
		add("tanyao", 1)
	}
	suitCount := 0
	for _, v := range suits {
		if v {
			suitCount++
		}
	}
	if suitCount == 1 {
		if honors {
			if menzen {
				add("honitsu", 3)
			} else {
				add("honitsu", 2)
			}
		} else {
			if menzen {
				add("chinitsu", 6)
			} else {
				add("chinitsu", 5)
			}
		}
	}
	if allOutside {
		add("honroutou", 2)
	}
	if s.special == "chiitoitsu" {
		add("chiitoitsu", 2)
		e.Fu = 25
		e.Breakdown.Fu.fixed("chiitoitsu", 25)
	} else {
		valuePair := 0
		if s.pair >= 31 {
			valuePair += 2
		}
		if s.pair == ctx.SeatWind {
			valuePair += 2
		}
		if s.pair == ctx.RoundWind {
			valuePair += 2
		}
		waitFu := 0
		if assignment == -1 {
			waitFu = 2
		} else if assignment >= 0 {
			g := s.groups[assignment]
			if g.sequence && (win == g.tile+1 || g.tile%9 == 0 && win == g.tile+2 || g.tile%9 == 6 && win == g.tile) {
				waitFu = 2
			}
		}
		pinfu := menzen && sequences == 4 && valuePair == 0 && waitFu == 0
		if pinfu {
			add("pinfu", 1)
		}
		if menzen {
			pairs := 0
			for _, n := range sequenceCounts {
				pairs += n / 2
			}
			if pairs >= 2 {
				add("ryanpeikou", 3)
			} else if pairs == 1 {
				add("iipeikou", 1)
			}
		}
		for t, v := range tripletTypes {
			if !v {
				continue
			}
			if t >= 31 {
				add("yakuhai_dragon", 1)
			}
			if TileType(t) == ctx.SeatWind {
				add("yakuhai_seat", 1)
			}
			if TileType(t) == ctx.RoundWind {
				add("yakuhai_round", 1)
			}
		}
		if triplets == 4 {
			add("toitoi", 2)
		}
		if concealedTrips >= 3 {
			add("sanankou", 2)
		}
		if kans == 3 {
			add("sankantsu", 2)
		}
		if dragons == 2 && s.pair >= 31 {
			add("shousangen", 2)
		}
		sameSequence := false
		for r := 0; r < 7; r++ {
			sameSequence = sameSequence || sequenceCounts[r] > 0 && sequenceCounts[r+9] > 0 && sequenceCounts[r+18] > 0
		}
		if sameSequence {
			if menzen {
				add("sanshoku_doujun", 2)
			} else {
				add("sanshoku_doujun", 1)
			}
		}
		sameTriplet := false
		for r := 0; r < 9; r++ {
			sameTriplet = sameTriplet || tripletTypes[r] && tripletTypes[r+9] && tripletTypes[r+18]
		}
		if sameTriplet {
			add("sanshoku_doukou", 2)
		}
		straight := false
		for b := 0; b < 27; b += 9 {
			straight = straight || sequenceCounts[b] > 0 && sequenceCounts[b+3] > 0 && sequenceCounts[b+6] > 0
		}
		if straight {
			if menzen {
				add("ittsu", 2)
			} else {
				add("ittsu", 1)
			}
		}
		chanta := s.pair.Outside()
		for _, g := range s.groups {
			if g.sequence {
				chanta = chanta && (g.tile%9 == 0 || g.tile%9 == 6)
			} else {
				chanta = chanta && g.tile.Outside()
			}
		}
		if chanta && sequences > 0 {
			if honors {
				if menzen {
					add("chanta", 2)
				} else {
					add("chanta", 1)
				}
			} else {
				if menzen {
					add("junchan", 3)
				} else {
					add("junchan", 2)
				}
			}
		}
		detail := &e.Breakdown.Fu
		detail.Rule = "standard"
		detail.add("base", 20, nil, nil, false)
		if s.pair >= 31 {
			detail.add("dragon_pair", 2, &s.pair, nil, false)
		}
		if s.pair == ctx.SeatWind {
			detail.add("seat_wind_pair", 2, &s.pair, nil, false)
		}
		if s.pair == ctx.RoundWind {
			detail.add("round_wind_pair", 2, &s.pair, nil, false)
		}
		if waitFu > 0 {
			kind := "tanki"
			if assignment >= 0 {
				kind = "penchan"
				if win == s.groups[assignment].tile+1 {
					kind = "kanchan"
				}
			}
			detail.add(kind, waitFu, &win, nil, false)
		}
		fu := 20 + valuePair + waitFu
		if menzen && !ctx.Tsumo {
			fu += 10
			detail.add("menzen_ron", 10, nil, nil, false)
		}
		if ctx.Tsumo {
			fu += 2
			detail.add("tsumo", 2, nil, nil, false)
		}
		for i, g := range s.groups {
			if g.sequence {
				continue
			}
			f := 2
			if !g.open && (ctx.Tsumo || i != assignment || g.kan) {
				f *= 2
			}
			if g.tile.Outside() {
				f *= 2
			}
			if g.kan {
				f *= 4
			}
			fu += f
			kind := "triplet"
			if g.kan {
				kind = "kan"
			}
			open := g.open || !ctx.Tsumo && i == assignment && !g.kan
			detail.add(kind, f, &g.tile, &i, open)
		}
		if pinfu && ctx.Tsumo {
			e.Fu = 20
			detail.fixed("pinfu_tsumo", 20)
		} else {
			if fu == 20 {
				fu = 30
				detail.add("open_ron_minimum", 10, nil, nil, false)
			}
			e.Fu = (fu + 9) / 10 * 10
			detail.Total = e.Fu
			detail.Rounding = e.Fu - detail.Raw
		}
	}
	if e.Han == 0 {
		return e
	}
	e.Breakdown.Bonus = bonusBreakdown(h, true)
	e.Dora = e.Breakdown.Bonus.Total
	e.Han += e.Dora
	return e
}
func filterYakuman(ys []Yaku) []Yaku {
	out := []Yaku{}
	for _, y := range ys {
		if y.Yakuman > 0 {
			out = append(out, y)
		}
	}
	return out
}
