package memory

import (
	"maps"
	"math"
	"reflect"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
)

func rows[T any](base map[string]storage.Row[T], changes []storage.Change[T], retain bool) (map[string]storage.Row[T], error) {
	out := maps.Clone(base)
	seen := map[string]bool{}
	for _, change := range changes {
		if change.ID == "" || seen[change.ID] {
			return nil, storage.ErrInvalidMutation
		}
		seen[change.ID] = true
		if change.Expected >= math.MaxInt64 {
			return nil, storage.ErrRevisionOverflow
		}
		if base[change.ID].Revision != change.Expected {
			return nil, storage.ErrConflict
		}
		if change.Value == nil && !retain {
			delete(out, change.ID)
		} else {
			out[change.ID] = storage.Row[T]{Revision: change.Expected + 1, Value: change.Value}
		}
	}
	return out, nil
}
func apply(base *storage.State, tx storage.Transaction) (*storage.State, error) {
	next := *base
	var err error
	next.Rooms, err = rows(base.Rooms, tx.Rooms, true)
	if err != nil {
		return nil, err
	}
	for _, change := range tx.Rooms {
		if change.Value != nil && change.Value.Status == "closed" {
			row := next.Rooms[change.ID]
			row.Value = nil
			next.Rooms[change.ID] = row
		}
	}
	for _, change := range tx.Tickets {
		if change.Expected > 0 {
			old := base.Tickets[change.ID].Value
			if old == nil || old.ID != change.ExpectedIdentity {
				return nil, storage.ErrConflict
			}
		}
	}
	next.Tickets, err = rows(base.Tickets, tx.Tickets, false)
	if err != nil {
		return nil, err
	}
	next.Reservations, err = rows(base.Reservations, tx.Reservations, false)
	if err != nil {
		return nil, err
	}
	next.Claims, err = rows(base.Claims, tx.Claims, true)
	if err != nil {
		return nil, err
	}
	for _, change := range tx.Claims {
		if change.Value == nil {
			row := next.Claims[change.ID]
			row.Value = &storage.Claim{}
			next.Claims[change.ID] = row
		}
	}
	next.Codes, err = rows(base.Codes, tx.Codes, true)
	if err != nil {
		return nil, err
	}
	next.CodePools, err = rows(base.CodePools, tx.CodePools, true)
	if err != nil {
		return nil, err
	}
	next.Pools, err = rows(base.Pools, tx.Pools, true)
	if err != nil {
		return nil, err
	}
	next.Receipts = maps.Clone(base.Receipts)
	for _, change := range tx.Receipts {
		if change.Key.UserID == "" || change.Key.RequestID == "" || change.Value.Hash == "" {
			return nil, storage.ErrInvalidMutation
		}
		if next.Receipts[change.Key].Revision > 0 {
			return nil, storage.ErrConflict
		}
		value := change.Value
		next.Receipts[change.Key] = storage.Row[storage.Receipt]{Revision: 1, Value: &value}
	}
	next.Sessions = maps.Clone(base.Sessions)
	seen := map[string]bool{}
	for _, change := range tx.Sessions {
		if change.ID == "" || seen[change.ID] {
			return nil, storage.ErrInvalidMutation
		}
		seen[change.ID] = true
		if change.Expected >= math.MaxInt64 {
			return nil, storage.ErrRevisionOverflow
		}
		old := base.Sessions[change.ID]
		if old.Revision != change.Expected || old.TotalSteps != change.ExpectedStep || old.TotalServices != change.ExpectedServices || old.TotalDeals != change.ExpectedDeals {
			return nil, storage.ErrConflict
		}
		value := change.Head
		if value.ID != change.ID || value.Revision != change.ExpectedStep+uint64(len(change.Commits)) || len(value.History) > 0 || len(value.ServiceEvents) > 0 || len(value.Deals) > 0 {
			return nil, storage.ErrInvalidMutation
		}
		if next.Rooms[value.RoomID].Revision == 0 {
			return nil, storage.ErrCorrupt
		}
		history := []storage.Commit(nil)
		services := []storage.ServiceEvent(nil)
		deals := value.Deals
		accounts := map[string]api.Account{}
		if old.Value != nil {
			a, b := old.Value, &value
			if a.RoomID != b.RoomID || a.VerificationPolicy != b.VerificationPolicy || !storage.SameJSON(a.Binding, b.Binding) || !storage.SameJSON(a.Start, b.Start) || !storage.SameJSON(a.Members, b.Members) {
				return nil, storage.ErrCorrupt
			}
			history = a.History
			services = a.ServiceEvents
			deals = a.Deals
			accounts = maps.Clone(a.Accounts)
		}
		initial := maps.Clone(old.InitialAccounts)
		if initial == nil {
			initial = map[string]api.Account{}
		}
		ledger := append([]storage.LedgerRecord(nil), old.Ledger...)
		for i, record := range change.Commits {
			step := change.ExpectedStep + uint64(i+1)
			if step > 1 && len(record.InitialAccounts) > 0 {
				return nil, storage.ErrCorrupt
			}
			if err = storage.ApplyAccounts(accounts, record); err != nil {
				return nil, err
			}
			for _, account := range record.InitialAccounts {
				initial[account.ID] = account
			}
			for j, batch := range record.Ledger {
				for _, oldBatch := range ledger {
					if oldBatch.Batch.ID == batch.ID {
						return nil, storage.ErrConflict
					}
				}
				ledger = append(ledger, storage.LedgerRecord{Step: step, Position: j, Batch: batch})
			}
		}
		if !reflect.DeepEqual(accounts, value.Accounts) {
			return nil, storage.ErrCorrupt
		}
		hands, err := storage.AdvanceHands(old.Hands, change.Commits, change.ExpectedStep)
		if err != nil {
			return nil, err
		}
		for _, event := range change.Services {
			if event.Revision > value.Revision {
				return nil, storage.ErrCorrupt
			}
		}
		for _, material := range change.Deals {
			c := material.Commitment.Context
			if c.SessionID != value.ID {
				return nil, storage.ErrCorrupt
			}
			for _, previous := range deals {
				p := previous.Commitment.Context
				if c.HandID == p.HandID || c.RequestID == p.RequestID {
					return nil, storage.ErrConflict
				}
			}
			deals = append(deals, material)
		}
		segments := append([]storage.AuditSegment(nil), old.Segments...)
		for _, segment := range change.Segments {
			lastTo := uint64(0)
			lastDigest := ""
			if len(segments) > 0 {
				last := segments[len(segments)-1]
				lastTo = last.ToStep
				lastDigest = last.RecordDigest
			}
			if segment.Number != uint64(len(segments)+1) || segment.FromStep != lastTo+1 || segment.ToStep <= change.ExpectedStep || segment.ToStep > value.Revision || lastDigest != "" && segment.PreviousDigest != lastDigest {
				return nil, storage.ErrCorrupt
			}
			matched := false
			for _, hand := range hands {
				if hand.ID == segment.HandID && hand.StartStep == segment.HandStartStep && hand.EndStep == segment.ToStep {
					matched = true
				}
			}
			if !matched || segment.StateDigest != change.Commits[segment.ToStep-change.ExpectedStep-1].Digest {
				return nil, storage.ErrCorrupt
			}
			segments = append(segments, segment)
		}
		value.StoredRecordDigest = change.RecordDigest
		value.History = append(history, change.Commits...)
		value.ServiceEvents = append(services, change.Services...)
		value.Deals = deals
		value.Accounts = accounts
		next.Sessions[change.ID] = storage.SessionRow{Revision: change.Expected + 1, WakeAt: change.NextWakeAt, Value: &value, TotalSteps: value.Revision, TotalServices: uint64(len(value.ServiceEvents)), TotalDeals: uint64(len(value.Deals)), Ledger: ledger, Hands: hands, Segments: segments, InitialAccounts: initial}
	}
	if err = validate(&next); err != nil {
		return nil, err
	}
	return &next, nil
}
func validate(state *storage.State) error {
	ticketIDs := map[string]bool{}
	codes := map[string]bool{}
	for id, row := range state.Rooms {
		room := row.Value
		if room == nil {
			continue
		}
		if room.ID != id || room.Status != "waiting" && room.Status != "running" || room.Kind != "friend" && room.Kind != "match" {
			return storage.ErrInvalidMutation
		}
		users, seats := map[string]bool{}, map[api.SeatID]bool{}
		for _, m := range room.Members {
			if m.User == "" || users[m.User] || seats[m.Seat] {
				return storage.ErrConflict
			}
			users[m.User] = true
			seats[m.Seat] = true
			claim := state.Claims[m.User].Value
			if claim == nil || claim.RoomID != id || claim.TicketID != "" {
				return storage.ErrCorrupt
			}
		}
		if room.SessionID != "" {
			session := state.Sessions[room.SessionID].Value
			if session == nil || session.RoomID != id {
				return storage.ErrCorrupt
			}
		}
		if room.Kind == "friend" {
			code := state.Codes[room.JoinCode].Value
			if code == nil || code.RoomID != id {
				return storage.ErrCorrupt
			}
		}
		if room.Kind == "match" && room.JoinCode != "" {
			return storage.ErrCorrupt
		}
	}
	for user, row := range state.Tickets {
		t := row.Value
		if t == nil || t.User != user || ticketIDs[t.ID] {
			return storage.ErrConflict
		}
		ticketIDs[t.ID] = true
		pool := state.Pools[storage.BindingID(t.Binding)].Value
		if pool == nil || !storage.SameJSON(pool.Binding, t.Binding) {
			return storage.ErrCorrupt
		}
		claim := state.Claims[user].Value
		if claim == nil || claim.TicketID != t.ID || claim.RoomID != "" {
			return storage.ErrCorrupt
		}
		if t.Reservation != "" {
			res := state.Reservations[t.Reservation].Value
			if res == nil {
				return storage.ErrCorrupt
			}
			found := false
			for _, u := range res.Users {
				if u == user {
					found = true
				}
			}
			if !found {
				return storage.ErrCorrupt
			}
		} else if t.Confirmed {
			return storage.ErrCorrupt
		}
	}
	for user, row := range state.Claims {
		if row.Value == nil {
			continue
		}
		claim := row.Value
		if claim.RoomID != "" {
			if claim.TicketID != "" {
				return storage.ErrCorrupt
			}
			room := state.Rooms[claim.RoomID].Value
			if room == nil {
				return storage.ErrCorrupt
			}
			found := false
			for _, m := range room.Members {
				if m.User == user {
					found = true
				}
			}
			if !found {
				return storage.ErrCorrupt
			}
		}
		if claim.TicketID != "" {
			ticket := state.Tickets[user].Value
			if ticket == nil || ticket.ID != claim.TicketID {
				return storage.ErrCorrupt
			}
		}
	}
	for id, row := range state.Reservations {
		res := row.Value
		if res == nil || res.ID != id || len(res.Users) == 0 {
			return storage.ErrCorrupt
		}
		pool := ""
		users := map[string]bool{}
		for _, user := range res.Users {
			ticket := state.Tickets[user].Value
			if users[user] || ticket == nil || ticket.Reservation != id {
				return storage.ErrCorrupt
			}
			users[user] = true
			p := storage.BindingID(ticket.Binding)
			if pool != "" && pool != p {
				return storage.ErrCorrupt
			}
			pool = p
		}
	}
	for code, row := range state.Codes {
		value := row.Value
		if value == nil || len(code) < 5 || len(code) > 8 {
			return storage.ErrInvalidMutation
		}
		for _, digit := range code {
			if digit < '0' || digit > '9' {
				return storage.ErrInvalidMutation
			}
		}
		if state.CodePools[strconvLength(code)].Value == nil {
			return storage.ErrCorrupt
		}
		if value.RoomID != "" {
			if codes[value.RoomID] {
				return storage.ErrConflict
			}
			codes[value.RoomID] = true
			room := state.Rooms[value.RoomID].Value
			if room == nil || room.Kind != "friend" || room.JoinCode != code {
				return storage.ErrCorrupt
			}
		} else if value.ReleasedAt.IsZero() || value.ReusableAt.Before(value.ReleasedAt) {
			return storage.ErrCorrupt
		}
	}
	return nil
}
func strconvLength(code string) string {
	switch len(code) {
	case 5:
		return "5"
	case 6:
		return "6"
	case 7:
		return "7"
	case 8:
		return "8"
	}
	return ""
}
