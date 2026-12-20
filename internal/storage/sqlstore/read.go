package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
)

type reader struct {
	store *Store
	tx    *sql.Tx
	ctx   context.Context
	out   *storage.State
	seen  map[string]bool
	q     storage.Query
}

func decode(data string, value any) error {
	if json.Unmarshal([]byte(data), value) != nil {
		return storage.ErrCorrupt
	}
	return nil
}
func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func jsonText(value any) (string, error) { b, err := json.Marshal(value); return string(b), err }
func nanos(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().UnixNano()
}
func fromNanos(t sql.NullInt64) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return time.Unix(0, t.Int64).UTC()
}
func (r *reader) rows(query string, args ...any) (*sql.Rows, error) {
	return r.tx.QueryContext(r.ctx, r.store.bind(query), args...)
}
func (r *reader) one(query string, args ...any) *sql.Row {
	return r.tx.QueryRowContext(r.ctx, r.store.bind(query), args...)
}
func (r *reader) ids(query string, args ...any) ([]string, error) {
	rows, err := r.rows(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
func (r *reader) visit(kind, id string) bool {
	key := kind + ":" + id
	if id == "" || r.seen[key] {
		return false
	}
	r.seen[key] = true
	return true
}
func (s *Store) Read(ctx context.Context, q storage.Query) (out *storage.State, err error) {
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	options := &sql.TxOptions{ReadOnly: true}
	if s.Postgres {
		options.Isolation = sql.LevelRepeatableRead
	}
	tx, err := s.DB.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if q.Limit == 0 {
		q.Limit = 256
	}
	if q.Limit < 0 || q.Limit > 4096 {
		return nil, storage.ErrInvalidMutation
	}
	r := reader{store: s, tx: tx, ctx: ctx, out: storage.NewState(), seen: map[string]bool{}, q: q}
	if err = r.selectContext(); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return r.out, nil
}
func (r *reader) selectContext() error {
	q := r.q
	switch q.Scope {
	case storage.ReceiptScope:
		return r.receipt(q.UserID, q.RequestID)
	case storage.UserScope:
		if err := r.user(q.UserID); err != nil {
			return err
		}
	case storage.CommandScope:
		if err := r.user(q.UserID); err != nil {
			return err
		}
		if err := r.receipt(q.UserID, q.RequestID); err != nil {
			return err
		}
		if err := r.room(q.RoomID); err != nil {
			return err
		}
		if err := r.code(q.JoinCode); err != nil {
			return err
		}
		if q.PoolID != "" {
			if err := r.pool(q.PoolID, q.PoolBinding); err != nil {
				return err
			}
		}
		if q.CodeLength > 0 {
			if err := r.issueCode(q.CodeLength); err != nil {
				return err
			}
		}
	case storage.RoomScope:
		if err := r.room(q.RoomID); err != nil {
			return err
		}
	case storage.CodeScope:
		if err := r.code(q.JoinCode); err != nil {
			return err
		}
	case storage.PoolScope:
		return r.pool(q.PoolID, q.PoolBinding)
	case storage.SessionScope:
		return r.session(q.SessionID)
	case storage.RecordsScope:
		ids, err := r.ids("SELECT s.id FROM sessions s JOIN session_members m ON m.session_id=s.id WHERE m.user_id=? AND s.id>? ORDER BY s.id LIMIT ?", q.UserID, q.After, q.Limit+1)
		if err != nil {
			return err
		}
		if len(ids) > q.Limit {
			r.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			if err = r.sessionSummary(id); err != nil {
				return err
			}
		}
		return nil
	case storage.ScheduleScope:
		query := "SELECT id FROM rooms WHERE status<>'closed' AND id>?"
		args := []any{q.After}
		if !q.IncludeIdle {
			query += " AND (continuation_deadline<=? OR current_session_id IN(SELECT session_id FROM session_states WHERE entropy_pending=1 OR next_wakeup_at<=?))"
			args = append(args, q.At.UnixNano(), q.At.UnixNano())
		}
		query += " ORDER BY id LIMIT ?"
		args = append(args, q.Limit+1)
		ids, err := r.ids(query, args...)
		if err != nil {
			return err
		}
		if len(ids) > q.Limit {
			r.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			if err = r.room(id); err != nil {
				return err
			}
		}
		pools, err := r.ids("SELECT id FROM match_pools WHERE EXISTS(SELECT 1 FROM match_reservations WHERE pool_id=match_pools.id AND deadline<=?) OR (SELECT COUNT(*) FROM match_tickets WHERE pool_id=match_pools.id AND reservation_id IS NULL)>=seat_count ORDER BY id", q.At.UnixNano())
		if err != nil {
			return err
		}
		for _, id := range pools {
			if err = r.poolHead(id, nil); err != nil {
				return err
			}
		}
		return nil
	case storage.RecoveryScope:
		ids, err := r.ids("SELECT id FROM rooms WHERE status<>'closed' ORDER BY id")
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err = r.room(id); err != nil {
				return err
			}
		}
		ids, err = r.ids("SELECT user_id FROM match_tickets ORDER BY user_id")
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err = r.ticket(id); err != nil {
				return err
			}
		}
		ids, err = r.ids("SELECT code FROM room_codes ORDER BY code")
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err = r.code(id); err != nil {
				return err
			}
		}
		for n := 5; n <= 8; n++ {
			if err = r.codePool(n); err != nil {
				return err
			}
		}
		ids, err = r.ids("SELECT id FROM match_pools ORDER BY id")
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err = r.poolHead(id, nil); err != nil {
				return err
			}
		}
		ids, err = r.ids("SELECT id FROM sessions WHERE id>? ORDER BY id LIMIT ?", q.After, q.Limit+1)
		if err != nil {
			return err
		}
		if len(ids) > q.Limit {
			r.out.Next = ids[q.Limit-1]
			ids = ids[:q.Limit]
		}
		for _, id := range ids {
			if err = r.session(id); err != nil {
				return err
			}
		}
		r.out.Complete = r.out.Next == "" && q.After == ""
		return nil
	case storage.UsageScope:
		return r.usage()
	default:
		return storage.ErrInvalidMutation
	}
	if q.RoomID != "" {
		room := r.out.Rooms[q.RoomID].Value
		if room != nil && room.SessionID != "" {
			return r.session(room.SessionID)
		}
	}
	return nil
}
func (r *reader) room(id string) error {
	if !r.visit("room", id) {
		return nil
	}
	var room storage.Room
	var revision uint64
	var binding, control string
	var sid sql.NullString
	err := r.one("SELECT revision,host_user_id,kind,status,current_session_id,binding_json,verification_policy,control_json FROM rooms WHERE id=?", id).Scan(&revision, &room.Host, &room.Kind, &room.Status, &sid, &binding, &room.VerificationPolicy, &control)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Rooms[id] = storage.Row[storage.Room]{}
		return nil
	}
	if err != nil {
		return err
	}
	if room.Status == "closed" {
		r.out.Rooms[id] = storage.Row[storage.Room]{Revision: revision}
		return nil
	}
	if err = decode(binding, &room.Binding); err != nil {
		return err
	}
	var c storage.Room
	if err = decode(control, &c); err != nil {
		return err
	}
	room.ID = id
	room.SessionID = sid.String
	room.SeatSwap = c.SeatSwap
	room.Continuation = c.Continuation
	room.PresenceSince = c.PresenceSince
	room.Dissolution = c.Dissolution
	room.Votes = c.Votes
	members, err := r.members("room_members", "room_id", id)
	if err != nil {
		return err
	}
	room.Members = members
	r.out.Rooms[id] = storage.Row[storage.Room]{Revision: revision, Value: &room}
	codes, err := r.ids("SELECT code FROM room_codes WHERE room_id=?", id)
	if err != nil {
		return err
	}
	if len(codes) > 1 {
		return storage.ErrCorrupt
	}
	for _, code := range codes {
		room.JoinCode = code
		if err = r.code(code); err != nil {
			return err
		}
	}
	for _, m := range members {
		if err = r.claim(m.User); err != nil {
			return err
		}
	}
	return nil
}
func (r *reader) members(table, column, id string) ([]storage.Member, error) {
	fields := "user_id,seat_id,display_name,bot_strategy,ready"
	rows, err := r.rows("SELECT "+fields+" FROM "+table+" WHERE "+column+"=? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var members []storage.Member
	for rows.Next() {
		var m storage.Member
		var name, bot sql.NullString
		args := []any{&m.User, &m.Seat, &name, &bot, &m.Ready}
		if err = rows.Scan(args...); err != nil {
			return nil, err
		}
		m.Name = name.String
		m.Bot = bot.String
		members = append(members, m)
	}
	return members, rows.Err()
}
func (r *reader) claim(user string) error {
	if !r.visit("claim", user) {
		return nil
	}
	var row storage.Row[storage.Claim]
	var room, ticket sql.NullString
	err := r.one("SELECT revision,room_id,ticket_id FROM user_claims WHERE user_id=?", user).Scan(&row.Revision, &room, &ticket)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Claims[user] = row
		return nil
	}
	if err != nil {
		return err
	}
	row.Value = &storage.Claim{RoomID: room.String, TicketID: ticket.String}
	r.out.Claims[user] = row
	return nil
}
func (r *reader) user(user string) error {
	if user == "" {
		return nil
	}
	if err := r.claim(user); err != nil {
		return err
	}
	claim := r.out.Claims[user].Value
	if claim == nil {
		return nil
	}
	if claim.RoomID != "" {
		return r.room(claim.RoomID)
	}
	if claim.TicketID != "" {
		return r.ticket(user)
	}
	return nil
}
func (r *reader) receipt(user, request string) error {
	if user == "" || request == "" {
		return nil
	}
	key := storage.ReceiptKey{UserID: user, RequestID: request}
	var value storage.Receipt
	var response string
	err := r.one("SELECT request_hash,response_json FROM command_receipts WHERE user_id=? AND request_id=?", user, request).Scan(&value.Hash, &response)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Receipts[key] = storage.Row[storage.Receipt]{}
		return nil
	}
	if err != nil {
		return err
	}
	if err = decode(response, &value.Response); err != nil {
		return err
	}
	r.out.Receipts[key] = storage.Row[storage.Receipt]{Revision: 1, Value: &value}
	return nil
}
func (r *reader) ticket(user string) error {
	if !r.visit("ticket", user) {
		return nil
	}
	var t storage.Ticket
	var rev uint64
	var pool string
	var entered int64
	var res sql.NullString
	err := r.one("SELECT id,pool_id,revision,entered_at,reservation_id,confirmed FROM match_tickets WHERE user_id=?", user).Scan(&t.ID, &pool, &rev, &entered, &res, &t.Confirmed)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Tickets[user] = storage.Row[storage.Ticket]{}
		return nil
	}
	if err != nil {
		return err
	}
	t.User = user
	t.Entered = time.Unix(0, entered).UTC()
	t.Reservation = res.String
	if err = r.poolHead(pool, nil); err != nil {
		return err
	}
	t.Binding = r.out.Pools[pool].Value.Binding
	r.out.Tickets[user] = storage.Row[storage.Ticket]{Revision: rev, Value: &t}
	if err = r.claim(user); err != nil {
		return err
	}
	return r.reservation(t.Reservation)
}
func (r *reader) reservation(id string) error {
	if !r.visit("reservation", id) {
		return nil
	}
	var value storage.Reservation
	var revision uint64
	var deadline int64
	err := r.one("SELECT revision,deadline FROM match_reservations WHERE id=?", id).Scan(&revision, &deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrCorrupt
	}
	if err != nil {
		return err
	}
	value.ID = id
	value.Deadline = time.Unix(0, deadline).UTC()
	users, err := r.ids("SELECT user_id FROM match_tickets WHERE reservation_id=? ORDER BY reservation_position", id)
	if err != nil {
		return err
	}
	value.Users = users
	r.out.Reservations[id] = storage.Row[storage.Reservation]{Revision: revision, Value: &value}
	for _, user := range users {
		if err = r.ticket(user); err != nil {
			return err
		}
	}
	return nil
}
func (r *reader) poolHead(id string, binding *api.Binding) error {
	if !r.visit("pool", id) {
		return nil
	}
	var revision uint64
	var data string
	err := r.one("SELECT revision,binding_json FROM match_pools WHERE id=?", id).Scan(&revision, &data)
	if errors.Is(err, sql.ErrNoRows) {
		row := storage.Row[storage.MatchPool]{}
		if binding != nil {
			row.Value = &storage.MatchPool{Binding: *binding}
		}
		r.out.Pools[id] = row
		return nil
	}
	if err != nil {
		return err
	}
	var value storage.MatchPool
	if err = decode(data, &value.Binding); err != nil {
		return err
	}
	r.out.Pools[id] = storage.Row[storage.MatchPool]{Revision: revision, Value: &value}
	return nil
}
func (r *reader) pool(id string, binding *api.Binding) error {
	if id == "" {
		return storage.ErrInvalidMutation
	}
	if err := r.poolHead(id, binding); err != nil {
		return err
	}
	users, err := r.ids("SELECT user_id FROM match_tickets WHERE pool_id=? AND reservation_id IS NULL ORDER BY entered_at,user_id LIMIT ?", id, r.q.Limit)
	if err != nil {
		return err
	}
	for _, user := range users {
		if err = r.ticket(user); err != nil {
			return err
		}
	}
	reservations, err := r.ids("SELECT id FROM match_reservations WHERE pool_id=? AND deadline<=? ORDER BY deadline,id LIMIT ?", id, r.q.At.UnixNano(), r.q.Limit)
	if err != nil {
		return err
	}
	for _, reservation := range reservations {
		if err = r.reservation(reservation); err != nil {
			return err
		}
	}
	return nil
}
func (r *reader) codePool(length int) error {
	id := strconv.Itoa(length)
	if !r.visit("code_pool", id) {
		return nil
	}
	var row storage.Row[storage.RoomCodePool]
	var value storage.RoomCodePool
	err := r.one("SELECT revision,next_index,permutation_offset,permutation_step FROM room_code_pools WHERE code_length=?", length).Scan(&row.Revision, &value.Next, &value.Offset, &value.Step)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.CodePools[id] = row
		return nil
	}
	if err != nil {
		return err
	}
	row.Value = &value
	r.out.CodePools[id] = row
	return nil
}
func (r *reader) code(code string) error {
	if !r.visit("code", code) {
		return nil
	}
	var row storage.Row[storage.RoomCode]
	var value storage.RoomCode
	var rid sql.NullString
	var released, reusable sql.NullInt64
	err := r.one("SELECT revision,room_id,released_at,reusable_at FROM room_codes WHERE code=?", code).Scan(&row.Revision, &rid, &released, &reusable)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Codes[code] = row
		return nil
	}
	if err != nil {
		return err
	}
	value.RoomID = rid.String
	value.ReleasedAt = fromNanos(released)
	value.ReusableAt = fromNanos(reusable)
	row.Value = &value
	r.out.Codes[code] = row
	if err = r.codePool(len(code)); err != nil {
		return err
	}
	return r.room(value.RoomID)
}
func (r *reader) issueCode(length int) error {
	if err := r.codePool(length); err != nil {
		return err
	}
	pool := r.out.CodePools[strconv.Itoa(length)].Value
	if pool == nil {
		return nil
	}
	size := uint64(1)
	for range length {
		size *= 10
	}
	if pool.Next < size {
		return r.code(fmt.Sprintf("%0*d", length, (pool.Offset+pool.Step*pool.Next)%size))
	}
	codes, err := r.ids("SELECT code FROM room_codes WHERE room_id IS NULL AND length(code)=? AND reusable_at<=? ORDER BY code LIMIT ?", length, r.q.At.UnixNano(), r.q.Limit)
	if err != nil {
		return err
	}
	for _, code := range codes {
		if err = r.code(code); err != nil {
			return err
		}
	}
	return nil
}
func (r *reader) usage() error {
	for length := 5; length <= 8; length++ {
		if err := r.codePool(length); err != nil {
			return err
		}
		var total, active, cooling int64
		if err := r.one("SELECT COUNT(*),COALESCE(SUM(CASE WHEN room_id IS NOT NULL THEN 1 ELSE 0 END),0),COALESCE(SUM(CASE WHEN room_id IS NULL AND reusable_at>? THEN 1 ELSE 0 END),0) FROM room_codes WHERE length(code)=?", r.q.At.UnixNano(), length).Scan(&total, &active, &cooling); err != nil {
			return err
		}
		size := int64(1)
		for range length {
			size *= 10
		}
		next := int64(0)
		if pool := r.out.CodePools[strconv.Itoa(length)].Value; pool != nil {
			next = int64(pool.Next)
		}
		if total != next {
			return storage.ErrCorrupt
		}
		r.out.Usage = append(r.out.Usage, storage.CodeUsage{Length: length, Fresh: size - next, Active: active, Cooling: cooling, Reusable: total - active - cooling})
	}
	return nil
}
