package leping

import (
	"fmt"
	"slices"
)

func (s *state) validate() error {
	bad := func() error { return fault("CORRUPT_STATE") }
	if s.PaymentCap < 1 || s.PaymentCap > MaxPaymentCap || s.Version != RuleVersion || s.Session == "" || len(s.Session) > 128 || s.Revision == 0 || (s.Limit != 16 && s.Limit != 24) || s.Hand < 1 || s.Hand > s.Limit || s.Dealer < 0 || s.Dealer > 3 || s.Turn < 0 || s.Turn > 3 || s.NextDealer < 0 || s.NextDealer > 3 || s.Wall.validate() != nil {
		return bad()
	}
	seenSeats := map[string]bool{}
	total := 0
	for i, id := range s.Seats {
		if id == "" || len(id) > 128 || seenSeats[string(id)] || s.Points[i] < -s.Limit*3*min(s.PaymentCap, 144) || s.Points[i] > s.Limit*3*min(s.PaymentCap, 144) {
			return bad()
		}
		seenSeats[string(id)] = true
		total += s.Points[i]
	}
	if total != 0 {
		return bad()
	}
	if s.Pending != nil {
		p := s.Pending
		if p.Seat < 0 || p.Seat > 3 || !p.Tile.Valid() {
			return bad()
		}
		switch p.Kind {
		case "discard":
			r := s.Players[p.Seat].River
			if len(r) == 0 || r[len(r)-1].Tile != p.Tile {
				return bad()
			}
		case "rob":
			ms := s.Players[p.Seat].Melds
			if p.Meld < 0 || p.Meld >= len(ms) || len(ms[p.Meld].Tiles) != 4 || !slices.Contains(ms[p.Meld].Tiles, p.Tile) {
				return bad()
			}
		default:
			return bad()
		}
	}
	if s.Result != nil {
		r := s.Result
		hand := s.Hand
		if s.Phase == "entropy" {
			hand--
		}
		if r.HandID != fmt.Sprintf("%s/hand/%d", s.Session, hand) {
			return bad()
		}
		if len(r.Winners) > 3 || r.Source < -1 || r.Source > 3 {
			return bad()
		}
		var seen [4]bool
		for _, w := range r.Winners {
			if w < 0 || w > 3 || seen[w] {
				return bad()
			}
			seen[w] = true
		}
		switch r.Reason {
		case "tsumo", "ron", "rob":
			if len(r.Winners) == 0 || r.Source < 0 || len(r.Scores) != len(r.Winners) || r.Tile == nil || !r.Tile.Valid() {
				return bad()
			}
			if r.Reason == "tsumo" && (len(r.Winners) != 1 || r.Winners[0] != r.Source) {
				return bad()
			}
		case "reward", "exhaustive_reward":
			if len(r.Winners) != 1 || r.Winners[0] != r.Source {
				return bad()
			}
		case "exhaustive", "four_identical", "three_indicators":
			if len(r.Winners) != 0 {
				return bad()
			}
		default:
			return bad()
		}
		for _, p := range r.Transfers {
			if p.Amount < 1 || p.Amount > int64(s.PaymentCap) || p.From == p.To || !seenSeats[p.From] || !seenSeats[p.To] {
				return bad()
			}
		}
	}
	var owned [136]bool
	add := func(t Tile) bool {
		if !t.Valid() || owned[t] {
			return false
		}
		owned[t] = true
		return true
	}
	refs := [4]map[int]bool{}
	for i := range refs {
		refs[i] = map[int]bool{}
	}
	kans := 0
	for seat, p := range s.Players {
		extra := false
		if s.Phase == "turn" || s.Phase == "kan_choice" {
			extra = seat == s.Turn
		}
		if s.Pending != nil && s.Pending.Kind == "rob" && s.Pending.Seat == seat {
			extra = true
		}
		if s.Result != nil {
			r := s.Result
			hand := s.Hand
			if s.Phase == "entropy" {
				hand--
			}
			if r.HandID != fmt.Sprintf("%s/hand/%d", s.Session, hand) {
				return bad()
			}
			extra = (r.Reason == "tsumo" || r.Reason == "reward") && slices.Contains(r.Winners, seat) || r.Reason == "rob" && r.Source == seat
		}
		n := 13
		if extra {
			n++
		}
		if len(p.Hand)+3*len(p.Melds) != n || len(p.Melds) > 4 || len(p.River) > 102 || p.Drawn < -1 || p.Drawn > 135 || p.Draws < 0 || p.Draws > 70 || p.BonusDiscards < 0 || p.BonusDiscards > 4 {
			return bad()
		}
		if p.Drawn >= 0 && !slices.Contains(p.Hand, Tile(p.Drawn)) {
			return bad()
		}
		if !slices.IsSorted(p.Hand) {
			return bad()
		}
		for _, t := range p.Hand {
			if !add(t) {
				return bad()
			}
		}
		bonusDiscards := 0
		for _, d := range p.River {
			if !d.Tile.Valid() {
				return bad()
			}
			if d.Tile.Type() == s.bonus() {
				bonusDiscards++
			}
			if !d.Called && !add(d.Tile) {
				return bad()
			}
		}
		if p.BonusDiscards != bonusDiscards {
			return bad()
		}
		for _, m := range p.Melds {
			if !validMeld(m) {
				return bad()
			}
			if len(m.Tiles) == 4 {
				kans++
			}
			for _, t := range m.Tiles {
				if !add(t) {
					return bad()
				}
			}
			if m.Kind == "ankan" {
				if m.From != -1 || m.Discard != -1 {
					return bad()
				}
				continue
			}
			if m.From < 0 || m.From > 3 || m.From == seat || m.Discard < 0 || m.Discard >= len(s.Players[m.From].River) || refs[m.From][m.Discard] {
				return bad()
			}
			d := s.Players[m.From].River[m.Discard]
			if !d.Called || !slices.Contains(m.Tiles, d.Tile) {
				return bad()
			}
			refs[m.From][m.Discard] = true
		}
	}
	if kans != s.Wall.Supplement {
		return bad()
	}
	for i, p := range s.Players {
		for index, d := range p.River {
			if d.Called != refs[i][index] {
				return bad()
			}
		}
	}
	var consumed [136]bool
	for _, t := range s.Wall.Tiles[:s.Wall.Front] {
		consumed[t] = true
	}
	for i := 0; i < s.Wall.Supplement; i++ {
		consumed[s.Wall.Tiles[102+2*i]] = true
	}
	if owned != consumed {
		return bad()
	}
	switch s.Phase {
	case "turn", "kan_choice", "response":
		if s.Result != nil || s.Sequence == 0 || s.Generation == 0 || s.Generation > s.Revision {
			return bad()
		}
		if s.Phase == "turn" {
			if s.Pending != nil || s.Actors != one(s.Turn) {
				return bad()
			}
		}
		if s.Phase == "kan_choice" {
			if s.Pending == nil || s.Pending.Kind != "rob" || s.Pending.Seat != s.Turn || s.Actors != one(s.Turn) {
				return bad()
			}
		}
		if s.Phase == "response" {
			if s.Pending == nil {
				return bad()
			}
			for i, a := range s.Actors {
				if a != (i != s.Pending.Seat) {
					return bad()
				}
			}
		}
		for i, a := range s.Choices {
			if a != nil {
				if !s.Actors[i] || s.Phase != "response" {
					return bad()
				}
				switch a.Kind {
				case "pass", "ron":
					if len(a.Tiles) != 0 {
						return bad()
					}
				case "pon", "chi":
					if len(a.Tiles) != 2 {
						return bad()
					}
				case "minkan":
					if len(a.Tiles) != 3 {
						return bad()
					}
				default:
					return bad()
				}
				if _, ok := without(s.Players[i].Hand, a.Tiles...); !ok {
					return bad()
				}
			}
		}
	case "settlement", "ended", "entropy":
		if s.Result == nil || s.Actors != [4]bool{} || s.Choices != [4]*action{} {
			return bad()
		}
		if s.Phase == "ended" && s.Hand != s.Limit {
			return bad()
		}
	default:
		return bad()
	}
	return nil
}
