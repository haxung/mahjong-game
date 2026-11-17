package riichi

import (
	"errors"
	"sort"
)

// Transfer accounts 0..3 are seats; account 4 is the session riichi pool.
// Amount is an integer number of table points.
type Transfer struct{ From, To, Amount int }
type Win struct {
	Seat  int
	Score Evaluation
	// Responsibility maps a named responsibility yakuman to its liable seat.
	// Only daisangen and daisuushii are accepted; liability is established by history.
	Responsibility map[string]int
}

// SettleWins preserves the caller's winner order. Deposits go to the nearest
// winner clockwise from the discarder. For tsumo discarder must be -1.
type PaymentLine struct {
	From     int    `json:"from"`
	To       int    `json:"to"`
	Base     int    `json:"base"`
	Honba    int    `json:"honba"`
	Deposits int    `json:"deposits"`
	Amount   int    `json:"amount"`
	Reason   string `json:"reason"`
}

func SettleWins(wins []Win, dealer, discarder, honba, deposits int) ([]Transfer, error) {
	return settleWins(wins, dealer, discarder, honba, deposits, nil)
}
func SettleWinsDetailed(wins []Win, dealer, discarder, honba, deposits int) ([]Transfer, []PaymentLine, error) {
	var lines []PaymentLine
	transfers, err := settleWins(wins, dealer, discarder, honba, deposits, &lines)
	return transfers, lines, err
}
func settleWins(wins []Win, dealer, discarder, honba, deposits int, lines *[]PaymentLine) ([]Transfer, error) {
	if dealer < 0 || dealer > 3 || discarder < -1 || discarder > 3 || honba < 0 || honba > 10000 || deposits < 0 || deposits > 100 {
		return nil, errors.New("invalid settlement")
	}
	if len(wins) == 0 || len(wins) > 3 || discarder == -1 && len(wins) != 1 {
		return nil, errors.New("invalid winners")
	}
	var seen [4]bool
	var transfers []Transfer
	pay := func(from, to, n int, reason string, extra int) {
		if n > 0 {
			transfers = append(transfers, Transfer{from, to, n})
			if lines != nil {
				line := PaymentLine{From: from, To: to, Base: n - extra, Honba: extra, Amount: n, Reason: reason}
				if reason == "deposits" {
					line.Base = 0
					line.Deposits = n
				}
				*lines = append(*lines, line)
			}
		}
	}
	for _, w := range wins {
		if w.Seat < 0 || w.Seat > 3 || seen[w.Seat] || w.Seat == discarder {
			return nil, errors.New("invalid winning seat")
		}
		seen[w.Seat] = true
		p, err := Points(w.Score.Han, w.Score.Fu, w.Score.Yakuman, w.Seat == dealer)
		if err != nil {
			return nil, err
		}
		liableCount := 0
		for _, name := range []string{"daisangen", "daisuushii"} {
			seat, ok := w.Responsibility[name]
			if !ok {
				continue
			}
			valid := false
			for _, y := range w.Score.Yaku {
				valid = valid || y.Name == name && y.Yakuman == 1
			}
			if !valid || seat < 0 || seat > 3 || seat == w.Seat {
				return nil, errors.New("invalid responsibility")
			}
			liableCount++
			one, err := Points(0, 0, 1, w.Seat == dealer)
			if err != nil {
				return nil, err
			}
			if discarder < 0 {
				amount := one.Dealer + 2*one.Child
				if w.Seat == dealer {
					amount = 3 * one.Child
				}
				pay(seat, w.Seat, amount, "responsibility:"+name, 0)
			} else if seat == discarder {
				pay(seat, w.Seat, one.Ron, "responsibility:"+name, 0)
			} else {
				pay(seat, w.Seat, one.Ron/2, "responsibility:"+name, 0)
				pay(discarder, w.Seat, one.Ron/2, "responsibility:"+name, 0)
			}
		}
		if len(w.Responsibility) != liableCount || liableCount > w.Score.Yakuman {
			return nil, errors.New("unsupported responsibility")
		}
		if liableCount > 0 {
			p = Payment{}
			if w.Score.Yakuman > liableCount {
				p, err = Points(0, 0, w.Score.Yakuman-liableCount, w.Seat == dealer)
				if err != nil {
					return nil, err
				}
			}
		}
		if discarder >= 0 {
			pay(discarder, w.Seat, p.Ron+300*honba, "hand", 300*honba)
		} else {
			for seat := 0; seat < 4; seat++ {
				if seat == w.Seat {
					continue
				}
				amount := p.Child
				if seat == dealer {
					amount = p.Dealer
				}
				pay(seat, w.Seat, amount+100*honba, "hand", 100*honba)
			}
		}
	}
	if deposits > 0 {
		recipient := wins[0].Seat
		if discarder >= 0 {
			for _, w := range wins {
				if (w.Seat-discarder+4)%4 < (recipient-discarder+4)%4 {
					recipient = w.Seat
				}
			}
		}
		pay(4, recipient, 1000*deposits, "deposits", 0)
	}
	return transfers, nil
}

// ExhaustiveDraw returns noten transfers; all or no seats tenpai pay nothing.
func ExhaustiveDraw(tenpai [4]bool) []Transfer {
	count := 0
	for _, v := range tenpai {
		if v {
			count++
		}
	}
	if count == 0 || count == 4 {
		return nil
	}
	// Pairwise transfers avoid introducing a synthetic noten account.
	creditors := []int{}
	for seat, v := range tenpai {
		if v {
			creditors = append(creditors, seat)
		}
	}
	due := make([]int, len(creditors))
	for i := range due {
		due[i] = 3000 / count
	}
	var out []Transfer
	for seat, v := range tenpai {
		if v {
			continue
		}
		debt := 3000 / (4 - count)
		for i, to := range creditors {
			n := debt
			if n > due[i] {
				n = due[i]
			}
			if n > 0 {
				out = append(out, Transfer{seat, to, n})
				due[i] -= n
				debt -= n
			}
		}
	}
	return out
}

type Standing struct{ Seat, Points, Rank, ResultHundredths int }

// FinalStandings uses initial east/south/west/north seat order to break ties.
// ResultHundredths represents 0.01 result points, retaining every 100 table points.
func FinalStandings(points [4]int, deposits int, initialOrder [4]int) ([]Standing, error) {
	if deposits < 0 || deposits > 100 {
		return nil, errors.New("invalid pool")
	}
	total := deposits * 1000
	seen := [4]bool{}
	for _, p := range points {
		if p%100 != 0 || p < -1000000 || p > 1000000 {
			return nil, errors.New("invalid points")
		}
		total += p
	}
	if total != 100000 {
		return nil, errors.New("point conservation failed")
	}
	order := make([]int, 4)
	for i, s := range initialOrder {
		if s < 0 || s > 3 || seen[s] {
			return nil, errors.New("invalid initial order")
		}
		seen[s] = true
		order[i] = s
	}
	sort.SliceStable(order, func(i, j int) bool { return points[order[i]] > points[order[j]] })
	points[order[0]] += 1000 * deposits
	uma := [4]int{20, 10, -10, -20}
	out := make([]Standing, 4)
	for i, s := range order {
		result := (points[s]-30000)/10 + 100*uma[i]
		if i == 0 {
			result += 2000
		}
		out[i] = Standing{s, points[s], i + 1, result}
	}
	return out, nil
}
