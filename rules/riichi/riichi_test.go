package riichi

import (
	"reflect"
	"testing"
)

func tiles(t *testing.T, s string) []TileID {
	t.Helper()
	v, e := ParseTiles(s)
	if e != nil {
		t.Fatal(s, e)
	}
	return v
}
func hand(t *testing.T, s string, ctx Context) Hand {
	v := tiles(t, s)
	return Hand{Tiles: v, WinningTile: v[len(v)-1], Context: ctx}
}
func context() Context { return Context{SeatWind: 28, RoundWind: 27} }
func has(e Evaluation, name string) bool {
	for _, y := range e.Yaku {
		if y.Name == name {
			return true
		}
	}
	return false
}
func TestScoreGoldens(t *testing.T) {
	cases := []struct {
		id           string
		han, fu, yak int
		dealer       bool
		want         Payment
	}{
		{"S01", 1, 30, 0, false, Payment{1000, 500, 300}}, {"S02", 1, 30, 0, true, Payment{1500, 0, 500}},
		{"S03", 1, 30, 0, false, Payment{1000, 500, 300}}, {"S04", 2, 25, 0, false, Payment{1600, 800, 400}},
		{"S05", 3, 60, 0, false, Payment{7700, 3900, 2000}}, {"S06", 4, 30, 0, false, Payment{7700, 3900, 2000}},
		{"S07", 5, 30, 0, false, Payment{8000, 4000, 2000}}, {"S08", 6, 30, 0, true, Payment{18000, 0, 6000}},
		{"S09", 13, 30, 0, false, Payment{32000, 16000, 8000}}, {"S10", 0, 0, 2, true, Payment{96000, 0, 32000}},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			got, err := Points(tc.han, tc.fu, tc.yak, tc.dealer)
			if err != nil || got != tc.want {
				t.Fatalf("%+v %v; want %+v", got, err, tc.want)
			}
		})
	}
	for _, v := range [][3]int{{0, 30, 0}, {-1, 30, 0}, {1, 21, 0}, {1, 120, 0}, {1, 30, -1}} {
		if _, err := Points(v[0], v[1], v[2], false); err == nil {
			t.Fatal("invalid score accepted", v)
		}
	}
}
func TestTilesAndWall(t *testing.T) {
	w, err := NewWall(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	copyWall, err := NewWall(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if w != copyWall {
		t.Fatal("nondeterministic")
	}
	seen := [136]bool{}
	counts := [34]int{}
	reds := 0
	for _, id := range w.Tiles {
		if seen[id] {
			t.Fatal("duplicate")
		}
		seen[id] = true
		counts[id.Type()]++
		if id.Red() {
			reds++
		}
	}
	if reds != 3 {
		t.Fatal(reds)
	}
	for _, n := range counts {
		if n != 4 {
			t.Fatal(counts)
		}
	}
	original := w
	for range 52 {
		var tile TileID
		w, tile, err = w.Draw()
		if err != nil || !tile.Valid() {
			t.Fatal(err)
		}
	}
	if original.Front != 0 || w.Remaining() != 70 {
		t.Fatal("mutated input or bad deal")
	}
	for i := 1; i <= 4; i++ {
		w, _, err = w.Rinshan()
		if err != nil || w.Remaining() != 70-i {
			t.Fatal(i, err)
		}
		d, u, e := w.Indicators(1 + i)
		if e != nil || len(d) != 1+i || len(u) != 1+i {
			t.Fatal(e)
		}
	}
	if _, _, err = w.Rinshan(); err == nil {
		t.Fatal("fifth kan")
	}
	for w.Remaining() > 0 {
		w, _, err = w.Draw()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err = w.Draw(); err == nil {
		t.Fatal("exhausted draw")
	}
	for _, s := range []string{"5555m", "000m", "8z", "0z", "123", "1x", "11111p"} {
		if _, e := ParseTiles(s); e == nil {
			t.Fatal("invalid notation", s)
		}
	}
	if len(tiles(t, "0555m")) != 4 {
		t.Fatal("fives")
	}
	for _, p := range [][2]TileType{{8, 0}, {30, 27}, {33, 31}} {
		d, e := p[0].Dora()
		if e != nil || d != p[1] {
			t.Fatal(p, d, e)
		}
	}
}
func TestWaitsAndFuriten(t *testing.T) {
	v := tiles(t, "123m456m789p123s5p")
	w, e := Waits(v, nil)
	if e != nil || !reflect.DeepEqual(w, []TileType{13}) {
		t.Fatal(w, e)
	}
	yes, e := DiscardFuriten(v, nil, []TileType{13})
	if !yes || e != nil {
		t.Fatal(yes, e)
	}
	for _, s := range []string{"1122m3344p5566s7z", "19m19p19s1234567z"} {
		w, e = Waits(tiles(t, s), nil)
		if e != nil || len(w) == 0 {
			t.Fatal(s, w, e)
		}
	}
	w, e = Waits(tiles(t, "1111m222p333s444z"), nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range w {
		if v == 0 {
			t.Fatal("fifth tile wait")
		}
	}
	m := Meld{Kind: Chi, Tiles: tiles(t, "123m")}
	forbidden, e := Kuikae(m, 0)
	if e != nil || !reflect.DeepEqual(forbidden, []TileType{0, 3}) {
		t.Fatal(forbidden, e)
	}
	m.Tiles = tiles(t, "789m")
	forbidden, e = Kuikae(m, 8)
	if e != nil || !reflect.DeepEqual(forbidden, []TileType{5, 8}) {
		t.Fatal(forbidden, e)
	}
}
func TestYaku(t *testing.T) {
	cases := []struct{ name, s string }{
		{"pinfu", "123m456m789p55s231s"},
		{"iipeikou", "123123m456p77z789s"},
		{"ryanpeikou", "123123m456456p77z"},
		{"tanyao", "234m456p678s22p345s"},
		{"chiitoitsu", "1122m3344p5566s77z"},
		{"sanshoku_doujun", "123m123p123s77z456m"},
		{"ittsu", "123456789m77z456p"},
		{"chanta", "123m789p111s77z999p"},
		{"junchan", "123m789p111s99m999p"},
		{"honitsu", "123456m111m77z999m"},
		{"chinitsu", "123456m111m66m999m"},
		{"toitoi", "222m444p666s77z888p"},
		{"sanankou", "222m444p666s77z888p"},
		{"sanshoku_doukou", "222m222p222s77z888p"},
		{"honroutou", "111m999p111s77z999s"},
		{"shousangen", "555666z77z123m999s"},
		{"yakuhai_dragon", "555z123m456p99s789s"},
		{"yakuhai_seat", "222z123m456p99s789s"},
		{"yakuhai_round", "111z123m456p99s789s"},
		{"kokushi", "19m19p19s1234567z1m"},
		{"suuankou", "111m222p333s444z55z"},
		{"daisangen", "555666777z11m123s"},
		{"shousuushii", "111222333z44z123s"},
		{"daisuushii", "111222333444z55z"},
		{"tsuuiisou", "111222333444z55z"},
		{"ryuuiisou", "222333444666s66z"},
		{"chinroutou", "111999m111999p11s"},
		{"chuuren", "1112345678999m5m"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := hand(t, tc.s, context())
			got, err := Evaluate(h)
			if err != nil || !has(got, tc.name) {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}
func TestSituationalYakuAndFu(t *testing.T) {
	base := context()
	for _, name := range []string{"riichi", "double_riichi", "ippatsu", "menzen_tsumo", "chankan", "haitei", "houtei", "tenhou", "chiihou"} {
		t.Run(name, func(t *testing.T) {
			c := base
			switch name {
			case "riichi":
				c.Riichi = true
			case "double_riichi":
				c.DoubleRiichi = true
			case "ippatsu":
				c.Riichi = true
				c.Ippatsu = true
			case "menzen_tsumo":
				c.Tsumo = true
			case "chankan":
				c.Chankan = true
			case "haitei":
				c.Tsumo = true
				c.Haitei = true
			case "houtei":
				c.Houtei = true
			case "tenhou":
				c.Tsumo = true
				c.SeatWind = 27
				c.Tenhou = true
			case "chiihou":
				c.Tsumo = true
				c.Chiihou = true
			}
			e, err := Evaluate(hand(t, "123m456m789p55s231s", c))
			if err != nil || !has(e, name) {
				t.Fatal(e, err)
			}
		})
	}
	c := base
	c.Tsumo = true
	e, err := Evaluate(hand(t, "123m456m789p55s231s", c))
	if err != nil || e.Fu != 20 {
		t.Fatal(e, err)
	}
	e, err = Evaluate(hand(t, "1122m3344p5566s77z", base))
	if err != nil || e.Fu != 25 {
		t.Fatal(e, err)
	}
	c = base
	c.Riichi = true
	h := hand(t, "123m456m789p11z123s", c)
	e, err = Evaluate(h)
	if err != nil || e.Fu != 40 {
		t.Fatal("value pair", e, err)
	}
	c.SeatWind = 27
	e, err = Evaluate(hand(t, "123m456m789p11z123s", c))
	if err != nil || e.Fu != 40 {
		t.Fatal("double wind pair", e, err)
	}
	// R07 uses the closed wait on 5m; 6m would provide pinfu.
	h = hand(t, "123m456m789p123s55p", base)
	h.WinningTile = h.Tiles[4]
	h.Context.Indicators = []TileType{12}
	if _, err = Evaluate(h); err == nil {
		t.Fatal("dora supplied a yaku")
	}
	c = base
	c.Riichi = true
	c.DiscardFuriten = true
	if _, err = Evaluate(hand(t, "123m456m789p55s231s", c)); err == nil {
		t.Fatal("furiten ron")
	}
	c.Tsumo = true
	if _, err = Evaluate(hand(t, "123m456m789p55s231s", c)); err != nil {
		t.Fatal("furiten tsumo", err)
	}
}
func TestKanYaku(t *testing.T) {
	melds := []Meld{{ClosedKan, tiles(t, "1111m")}, {ClosedKan, tiles(t, "2222p")}, {ClosedKan, tiles(t, "3333s")}}
	c := context()
	c.Tsumo = true
	c.Rinshan = true
	h := hand(t, "77z456m", c)
	h.Melds = melds
	e, err := Evaluate(h)
	if err != nil || !has(e, "sankantsu") || !has(e, "rinshan") {
		t.Fatal(e, err)
	}
	h = hand(t, "77z", c)
	h.Melds = append(melds, Meld{OpenKan, tiles(t, "4444z")})
	e, err = Evaluate(h)
	if err != nil || !has(e, "suukantsu") {
		t.Fatal(e, err)
	}
}
func TestSettlement(t *testing.T) {
	score := Evaluation{Han: 1, Fu: 30}
	ts, e := SettleWins([]Win{{Seat: 2, Score: score}, {Seat: 1, Score: score}}, 0, 3, 2, 3)
	if e != nil {
		t.Fatal(e)
	}
	want := []Transfer{{3, 2, 1600}, {3, 1, 1600}, {4, 1, 3000}}
	if !reflect.DeepEqual(ts, want) {
		t.Fatal(ts, want)
	}
	score = Evaluation{Yakuman: 2, Yaku: []Yaku{{Name: "daisangen", Yakuman: 1}, {Name: "tsuuiisou", Yakuman: 1}}}
	ts, e = SettleWins([]Win{{Seat: 1, Score: score, Responsibility: map[string]int{"daisangen": 2}}}, 0, 3, 1, 0)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(ts, []Transfer{{2, 1, 16000}, {3, 1, 16000}, {3, 1, 32300}}) {
		t.Fatal(ts)
	}
	for mask := 0; mask < 16; mask++ {
		tp := [4]bool{}
		for i := range tp {
			tp[i] = mask&(1<<i) != 0
		}
		balance := [4]int{}
		for _, tr := range ExhaustiveDraw(tp) {
			balance[tr.From] -= tr.Amount
			balance[tr.To] += tr.Amount
		}
		n := 0
		for _, v := range tp {
			if v {
				n++
			}
		}
		for i, v := range tp {
			expected := 0
			if n > 0 && n < 4 {
				if v {
					expected = 3000 / n
				} else {
					expected = -3000 / (4 - n)
				}
			}
			if balance[i] != expected {
				t.Fatal(mask, balance)
			}
		}
	}
	result, e := FinalStandings([4]int{25000, 24000, 25000, 25000}, 1, [4]int{2, 3, 0, 1})
	if e != nil || result[0].Seat != 2 || result[0].Points != 26000 {
		t.Fatal(result, e)
	}
	sum := 0
	for _, r := range result {
		sum += r.ResultHundredths
	}
	if sum != 0 {
		t.Fatal("nonzero final sum", sum)
	}
}
func FuzzWaits(f *testing.F) {
	f.Add("123m456m789p123s5p")
	f.Add("19m19p19s1234567z")
	f.Fuzz(func(t *testing.T, s string) {
		ts, e := ParseTiles(s)
		if e != nil {
			return
		}
		waits, e := Waits(ts, nil)
		if e != nil {
			return
		}
		for _, w := range waits {
			var id TileID
			found := false
			for k := 0; k < 4; k++ {
				id = TileID(w*4 + TileType(k))
				exists := false
				for _, v := range ts {
					exists = exists || v == id
				}
				if !exists {
					found = true
					break
				}
			}
			if !found {
				t.Fatal("fifth copy")
			}
			c, e := validateHand(append(append([]TileID(nil), ts...), id), nil, 14)
			if e != nil || len(decompositions(c, nil)) == 0 {
				t.Fatal(w, e)
			}
		}
	})
}

func TestInterpretationAndOpenVariants(t *testing.T) {
	c := context()
	c.Riichi = true
	e, err := Evaluate(hand(t, "11223344556677m", c))
	if err != nil || !has(e, "ryanpeikou") || has(e, "chiitoitsu") || has(e, "iipeikou") {
		t.Fatal("best interpretation", e, err)
	}
	cases := []struct {
		name, concealed, meld string
		han                   int
	}{
		{"sanshoku_doujun", "123p123s77z456m", "123m", 1},
		{"ittsu", "456789m77z456p", "123m", 1},
		{"chanta", "789p111s77z999p", "123m", 1},
		{"junchan", "789p111s99m999p", "123m", 2},
		{"honitsu", "456m111m77z999m", "123m", 2},
		{"chinitsu", "456m111m66m999m", "123m", 5},
	}
	for _, tc := range cases {
		t.Run(tc.name+"_open", func(t *testing.T) {
			h := hand(t, tc.concealed, context())
			h.Melds = []Meld{{Chi, tiles(t, tc.meld)}}
			// Separate notation strings allocate IDs independently; remap the meld to
			// unused physical copies without changing its tile faces.
			used := [136]bool{}
			for _, id := range h.Tiles {
				used[id] = true
			}
			for i, id := range h.Melds[0].Tiles {
				for k := 0; k < 4; k++ {
					candidate := TileID(int(id.Type())*4 + k)
					if !used[candidate] {
						h.Melds[0].Tiles[i] = candidate
						used[candidate] = true
						break
					}
				}
			}
			e, err := Evaluate(h)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, y := range e.Yaku {
				if y.Name == tc.name {
					found = y.Han == tc.han
				}
			}
			if !found || has(e, "pinfu") || has(e, "menzen_tsumo") {
				t.Fatal(e)
			}
		})
	}
	// The ron-completed triplet is open for fu and concealed-triplet yaku.
	h := hand(t, "222m444p666s77z888p", context())
	e, err = Evaluate(h)
	if err != nil || has(e, "suuankou") || !has(e, "sanankou") || e.Fu != 50 {
		t.Fatal(e, err)
	}
	h.Context.Tsumo = true
	e, err = Evaluate(h)
	if err != nil || !has(e, "suuankou") || e.Han != 0 || e.Dora != 0 {
		t.Fatal(e, err)
	}
}
func TestDoraAndRejections(t *testing.T) {
	c := context()
	c.Riichi = true
	c.Indicators = []TileType{3}
	c.UraIndicators = []TileType{12}
	h := hand(t, "123m406m789p123s55p", c)
	h.WinningTile = h.Tiles[4]
	original := append([]TileID(nil), h.Tiles...)
	e, err := Evaluate(h)
	if err != nil || e.Dora != 4 || e.Han != 5 {
		t.Fatal(e, err)
	}
	if !reflect.DeepEqual(original, h.Tiles) {
		t.Fatal("mutated input")
	}
	for range 10 {
		again, err := Evaluate(h)
		if err != nil || !reflect.DeepEqual(e, again) {
			t.Fatal("nondeterministic evaluation")
		}
	}
	h.Context.Riichi = false
	if _, err = Evaluate(h); err == nil {
		t.Fatal("ura without riichi")
	}
	invalid := []Context{context(), context(), context(), context(), context()}
	invalid[0].Rinshan = true
	invalid[1].Chankan = true
	invalid[1].Tsumo = true
	invalid[2].Ippatsu = true
	invalid[3].Haitei = true
	invalid[4].Tsumo = true
	invalid[4].Houtei = true
	for _, c := range invalid {
		if _, err = Evaluate(hand(t, "123m456m789p55s231s", c)); err == nil {
			t.Fatal("invalid context", c)
		}
	}
	h = hand(t, "123m456m789p55s231s", context())
	h.Tiles[1] = h.Tiles[0]
	if _, err = Evaluate(h); err == nil {
		t.Fatal("duplicate tile")
	}
	h = hand(t, "123m456m789p123s55p", context())
	h.WinningTile = h.Tiles[5]
	e, err = Evaluate(h)
	if err != nil || !has(e, "pinfu") {
		t.Fatal("R07 corrected positive control", e, err)
	}
}

func TestDoubleWindPairFu(t *testing.T) {
	c := context()
	c.Houtei = true
	h := hand(t, "444p678s11z123p", c)
	h.Melds = []Meld{{Pon, tiles(t, "222m")}}
	e, err := Evaluate(h)
	if err != nil || e.Fu != 30 {
		t.Fatal("single wind pair", e, err)
	}
	h.Context.SeatWind = 27
	e, err = Evaluate(h)
	if err != nil || e.Fu != 40 {
		t.Fatal("double wind pair", e, err)
	}
}
func TestYakuNegativeConditions(t *testing.T) {
	cases := []struct {
		s      string
		absent []string
	}{
		{"123m456m789p55s231s", []string{"iipeikou", "ryanpeikou", "sanshoku_doujun", "ittsu", "honitsu", "chinitsu", "tanyao", "chanta", "junchan"}},
		{"222m444p678s77z888p", []string{"toitoi", "sanankou", "suuankou", "sanshoku_doukou", "honroutou"}},
		{"555666z11p123m789s", []string{"shousangen", "daisangen", "tsuuiisou"}},
		{"111222333z55p123s", []string{"shousuushii", "daisuushii"}},
		{"222333444666s77z", []string{"ryuuiisou", "chinroutou"}},
		{"11123456788899m", []string{"chuuren", "kokushi"}},
	}
	for _, tc := range cases {
		h := hand(t, tc.s, context())
		h.Context.Riichi = true
		e, err := Evaluate(h)
		if err != nil {
			t.Fatal(tc.s, err)
		}
		for _, name := range tc.absent {
			if has(e, name) {
				t.Fatal(tc.s, name, e)
			}
		}
	}
}
func FuzzEvaluate(f *testing.F) {
	f.Add("123m456m789p55s231s", uint8(0))
	f.Add("11223344556677m", uint8(13))
	f.Fuzz(func(t *testing.T, s string, flags uint8) {
		ts, e := ParseTiles(s)
		if e != nil || len(ts) == 0 {
			return
		}
		c := context()
		c.Riichi = flags&1 != 0
		c.Tsumo = flags&2 != 0
		c.Indicators = []TileType{TileType(flags % 34)}
		h := Hand{Tiles: ts, WinningTile: ts[len(ts)-1], Context: c}
		result, err := Evaluate(h)
		if err != nil {
			return
		}
		if result.Han == 0 && result.Yakuman == 0 || result.Payment.Ron <= 0 {
			t.Fatal("invalid winning result", result)
		}
		again, err := Evaluate(h)
		if err != nil || !reflect.DeepEqual(result, again) {
			t.Fatal("nondeterministic result")
		}
	})
}

func TestSharedNotationPreservesRiichiIDs(t *testing.T) {
	got, err := ParseTiles("0555m0555p0555s")
	want := []TileID{16, 17, 18, 19, 52, 53, 54, 55, 88, 89, 90, 91}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("riichi tile allocation changed", got, err)
	}
	spaced, err := ParseTiles("123m 456p\n789s")
	compact, compactErr := ParseTiles("123m456p789s")
	if err != nil || compactErr != nil || !reflect.DeepEqual(spaced, compact) {
		t.Fatal(spaced, err, compactErr)
	}
}
