package sqlstore

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strconv"

	"mahjong/internal/storage"
)

type writer struct {
	store         *Store
	tx            *sql.Tx
	ctx           context.Context
	at            int64
	affectedUsers map[string]bool
}

func (w *writer) exec(query string, args ...any) error {
	_, err := w.tx.ExecContext(w.ctx, w.store.bind(query), args...)
	return normalize(err)
}
func (w *writer) cas(query string, args ...any) error {
	result, err := w.tx.ExecContext(w.ctx, w.store.bind(query), args...)
	if err != nil {
		return normalize(err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return storage.ErrConflict
	}
	return nil
}
func sortChanges[T any](changes []storage.Change[T]) error {
	sort.Slice(changes, func(i, j int) bool { return changes[i].ID < changes[j].ID })
	for i, item := range changes {
		if item.ID == "" || i > 0 && item.ID == changes[i-1].ID {
			return storage.ErrInvalidMutation
		}
		if item.Expected >= math.MaxInt64 {
			return storage.ErrRevisionOverflow
		}
	}
	return nil
}
func (s *Store) Commit(ctx context.Context, change storage.Transaction) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	change, err = storage.OwnTransaction(change)
	if err != nil {
		return err
	}
	if err = sortChanges(change.Claims); err != nil {
		return err
	}
	if err = sortChanges(change.Pools); err != nil {
		return err
	}
	if err = sortChanges(change.Rooms); err != nil {
		return err
	}
	if err = sortChanges(change.Tickets); err != nil {
		return err
	}
	if err = sortChanges(change.Reservations); err != nil {
		return err
	}
	if err = sortChanges(change.Codes); err != nil {
		return err
	}
	if err = sortChanges(change.CodePools); err != nil {
		return err
	}
	sort.Slice(change.Sessions, func(i, j int) bool { return change.Sessions[i].ID < change.Sessions[j].ID })
	for i, item := range change.Sessions {
		if item.ID == "" || i > 0 && item.ID == change.Sessions[i-1].ID {
			return storage.ErrInvalidMutation
		}
		if item.Expected >= math.MaxInt64 {
			return storage.ErrRevisionOverflow
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return normalize(err)
	}
	defer func() { _ = tx.Rollback() }()
	w := writer{store: s, tx: tx, ctx: ctx, at: storage.Timestamp(change.At), affectedUsers: map[string]bool{}}
	// Claim revisions fence cross-room and queue operations before any dependent writes.
	for _, item := range change.Claims {
		w.affectedUsers[item.ID] = true
		if item.Expected == 0 {
			err = w.exec("INSERT INTO user_claims(user_id,revision,room_id,ticket_id) VALUES(?,1,NULL,NULL)", item.ID)
		} else {
			err = w.cas("UPDATE user_claims SET revision=revision+1 WHERE user_id=? AND revision=?", item.ID, item.Expected)
		}
		if err != nil {
			return err
		}
	}
	for _, item := range change.Pools {
		if item.Value == nil {
			return storage.ErrInvalidMutation
		}
		binding, err := jsonText(item.Value.Binding)
		if err != nil {
			return err
		}
		if item.Expected == 0 {
			err = w.exec("INSERT INTO match_pools(id,seat_count,revision,binding_json) VALUES(?,?,1,?)", item.ID, item.Value.Binding.Rules.SeatCount, binding)
		} else {
			err = w.cas("UPDATE match_pools SET revision=revision+1 WHERE id=? AND revision=? AND binding_json=?", item.ID, item.Expected, binding)
		}
		if err != nil {
			return err
		}
	}
	for _, item := range change.Rooms {
		if err = w.room(item); err != nil {
			return err
		}
	}
	for _, item := range change.Reservations {
		if item.Value == nil {
			continue
		}
		v := item.Value
		if item.Expected == 0 {
			err = w.exec("INSERT INTO match_reservations(id,pool_id,revision,deadline) VALUES(?,?,1,?)", item.ID, reservationPool(item.ID, change), v.Deadline.UnixNano())
		} else {
			err = w.cas("UPDATE match_reservations SET revision=revision+1,deadline=? WHERE id=? AND revision=?", v.Deadline.UnixNano(), item.ID, item.Expected)
		}
		if err != nil {
			return err
		}
	}
	for _, item := range change.Sessions {
		if err = w.session(item); err != nil {
			return err
		}
	}
	for _, item := range change.Tickets {
		if item.Value == nil {
			continue
		}
		if err = w.ticket(item, change); err != nil {
			return err
		}
	}
	for _, item := range change.Claims {
		var room, ticket any
		if item.Value != nil {
			room = optional(item.Value.RoomID)
			ticket = optional(item.Value.TicketID)
		}
		if err = w.exec("UPDATE user_claims SET room_id=?,ticket_id=? WHERE user_id=?", room, ticket, item.ID); err != nil {
			return err
		}
	}
	for _, item := range change.Codes {
		if err = w.code(item); err != nil {
			return err
		}
	}
	for _, item := range change.CodePools {
		if err = w.codePool(item); err != nil {
			return err
		}
	}
	for _, item := range change.Tickets {
		if item.Value != nil {
			continue
		}
		if err = w.cas("DELETE FROM match_tickets WHERE user_id=? AND revision=? AND id=?", item.ID, item.Expected, item.ExpectedIdentity); err != nil {
			return err
		}
	}
	for _, item := range change.Reservations {
		if item.Value != nil {
			continue
		}
		if err = w.cas("DELETE FROM match_reservations WHERE id=? AND revision=?", item.ID, item.Expected); err != nil {
			return err
		}
	}
	for _, item := range change.Receipts {
		response, err := jsonText(item.Value.Response)
		if err != nil {
			return err
		}
		if item.Key.UserID == "" || item.Key.RequestID == "" || item.Value.Hash == "" {
			return storage.ErrInvalidMutation
		}
		if err = w.exec("INSERT INTO command_receipts(user_id,request_id,request_hash,response_json,created_at) VALUES(?,?,?,?,?)", item.Key.UserID, item.Key.RequestID, item.Value.Hash, response, w.at); err != nil {
			return err
		}
	}
	r := reader{store: s, tx: tx, ctx: ctx, out: storage.NewState(), seen: map[string]bool{}}
	for user := range w.affectedUsers {
		if err = r.user(user); err != nil {
			return err
		}
	}
	for _, item := range change.Tickets {
		if item.Value != nil {
			if err = r.ticket(item.ID); err != nil {
				return err
			}
		}
	}
	for _, item := range change.Rooms {
		if err = r.room(item.ID); err != nil {
			return err
		}
		if item.Value != nil && item.Value.SessionID != "" {
			var owner string
			if err = r.one("SELECT room_id FROM sessions WHERE id=?", item.Value.SessionID).Scan(&owner); err != nil {
				return storage.ErrCorrupt
			}
			if owner != item.ID {
				return storage.ErrCorrupt
			}
		}
	}
	for _, item := range change.Codes {
		if err = r.code(item.ID); err != nil {
			return err
		}
	}
	if err = storage.ValidateContext(r.out); err != nil {
		return err
	}
	return normalize(tx.Commit())
}
func reservationPool(id string, change storage.Transaction) string {
	for _, ticket := range change.Tickets {
		if ticket.Value != nil && ticket.Value.Reservation == id {
			return storage.BindingID(ticket.Value.Binding)
		}
	}
	return ""
}
func (w *writer) room(item storage.Change[storage.Room]) error {
	r := reader{store: w.store, tx: w.tx, ctx: w.ctx}
	users, err := r.ids("SELECT user_id FROM room_members WHERE room_id=?", item.ID)
	if err != nil {
		return err
	}
	for _, user := range users {
		w.affectedUsers[user] = true
	}
	if item.Value != nil {
		for _, member := range item.Value.Members {
			w.affectedUsers[member.User] = true
		}
	}
	if item.Value == nil {
		if err := w.cas("UPDATE rooms SET revision=revision+1,status='closed',control_json='{}',current_session_id=NULL,continuation_deadline=NULL,updated_at=? WHERE id=? AND revision=?", w.at, item.ID, item.Expected); err != nil {
			return err
		}
		return w.exec("DELETE FROM room_members WHERE room_id=?", item.ID)
	}
	room := item.Value
	if room.ID != item.ID || room.Host == "" {
		return storage.ErrInvalidMutation
	}
	binding, err := jsonText(room.Binding)
	if err != nil {
		return err
	}
	control := storage.Room{SeatSwap: room.SeatSwap, Continuation: room.Continuation, PresenceSince: room.PresenceSince, Dissolution: room.Dissolution, Votes: room.Votes}
	encoded, err := jsonText(control)
	if err != nil {
		return err
	}
	var deadline any
	if room.Continuation != nil {
		deadline = room.Continuation.Deadline.UnixNano()
	}
	if item.Expected == 0 {
		err = w.exec("INSERT INTO rooms(id,revision,host_user_id,kind,status,current_session_id,binding_json,verification_policy,control_json,created_at,continuation_deadline,updated_at) VALUES(?,1,?,?,?,?,?,?,?,?,?,?)", item.ID, room.Host, room.Kind, room.Status, optional(room.SessionID), binding, room.VerificationPolicy, encoded, w.at, deadline, w.at)
	} else {
		err = w.cas("UPDATE rooms SET revision=revision+1,host_user_id=?,kind=?,status=?,current_session_id=?,binding_json=?,verification_policy=?,control_json=?,continuation_deadline=?,updated_at=? WHERE id=? AND revision=?", room.Host, room.Kind, room.Status, optional(room.SessionID), binding, room.VerificationPolicy, encoded, deadline, w.at, item.ID, item.Expected)
	}
	if err != nil {
		return err
	}
	if err = w.exec("DELETE FROM room_members WHERE room_id=?", item.ID); err != nil {
		return err
	}
	for i, member := range room.Members {
		if err = w.member("room_members", "room_id", item.ID, i, member); err != nil {
			return err
		}
	}
	return nil
}
func (w *writer) member(table, column, id string, position int, value storage.Member) error {
	return w.exec("INSERT INTO "+table+"("+column+",user_id,position,seat_id,display_name,bot_strategy,ready) VALUES(?,?,?,?,?,?,?)", id, value.User, position, value.Seat, optional(value.Name), optional(value.Bot), flag(value.Ready))
}
func flag(value bool) int {
	if value {
		return 1
	}
	return 0
}
func (w *writer) ticket(item storage.Change[storage.Ticket], change storage.Transaction) error {
	value := item.Value
	if value.User != item.ID || value.ID == "" {
		return storage.ErrInvalidMutation
	}
	var position any
	if value.Reservation != "" {
		users := []string(nil)
		for _, reservation := range change.Reservations {
			if reservation.ID == value.Reservation && reservation.Value != nil {
				users = reservation.Value.Users
			}
		}
		if users == nil {
			rows, err := w.tx.QueryContext(w.ctx, w.store.bind("SELECT user_id FROM match_tickets WHERE reservation_id=? ORDER BY reservation_position"), value.Reservation)
			if err != nil {
				return err
			}
			for rows.Next() {
				var user string
				if err = rows.Scan(&user); err != nil {
					_ = rows.Close()
					return err
				}
				users = append(users, user)
			}
			err = rows.Err()
			_ = rows.Close()
			if err != nil {
				return err
			}
		}
		for i, user := range users {
			if user == value.User {
				position = i
				break
			}
		}
		if position == nil {
			return storage.ErrCorrupt
		}
	}
	pool := storage.BindingID(value.Binding)
	if item.Expected == 0 {
		return w.exec("INSERT INTO match_tickets(id,user_id,pool_id,revision,entered_at,reservation_id,reservation_position,confirmed) VALUES(?,?,?,1,?,?,?,?)", value.ID, value.User, pool, value.Entered.UnixNano(), optional(value.Reservation), position, flag(value.Confirmed))
	}
	return w.cas("UPDATE match_tickets SET revision=revision+1,entered_at=?,reservation_id=?,reservation_position=?,confirmed=? WHERE user_id=? AND id=? AND revision=? AND pool_id=?", value.Entered.UnixNano(), optional(value.Reservation), position, flag(value.Confirmed), item.ID, item.ExpectedIdentity, item.Expected, pool)
}
func (w *writer) code(item storage.Change[storage.RoomCode]) error {
	value := item.Value
	if value == nil {
		return storage.ErrInvalidMutation
	}
	if item.Expected == 0 {
		return w.exec("INSERT INTO room_codes(code,revision,room_id,released_at,reusable_at) VALUES(?,1,?,?,?)", item.ID, optional(value.RoomID), nanos(value.ReleasedAt), nanos(value.ReusableAt))
	}
	return w.cas("UPDATE room_codes SET revision=revision+1,room_id=?,released_at=?,reusable_at=? WHERE code=? AND revision=?", optional(value.RoomID), nanos(value.ReleasedAt), nanos(value.ReusableAt), item.ID, item.Expected)
}
func (w *writer) codePool(item storage.Change[storage.RoomCodePool]) error {
	value := item.Value
	if value == nil {
		return storage.ErrInvalidMutation
	}
	length, err := strconv.Atoi(item.ID)
	if err != nil {
		return storage.ErrInvalidMutation
	}
	if item.Expected == 0 {
		return w.exec("INSERT INTO room_code_pools(code_length,revision,next_index,permutation_offset,permutation_step) VALUES(?,1,?,?,?)", length, value.Next, value.Offset, value.Step)
	}
	return w.cas("UPDATE room_code_pools SET revision=revision+1,next_index=?,permutation_offset=?,permutation_step=? WHERE code_length=? AND revision=?", value.Next, value.Offset, value.Step, length, item.Expected)
}
