package memory

import (
	"fmt"
	"sort"
	"strconv"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
)

type selector struct {
	in, out *storage.State
	seen    map[string]bool
	q       storage.Query
}

func (s *selector) visit(kind, id string) bool {
	key := kind + ":" + id
	if id == "" || s.seen[key] {
		return false
	}
	s.seen[key] = true
	return true
}
func sorted[T any](items map[string]T) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func selectState(in *storage.State, q storage.Query) (*storage.State, error) {
	if q.Limit == 0 {
		q.Limit = 256
	}
	if q.Limit < 0 || q.Limit > 4096 {
		return nil, storage.ErrInvalidMutation
	}
	s := selector{in: in, out: storage.NewState(), q: q, seen: map[string]bool{}}
	switch q.Scope {
	case storage.ReceiptScope:
		s.receipt(q.UserID, q.RequestID)
	case storage.UserScope:
		s.user(q.UserID)
	case storage.CommandScope:
		s.user(q.UserID)
		s.receipt(q.UserID, q.RequestID)
		s.room(q.RoomID)
		s.code(q.JoinCode)
		if q.PoolID != "" {
			s.pool(q.PoolID, q.PoolBinding)
		}
		if q.CodeLength > 0 {
			s.issueCode(q.CodeLength)
		}
	case storage.RoomScope:
		s.room(q.RoomID)
	case storage.CodeScope:
		s.code(q.JoinCode)
	case storage.PoolScope:
		s.pool(q.PoolID, q.PoolBinding)
	case storage.SessionScope:
		if err := s.session(q.SessionID, false); err != nil {
			return nil, err
		}
	case storage.RecordsScope:
		var ids []string
		for _, id := range sorted(in.Sessions) {
			row := in.Sessions[id]
			if id <= q.After {
				continue
			}
			for _, m := range row.Value.Members {
				if m.User == q.UserID {
					ids = append(ids, id)
					break
				}
			}
		}
		if len(ids) > q.Limit {
			s.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			if err := s.session(id, true); err != nil {
				return nil, err
			}
		}
	case storage.ScheduleScope:
		var ids []string
		for _, id := range sorted(in.Rooms) {
			room := in.Rooms[id].Value
			if room == nil || room.Status == "closed" || id <= q.After {
				continue
			}
			due := q.IncludeIdle
			if room.Continuation != nil && !q.At.Before(room.Continuation.Deadline) {
				due = true
			}
			if row := in.Sessions[room.SessionID]; row.Value != nil && (storage.MaterialPending(row.Value) || !row.WakeAt.IsZero() && !q.At.Before(row.WakeAt)) {
				due = true
			}
			if due {
				ids = append(ids, id)
			}
		}
		if len(ids) > q.Limit {
			s.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			s.room(id)
		}
		for id, pool := range in.Pools {
			count, due := 0, false
			for _, ticket := range in.Tickets {
				if ticket.Value != nil && storage.BindingID(ticket.Value.Binding) == id && ticket.Value.Reservation == "" {
					count++
				}
			}
			for _, reservation := range in.Reservations {
				if reservation.Value != nil && !q.At.Before(reservation.Value.Deadline) && len(reservation.Value.Users) > 0 {
					ticket := in.Tickets[reservation.Value.Users[0]].Value
					if ticket != nil && storage.BindingID(ticket.Binding) == id {
						due = true
					}
				}
			}
			if due || pool.Value != nil && count >= pool.Value.Binding.Rules.SeatCount {
				s.poolHead(id, nil)
			}
		}
	case storage.RecoveryScope:
		for id, row := range in.Rooms {
			if row.Value != nil && row.Value.Status != "closed" {
				s.room(id)
			}
		}
		for user := range in.Tickets {
			s.ticket(user)
		}
		for code := range in.Codes {
			s.code(code)
		}
		for id := range in.CodePools {
			s.out.CodePools[id] = in.CodePools[id]
		}
		for id := range in.Pools {
			s.poolHead(id, nil)
		}
		var ids []string
		for _, id := range sorted(in.Sessions) {
			if id > q.After {
				ids = append(ids, id)
			}
		}
		if len(ids) > q.Limit {
			s.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			if err := s.session(id, false); err != nil {
				return nil, err
			}
		}
		s.out.Complete = s.out.Next == "" && q.After == ""
	case storage.UsageScope:
		for length := 5; length <= 8; length++ {
			size := int64(1)
			for range length {
				size *= 10
			}
			usage := storage.CodeUsage{Length: length, Fresh: size}
			pool := in.CodePools[strconv.Itoa(length)]
			if pool.Value != nil {
				usage.Fresh -= int64(pool.Value.Next)
			}
			count := int64(0)
			for code, row := range in.Codes {
				if len(code) != length || row.Value == nil {
					continue
				}
				count++
				switch {
				case row.Value.RoomID != "":
					usage.Active++
				case q.At.Before(row.Value.ReusableAt):
					usage.Cooling++
				default:
					usage.Reusable++
				}
			}
			if size-usage.Fresh != count {
				return nil, storage.ErrCorrupt
			}
			s.out.CodePools[strconv.Itoa(length)] = pool
			s.out.Usage = append(s.out.Usage, usage)
		}
	default:
		return nil, storage.ErrInvalidMutation
	}
	if q.RoomID != "" {
		room := s.out.Rooms[q.RoomID].Value
		if room != nil && room.SessionID != "" {
			if err := s.session(room.SessionID, false); err != nil {
				return nil, err
			}
		}
	}
	out, err := storage.Clone(s.out)
	if err != nil {
		return nil, err
	}
	for id, row := range out.Sessions {
		if row.Value != nil {
			row.Value.StoredRecordDigest = s.out.Sessions[id].Value.StoredRecordDigest
			out.Sessions[id] = row
		}
	}
	return out, nil
}
func (s *selector) room(id string) {
	if !s.visit("room", id) {
		return
	}
	row := s.in.Rooms[id]
	s.out.Rooms[id] = row
	if row.Value == nil {
		return
	}
	room := row.Value
	if room.JoinCode != "" {
		s.code(room.JoinCode)
	}
	for _, m := range room.Members {
		s.out.Claims[m.User] = s.in.Claims[m.User]
	}
}
func (s *selector) user(id string) {
	if id == "" {
		return
	}
	s.out.Claims[id] = s.in.Claims[id]
	claim := s.in.Claims[id].Value
	if claim == nil {
		return
	}
	s.room(claim.RoomID)
	if claim.TicketID != "" {
		s.ticket(id)
	}
}
func (s *selector) ticket(user string) {
	if !s.visit("ticket", user) {
		return
	}
	row := s.in.Tickets[user]
	s.out.Tickets[user] = row
	if row.Value == nil {
		return
	}
	s.out.Claims[user] = s.in.Claims[user]
	s.poolHead(storage.BindingID(row.Value.Binding), nil)
	s.reservation(row.Value.Reservation)
}
func (s *selector) reservation(id string) {
	if !s.visit("reservation", id) {
		return
	}
	row := s.in.Reservations[id]
	s.out.Reservations[id] = row
	if row.Value != nil {
		for _, user := range row.Value.Users {
			s.ticket(user)
		}
	}
}
func (s *selector) receipt(user, request string) {
	if user == "" || request == "" {
		return
	}
	key := storage.ReceiptKey{UserID: user, RequestID: request}
	s.out.Receipts[key] = s.in.Receipts[key]
}
func (s *selector) poolHead(id string, binding *api.Binding) {
	if !s.visit("pool", id) {
		return
	}
	row := s.in.Pools[id]
	if row.Value == nil && binding != nil {
		row.Value = &storage.MatchPool{Binding: *binding}
	}
	s.out.Pools[id] = row
}
func (s *selector) pool(id string, binding *api.Binding) {
	s.poolHead(id, binding)
	var users []string
	for user, row := range s.in.Tickets {
		if row.Value != nil && storage.BindingID(row.Value.Binding) == id && row.Value.Reservation == "" {
			users = append(users, user)
		}
	}
	sort.Slice(users, func(i, j int) bool {
		a, b := s.in.Tickets[users[i]].Value, s.in.Tickets[users[j]].Value
		if a.Entered.Equal(b.Entered) {
			return a.User < b.User
		}
		return a.Entered.Before(b.Entered)
	})
	if len(users) > s.q.Limit {
		users = users[:s.q.Limit]
	}
	for _, user := range users {
		s.ticket(user)
	}
	var reservations []string
	for rid, row := range s.in.Reservations {
		if row.Value == nil || s.q.At.Before(row.Value.Deadline) || len(row.Value.Users) == 0 {
			continue
		}
		ticket := s.in.Tickets[row.Value.Users[0]].Value
		if ticket != nil && storage.BindingID(ticket.Binding) == id {
			reservations = append(reservations, rid)
		}
	}
	sort.Slice(reservations, func(i, j int) bool {
		a, b := s.in.Reservations[reservations[i]].Value, s.in.Reservations[reservations[j]].Value
		if a.Deadline.Equal(b.Deadline) {
			return a.ID < b.ID
		}
		return a.Deadline.Before(b.Deadline)
	})
	if len(reservations) > s.q.Limit {
		reservations = reservations[:s.q.Limit]
	}
	for _, rid := range reservations {
		s.reservation(rid)
	}
}
func (s *selector) code(code string) {
	if !s.visit("code", code) {
		return
	}
	row := s.in.Codes[code]
	s.out.Codes[code] = row
	s.out.CodePools[strconv.Itoa(len(code))] = s.in.CodePools[strconv.Itoa(len(code))]
	if row.Value != nil {
		s.room(row.Value.RoomID)
	}
}
func (s *selector) issueCode(length int) {
	key := strconv.Itoa(length)
	row := s.in.CodePools[key]
	s.out.CodePools[key] = row
	if row.Value == nil {
		return
	}
	size := uint64(1)
	for range length {
		size *= 10
	}
	pool := row.Value
	if pool.Next < size {
		s.code(fmt.Sprintf("%0*d", length, (pool.Offset+pool.Step*pool.Next)%size))
		return
	}
	codes := []string{}
	for code, item := range s.in.Codes {
		if len(code) == length && item.Value != nil && item.Value.RoomID == "" && !s.q.At.Before(item.Value.ReusableAt) {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) > s.q.Limit {
		codes = codes[:s.q.Limit]
	}
	for _, code := range codes {
		s.code(code)
	}
}
func (s *selector) session(id string, summary bool) error {
	if !s.visit("session", id) {
		return nil
	}
	row := s.in.Sessions[id]
	if row.Value == nil {
		s.out.Sessions[id] = row
		return nil
	}
	value := *row.Value
	if summary {
		value = storage.Session{ID: value.ID, RoomID: value.RoomID, Binding: value.Binding, Members: value.Members, VerificationPolicy: value.VerificationPolicy, Revision: value.Revision, Status: value.Status, Result: value.Result}
		row.Hands = nil
		row.Segments = nil
		row.Ledger = nil
	} else if s.q.HeadOnly {
		value.History = nil
		value.Deals = nil
		value.ServiceEvents = nil
		value.Accounts = nil
		value.Blob = api.StateBlob{}
		row.Hands = nil
		row.Segments = nil
		row.Ledger = nil
	} else {
		from := s.q.HistoryFrom
		if s.q.HistorySessionID != "" && s.q.HistorySessionID != id {
			from = 0
		}
		if from > value.Revision {
			return storage.ErrCorrupt
		}
		row.HistoryFrom = from
		value.History = value.History[row.HistoryFrom:]
	}
	row.Value = &value
	s.out.Sessions[id] = row
	return nil
}
