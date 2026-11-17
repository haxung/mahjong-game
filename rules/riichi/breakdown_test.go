package riichi

import (
	"encoding/json"
	"reflect"
	"testing"

	api "mahjong/pkg/engineapi"
)

func assertAccounting(t *testing.T, e Evaluation) {
	t.Helper()
	d := e.Breakdown
	if d == nil || d.Han != e.Han || d.Yakuman != e.Yakuman {
		t.Fatal("missing score explanation", e)
	}
	fu := 0
	for _, item := range d.Fu.Items {
		fu += item.Fu
	}
	if fu != d.Fu.Raw || d.Fu.Raw+d.Fu.Rounding != e.Fu || d.Fu.Total != e.Fu {
		t.Fatal("fu does not reconcile", d.Fu, e.Fu)
	}
	if d.Bonus.Total != e.Dora || d.YakuHan+d.Bonus.Total != e.Han {
		t.Fatal("han does not reconcile", d)
	}
	for _, term := range d.Points.Terms {
		if term.BeforeRounding+term.Rounding != term.Amount || term.BeforeRounding != d.Points.Base*term.Multiplier || term.Amount%100 != 0 {
			t.Fatal("payment does not reconcile", term)
		}
	}
}
func TestFuExplanationGoldens(t *testing.T) {
	cases := []struct {
		name, tiles            string
		ctx                    Context
		meld                   *Meld
		winIndex, raw, rounded int
	}{
		{"closed_ron", "123m456p789s111z55p", context(), nil, -1, 40, 40},
		{"double_wind_pair", "123m456p789s111s11z", Context{SeatWind: 27, RoundWind: 27, Riichi: true}, nil, -1, 44, 50},
		{"ron_completes_triplet", "123m456p789s55z111z", context(), nil, -1, 36, 40},
		{"open_minimum", "234p234s66p456s", context(), &Meld{Kind: Chi, Tiles: tiles(t, "234m")}, -1, 30, 30},
		{"terminal_closed_kan", "123m456p789s55s", context(), &Meld{Kind: ClosedKan, Tiles: tiles(t, "1111z")}, -1, 64, 70},
		{"pinfu_tsumo", "123m456m789p234s55p", Context{SeatWind: 28, RoundWind: 27, Tsumo: true}, nil, 5, 20, 20},
		{"chiitoitsu", "11m22m33p44p55s66s77z", context(), nil, -1, 25, 25},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := hand(t, tc.tiles, tc.ctx)
			if tc.meld != nil {
				h.Melds = []Meld{*tc.meld}
			}
			if tc.winIndex >= 0 {
				h.WinningTile = h.Tiles[tc.winIndex]
			}
			e, err := Evaluate(h)
			if err != nil {
				t.Fatal(err)
			}
			assertAccounting(t, e)
			if e.Breakdown.Fu.Raw != tc.raw || e.Fu != tc.rounded {
				t.Fatal(e.Breakdown.Fu)
			}
			if tc.name == "ron_completes_triplet" {
				found := false
				for _, item := range e.Breakdown.Fu.Items {
					if item.Kind == "triplet" {
						found = item.Open && item.Fu == 4
					}
				}
				if !found {
					t.Fatal("ron triplet displayed as concealed")
				}
			}
		})
	}
}
func TestBonusExplanationByCategory(t *testing.T) {
	c := context()
	c.Riichi = true
	c.Indicators = []TileType{3, 12}
	c.UraIndicators = []TileType{12, 3}
	h := hand(t, "123m406m789p123s55p", c)
	e, err := Evaluate(h)
	if err != nil {
		t.Fatal(err)
	}
	assertAccounting(t, e)
	b := e.Breakdown.Bonus
	if b.Dora != 1 || b.KanDora != 2 || b.Ura != 2 || b.KanUra != 1 || b.Aka != 1 || b.Total != 7 {
		t.Fatal(b)
	}
	for _, row := range b.Items {
		if row.Count != len(row.Tiles) {
			t.Fatal(row)
		}
		for _, tile := range row.Tiles {
			if row.Dora != nil && tile.Type() != *row.Dora {
				t.Fatal(row)
			}
		}
	}
	h = hand(t, "234p234s66p456s", context())
	h.Melds = []Meld{{Kind: Chi, Tiles: tiles(t, "406m")}}
	e, err = Evaluate(h)
	if err != nil || e.Breakdown.Bonus.Aka != 1 {
		t.Fatal(e, err)
	}
	c = context()
	c.Indicators = []TileType{3}
	e, err = Evaluate(hand(t, "1112345678999m5m", c))
	if err != nil {
		t.Fatal(err)
	}
	assertAccounting(t, e)
	if e.Breakdown.Bonus.Counted || e.Dora != 0 || e.Breakdown.Bonus.Dora == 0 || e.Breakdown.Fu.Rule != "yakuman_not_applicable" {
		t.Fatal(e.Breakdown)
	}
}
func TestPointExplanationLimits(t *testing.T) {
	for _, tc := range []struct {
		han, fu, yakuman, base int
		limit                  string
	}{{1, 30, 0, 240, "none"}, {4, 40, 0, 2000, "mangan"}, {6, 30, 0, 3000, "haneman"}, {8, 30, 0, 4000, "baiman"}, {11, 30, 0, 6000, "sanbaiman"}, {13, 30, 0, 8000, "kazoe_yakuman"}, {0, 0, 2, 16000, "yakuman"}} {
		e := Evaluation{Han: tc.han, Fu: tc.fu, Yakuman: tc.yakuman}
		p := pointBreakdown(e, context())
		if p.Base != tc.base || p.Limit != tc.limit {
			t.Fatal(p)
		}
		payment, err := Points(tc.han, tc.fu, tc.yakuman, false)
		if err != nil || p.Terms[0].Amount != payment.Ron {
			t.Fatal(p, payment, err)
		}
	}
}
func TestDetailedSettlementPreservesTransfers(t *testing.T) {
	for _, tc := range []struct {
		wins                           []Win
		dealer, discarder, honba, pool int
	}{
		{[]Win{{Seat: 2, Score: Evaluation{Han: 1, Fu: 30}}, {Seat: 1, Score: Evaluation{Han: 1, Fu: 30}}}, 0, 3, 2, 3},
		{[]Win{{Seat: 1, Score: Evaluation{Yakuman: 2, Yaku: []Yaku{{Name: "daisangen", Yakuman: 1}, {Name: "tsuuiisou", Yakuman: 1}}}, Responsibility: map[string]int{"daisangen": 2}}}, 0, 3, 1, 0},
		{[]Win{{Seat: 1, Score: Evaluation{Han: 1, Fu: 30}}}, 0, -1, 2, 1},
	} {
		tr, lines, err := SettleWinsDetailed(tc.wins, tc.dealer, tc.discarder, tc.honba, tc.pool)
		if err != nil {
			t.Fatal(err)
		}
		base, err := SettleWins(tc.wins, tc.dealer, tc.discarder, tc.honba, tc.pool)
		if err != nil || !reflect.DeepEqual(tr, base) {
			t.Fatal(tr, base, err)
		}
		if len(lines) != len(tr) {
			t.Fatal(lines, tr)
		}
		for i, line := range lines {
			if line.Base+line.Honba+line.Deposits != line.Amount || line.From != tr[i].From || line.To != tr[i].To || line.Amount != tr[i].Amount {
				t.Fatal(line, tr[i])
			}
		}
	}
}
func TestSettlementVisibleAndPersistent(t *testing.T) {
	e := testEngine(t)
	s := scenario(t, [4]string{"123m456p789s111z55p", "", "", ""}, 0)
	s.Honba = 2
	s.Points[1] -= 2000
	s.Pool = 2
	s = act(t, e, s, 0, "tsumo")
	if s.Result.Settlement == nil || s.Result.Scores[0].Breakdown == nil {
		t.Fatal("missing result details")
	}
	for _, viewer := range []api.Viewer{{Public: true}, {SeatID: s.Seats[1]}} {
		observation, err := e.Observe(s, viewer)
		if err != nil {
			t.Fatal(err)
		}
		var public publicView
		if err = json.Unmarshal(observation.Public, &public); err != nil {
			t.Fatal(err)
		}
		if public.Result == nil || public.Result.Settlement == nil || public.Result.Scores[0].Breakdown == nil {
			t.Fatal("visible details missing")
		}
	}
	totals := map[string]int{}
	for _, line := range s.Result.Settlement.Lines {
		totals[line.From] -= line.Amount
		totals[line.To] += line.Amount
	}
	for _, balance := range s.Result.Settlement.Balances {
		if balance.Before+balance.Change != balance.After || balance.Change != totals[balance.Account] {
			t.Fatal(balance, totals)
		}
	}
	blob, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := e.Decode(blob)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.(*tableState).Result.Settlement, s.Result.Settlement) {
		t.Fatal("decode lost settlement details")
	}
}
func TestFinalStandingsExplanation(t *testing.T) {
	final, err := FinalStandings([4]int{40000, 30000, 20000, 9000}, 1, [4]int{0, 1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	s := &tableState{Seats: [4]api.SeatID{"a", "b", "c", "d"}, Final: final}
	sum := 0
	for _, row := range s.standingsView() {
		d := row.Calculation
		if d.ReturnPoints != 30000 || d.DifferencePoints != row.Points-30000 || d.PointScoreHundredths+d.UmaHundredths+d.OkaHundredths != row.ResultHundredths || d.TotalHundredths != row.ResultHundredths {
			t.Fatal(row)
		}
		sum += row.ResultHundredths
	}
	if sum != 0 {
		t.Fatal("final score not conserved", sum)
	}
}
