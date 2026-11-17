package riichi

import (
	"encoding/json"
	"fmt"
	"slices"

	api "mahjong/pkg/engineapi"
)

func (s *tableState) applyLedger(reason string, transfers []Transfer, t *api.Transition) error {
	if len(transfers) == 0 {
		return nil
	}
	batch := api.LedgerBatch{ID: fmt.Sprintf("%s/ledger/%d/%d", s.Session, s.Revision, len(t.LedgerBatches)), Reason: reason, Unit: "points"}
	account := func(index int) string {
		if index == 4 {
			return s.poolAccount()
		}
		return string(s.Seats[index])
	}
	balances := [5]int{s.Points[0], s.Points[1], s.Points[2], s.Points[3], 1000 * s.Pool}
	for _, tr := range transfers {
		if tr.From < 0 || tr.From > 4 || tr.To < 0 || tr.To > 4 || tr.From == tr.To || tr.Amount < 0 || tr.Amount > 1000000 {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		balances[tr.From] -= tr.Amount
		balances[tr.To] += tr.Amount
		batch.Transfers = append(batch.Transfers, api.Transfer{From: account(tr.From), To: account(tr.To), Amount: int64(tr.Amount)})
	}
	if balances[4] < 0 || balances[4]%1000 != 0 {
		return engineError("ENGINE_INVARIANT_BROKEN")
	}
	for i := range s.Points {
		s.Points[i] = balances[i]
	}
	s.Pool = balances[4] / 1000
	t.LedgerBatches = append(t.LedgerBatches, batch)
	return nil
}
func (s *tableState) win(seats []int, discarder int, t *api.Transition) error {
	wins := make([]Win, 0, len(seats))
	scores := make([]Evaluation, 0, len(seats))
	reveal := [4]bool{}
	var tile TileID
	for _, seat := range seats {
		score, err := s.evaluate(seat, discarder < 0)
		if err != nil {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		liability := map[string]int{}
		for _, name := range []string{"daisangen", "daisuushii"} {
			if source, ok := s.Players[seat].Responsibility[name]; ok && hasYaku(score, name) {
				liability[name] = source
			}
		}
		wins = append(wins, Win{Seat: seat, Score: score, Responsibility: liability})
		scores = append(scores, score)
		reveal[seat] = true
	}
	if discarder < 0 {
		tile = TileID(s.Players[seats[0]].Drawn)
	} else {
		tile = s.Pending.Tile
		if s.Pending.Kind != "discard" {
			rest, ok := without(s.Players[discarder].Hand, tile)
			if !ok {
				return engineError("ENGINE_INVARIANT_BROKEN")
			}
			s.Players[discarder].Hand = rest
			s.Players[discarder].Drawn = -1
			s.Robbed = &tile
		}
	}
	before := s.Points
	poolBefore := s.Pool
	transfers, lines, err := SettleWinsDetailed(wins, s.Dealer, discarder, s.Honba, s.Pool)
	if err != nil {
		return err
	}
	if err = s.applyLedger("win", transfers, t); err != nil {
		return err
	}
	s.Result = &handResult{Settlement: s.settlementBreakdown(lines, before, poolBefore), HandID: s.handID(), Reason: "ron", Winners: slices.Clone(seats), Scores: scores, Reveal: reveal, WinningTile: &tile}
	if discarder < 0 {
		s.Result.Reason = "tsumo"
	}
	repeat := slices.Contains(seats, s.Dealer)
	nextHonba := 0
	if repeat {
		nextHonba = s.Honba + 1
	}
	return s.finishHand(repeat, nextHonba, t)
}
func (s *tableState) drawEnd(reason string, declarer int, t *api.Transition) error {
	r := &handResult{HandID: s.handID(), Reason: reason}
	before, poolBefore := s.Points, s.Pool
	var lines []PaymentLine
	repeat := true
	if reason == "kyuushu" {
		if declarer < 0 || declarer > 3 {
			return engineError("ENGINE_INVARIANT_BROKEN")
		}
		r.Reveal[declarer] = true
	}
	if reason == "exhaustive" {
		for seat, p := range s.Players {
			waits, err := Waits(p.Hand, s.melds(seat))
			if err != nil {
				return err
			}
			r.Tenpai[seat] = len(waits) > 0
			r.Reveal[seat] = r.Tenpai[seat]
		}
		for seat, p := range s.Players {
			qualifies := len(p.Discards) > 0
			for _, d := range p.Discards {
				qualifies = qualifies && d.Tile.Type().Outside() && !d.Called
			}
			if !qualifies {
				continue
			}
			score := Evaluation{Han: 5, Fu: 30}
			payment, err := Points(5, 30, 0, seat == s.Dealer)
			if err != nil {
				return err
			}
			score.Payment = payment
			transfers, winLines, err := SettleWinsDetailed([]Win{{Seat: seat, Score: score}}, s.Dealer, -1, s.Honba, 0)
			if err != nil {
				return err
			}
			if err = s.applyLedger("nagashi", transfers, t); err != nil {
				return err
			}
			lines = append(lines, winLines...)
			r.Winners = append(r.Winners, seat)
			r.Scores = append(r.Scores, score)
		}
		if len(r.Winners) == 0 {
			transfers := ExhaustiveDraw(r.Tenpai)
			for _, tr := range transfers {
				lines = append(lines, PaymentLine{From: tr.From, To: tr.To, Base: tr.Amount, Amount: tr.Amount, Reason: "noten"})
			}
			if err := s.applyLedger("noten", transfers, t); err != nil {
				return err
			}
		} else {
			r.Reason = "nagashi"
		}
		repeat = r.Tenpai[s.Dealer]
	}
	r.Settlement = s.settlementBreakdown(lines, before, poolBefore)
	s.Result = r
	return s.finishHand(repeat, s.Honba+1, t)
}
func (s *tableState) finishHand(repeat bool, nextHonba int, t *api.Transition) error {
	s.Pending = nil
	s.Decision = decision{}
	s.NextDealer = s.Dealer
	s.NextHandNumber = s.HandNumber
	s.NextHonba = nextHonba
	if !repeat {
		s.NextDealer = (s.Dealer + 1) % 4
		s.NextHandNumber++
	}
	result, err := json.Marshal(s.handView())
	if err != nil {
		return err
	}
	t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "hand_ended", Progress: s.progress(), Result: result})
	end := s.NextHandNumber >= 8
	for _, points := range s.Points {
		end = end || points < 0
	}
	s.Sequence++
	if end {
		final, err := FinalStandings(s.Points, s.Pool, s.Initial)
		if err != nil {
			return err
		}
		if s.Pool > 0 {
			before, poolBefore := s.Points, s.Pool
			amount := 1000 * s.Pool
			if err = s.applyLedger("final_pool", []Transfer{{4, final[0].Seat, 1000 * s.Pool}}, t); err != nil {
				return err
			}
			s.FinalSettlement = s.settlementBreakdown([]PaymentLine{{From: 4, To: final[0].Seat, Deposits: amount, Amount: amount, Reason: "final_pool"}}, before, poolBefore)
		}
		s.Final = final
		s.Phase = "ended"
		reason := "south_four"
		for _, points := range s.Points {
			if points < 0 {
				reason = "bankruptcy"
			}
		}
		data, err := json.Marshal(struct {
			Reason  string         `json:"reason"`
			Ranking []standingView `json:"ranking"`
		}{reason, s.standingsView()})
		if err != nil {
			return err
		}
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "session_ended", Result: data})
		return nil
	}
	s.Phase = "settlement"
	return nil
}

type handView struct {
	Settlement  *SettlementBreakdown `json:"settlement,omitempty"`
	HandID      string               `json:"hand_id"`
	Reason      string               `json:"reason"`
	Winners     []api.SeatID         `json:"winners"`
	Scores      []Evaluation         `json:"scores"`
	Tenpai      []api.SeatID         `json:"tenpai,omitempty"`
	WinningTile *TileID              `json:"winning_tile,omitempty"`
}
type StandingBreakdown struct {
	ReturnPoints         int `json:"return_points"`
	DifferencePoints     int `json:"difference_points"`
	PointScoreHundredths int `json:"point_score_hundredths"`
	UmaHundredths        int `json:"uma_hundredths"`
	OkaHundredths        int `json:"oka_hundredths"`
	TotalHundredths      int `json:"total_hundredths"`
}
type standingView struct {
	Calculation      StandingBreakdown `json:"calculation"`
	Seat             api.SeatID        `json:"seat"`
	Points           int               `json:"points"`
	Rank             int               `json:"rank"`
	ResultHundredths int               `json:"result_hundredths"`
}

func (s *tableState) handView() *handView {
	if s.Result == nil {
		return nil
	}
	r := s.Result
	v := &handView{Settlement: r.Settlement, HandID: r.HandID, Reason: r.Reason, Scores: r.Scores, WinningTile: r.WinningTile}
	for _, seat := range r.Winners {
		v.Winners = append(v.Winners, s.Seats[seat])
	}
	for seat, tenpai := range r.Tenpai {
		if tenpai {
			v.Tenpai = append(v.Tenpai, s.Seats[seat])
		}
	}
	return v
}
func (s *tableState) standingsView() []standingView {
	out := make([]standingView, len(s.Final))
	for i, r := range s.Final {
		uma := [4]int{2000, 1000, -1000, -2000}
		oka := 0
		if r.Rank == 1 {
			oka = 2000
		}
		calculation := StandingBreakdown{ReturnPoints: 30000, DifferencePoints: r.Points - 30000, PointScoreHundredths: (r.Points - 30000) / 10, UmaHundredths: uma[r.Rank-1], OkaHundredths: oka, TotalHundredths: r.ResultHundredths}
		out[i] = standingView{Calculation: calculation, Seat: s.Seats[r.Seat], Points: r.Points, Rank: r.Rank, ResultHundredths: r.ResultHundredths}
	}
	return out
}

type SettlementLine struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Base     int    `json:"base"`
	Honba    int    `json:"honba"`
	Deposits int    `json:"deposits"`
	Amount   int    `json:"amount"`
	Reason   string `json:"reason"`
}
type BalanceChange struct {
	Account string `json:"account"`
	Before  int    `json:"before"`
	Change  int    `json:"change"`
	After   int    `json:"after"`
}
type SettlementBreakdown struct {
	Version      string           `json:"version"`
	Unit         string           `json:"unit"`
	Honba        int              `json:"honba"`
	RiichiSticks int              `json:"riichi_sticks"`
	Lines        []SettlementLine `json:"lines"`
	Balances     []BalanceChange  `json:"balances"`
}

func (s *tableState) settlementBreakdown(lines []PaymentLine, before [4]int, pool int) *SettlementBreakdown {
	view := &SettlementBreakdown{Version: "riichi/settlement-breakdown/v1.0.0", Unit: "points", Honba: s.Honba, RiichiSticks: pool}
	account := func(seat int) string {
		if seat == 4 {
			return s.poolAccount()
		}
		return string(s.Seats[seat])
	}
	for _, line := range lines {
		view.Lines = append(view.Lines, SettlementLine{From: account(line.From), To: account(line.To), Base: line.Base, Honba: line.Honba, Deposits: line.Deposits, Amount: line.Amount, Reason: line.Reason})
	}
	for i, points := range before {
		view.Balances = append(view.Balances, BalanceChange{Account: account(i), Before: points, After: s.Points[i], Change: s.Points[i] - points})
	}
	view.Balances = append(view.Balances, BalanceChange{Account: s.poolAccount(), Before: 1000 * pool, After: 1000 * s.Pool, Change: 1000 * (s.Pool - pool)})
	return view
}
