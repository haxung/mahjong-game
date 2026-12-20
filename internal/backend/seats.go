package backend

import (
	"strconv"

	"mahjong/internal/storage"
)

func changeSeat(r *Room, i int, q Request) (*Room, error) {
	if r.Status != "waiting" {
		return nil, fail("INVALID_STATE")
	}
	user := r.Members[i].User
	if q.Type == "room.seat" {
		n, err := strconv.Atoi(string(q.TargetSeat))
		if err != nil || n < 0 || n >= r.Binding.Rules.SeatCount || strconv.Itoa(n) != string(q.TargetSeat) || q.TargetUser == nil || q.TargetSeat == r.Members[i].Seat {
			return nil, fail("INVALID_PARAMETERS")
		}
		target := -1
		occupant := ""
		for j, m := range r.Members {
			if m.Seat == q.TargetSeat {
				target = j
				occupant = m.User
				break
			}
		}
		if occupant != *q.TargetUser {
			return nil, fail("STALE_SWAP")
		}
		if r.SeatSwap != nil {
			return nil, fail("INVALID_STATE")
		}
		if target < 0 {
			r.Members[i].Seat = q.TargetSeat
			r.Members[i].Ready = false
			return r, nil
		}
		if len(r.Members) < r.Binding.Rules.SeatCount || r.Members[target].Bot != "" {
			swapMembers(r, i, target)
			return r, nil
		}
		r.SeatSwap = &storage.SeatSwap{ID: id(), From: user, To: occupant}
		return r, nil
	}
	swap := r.SeatSwap
	if q.SwapID == "" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if swap == nil || swap.ID != q.SwapID {
		return nil, fail("STALE_SWAP")
	}
	if user != swap.To && (q.Type != "room.swap.cancel" || user != swap.From) {
		return nil, fail("FORBIDDEN")
	}
	if q.Type == "room.swap.accept" {
		from, err := member(r, swap.From)
		if err != nil {
			return nil, fail("STALE_SWAP")
		}
		swapMembers(r, from, i)
	}
	r.SeatSwap = nil
	return r, nil
}

func swapMembers(r *Room, a, b int) {
	r.Members[a].Seat, r.Members[b].Seat = r.Members[b].Seat, r.Members[a].Seat
	r.Members[a].Ready = r.Members[a].Bot != ""
	r.Members[b].Ready = r.Members[b].Bot != ""
}
