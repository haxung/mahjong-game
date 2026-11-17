package leping

import (
	"encoding/json"
	"fmt"
	"slices"

	api "mahjong/pkg/engineapi"
)

func (s *state) finish(reason string, winners []int, source int, tile *Tile, scores []Evaluation, t *api.Transition) error {
	r := &result{HandID: s.handID(), Reason: reason, Winners: winners, Source: source, Tile: tile, Scores: scores}
	pay := func(from, to, n int) {
		n = min(n, s.PaymentCap)
		if n > 0 {
			r.Transfers = append(r.Transfers, api.Transfer{From: string(s.Seats[from]), To: string(s.Seats[to]), Amount: int64(n)})
			s.Points[from] -= n
			s.Points[to] += n
		}
	}
	switch reason {
	case "tsumo", "ron", "rob":
		for i, w := range winners {
			for payer := 0; payer < 4; payer++ {
				if payer == w || reason != "tsumo" && payer != source {
					continue
				}
				n, err := Payment(scores[i], w, payer, s.Dealer, s.Players[w].BonusDiscards, s.Players[payer].BonusDiscards, s.PaymentCap)
				if err != nil {
					return err
				}
				pay(payer, w, n)
			}
		}
	case "reward", "exhaustive_reward":
		for payer := 0; payer < 4; payer++ {
			if payer != winners[0] {
				pay(payer, winners[0], 10)
			}
		}
	case "exhaustive":
		for payer := 0; payer < 4; payer++ {
			if payer != s.Dealer {
				pay(payer, s.Dealer, 2)
			}
		}
	case "four_identical", "three_indicators":
		for to := 0; to < 4; to++ {
			if to != s.Dealer {
				pay(s.Dealer, to, 2)
			}
		}
	default:
		return fault("ENGINE_INVARIANT_BROKEN")
	}
	s.NextDealer = next(s.Dealer)
	if reason == "tsumo" || reason == "reward" {
		if winners[0] == s.Dealer {
			s.NextDealer = s.Dealer
		}
	}
	if (reason == "ron" || reason == "rob") && len(winners) > 0 && winners[0] == s.Dealer {
		s.NextDealer = s.Dealer
	}
	s.Result = r
	s.Phase = "settlement"
	s.Sequence++
	s.Actors = [4]bool{}
	s.Choices = [4]*action{}
	data, err := json.Marshal(s.handResult())
	if err != nil {
		return err
	}
	batch := api.LedgerBatch{ID: fmt.Sprintf("%s/settlement", s.handID()), Reason: "leping." + reason, Unit: "points", Transfers: slices.Clone(r.Transfers), Details: data}
	t.LedgerBatches = append(t.LedgerBatches, batch)
	t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "hand_ended", Progress: s.progress(), Result: data})
	if s.Hand == s.Limit {
		s.Phase = "ended"
		final, err := json.Marshal(s.standings())
		if err != nil {
			return err
		}
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "session_ended", Progress: s.progress(), Result: final})
	} else {
		p := *s.progress()
		p.Dealer = s.Seats[s.NextDealer]
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "dealer_changed", Progress: &p})
	}
	return nil
}

type standing struct {
	Seat   api.SeatID `json:"seat"`
	Points int        `json:"points"`
	Rank   int        `json:"rank"`
}

func (s *state) standings() []standing {
	order := []int{0, 1, 2, 3}
	slices.SortStableFunc(order, func(a, b int) int { return s.Points[b] - s.Points[a] })
	var out []standing
	for i, seat := range order {
		out = append(out, standing{s.Seats[seat], s.Points[seat], i + 1})
	}
	return out
}

// Public results use stable seat IDs, never private array offsets.
type handResultView struct {
	HandID        string         `json:"hand_id"`
	Reason        string         `json:"reason"`
	Winners       []api.SeatID   `json:"winners"`
	Source        api.SeatID     `json:"source,omitempty"`
	Tile          *Tile          `json:"tile,omitempty"`
	Transfers     []api.Transfer `json:"transfers"`
	Scores        []Evaluation   `json:"scores,omitempty"`
	LedgerBatches []string       `json:"ledger_batches"`
}

func (s *state) handResult() *handResultView {
	r := s.Result
	if r == nil {
		return nil
	}
	v := &handResultView{HandID: r.HandID, Reason: r.Reason, Tile: r.Tile, Transfers: r.Transfers, Scores: r.Scores, LedgerBatches: []string{r.HandID + "/settlement"}}
	for _, seat := range r.Winners {
		v.Winners = append(v.Winners, s.Seats[seat])
	}
	if r.Source >= 0 {
		v.Source = s.Seats[r.Source]
	}
	return v
}
