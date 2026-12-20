package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"mahjong/internal/storage"

	api "mahjong/pkg/engineapi"
)

type Host struct {
	roomSessions    sync.Map
	lastSweep       atomic.Int64
	botDelay        time.Duration
	codeRetries     [4]atomic.Int64
	roomCodes       RoomCodeConfig
	botSlots        chan struct{}
	botPolicies     map[string]BotPolicy
	botLocks        keyLocks
	checkpointKey   []byte
	presence        presenceTracker
	audits          sync.Map
	auditCandidates sync.Map
	auditLocks      keyLocks
	locks           keyLocks
	store           storage.Store
	engines         map[string]api.Engine
	now             func() time.Time
}

func New(store storage.Store, engines ...api.Engine) (*Host, error) {
	registry, err := NewRegistry(engines)
	if err != nil {
		return nil, err
	}
	return NewWithRegistry(context.Background(), store, registry)
}
func (h *Host) engine(b api.Binding) (api.Engine, error) {
	if e := h.engines[b.Descriptor.EngineID]; e != nil && fingerprint(e.Describe()) == fingerprint(b.Descriptor) {
		return e, nil
	}
	return nil, fail("VERSION_UNSUPPORTED")
}
func (h *Host) binding(engine string, config json.RawMessage) (b api.Binding, err error) {
	defer func() {
		if recover() != nil {
			err = fail("ENGINE_INVARIANT_BROKEN")
		}
	}()
	e := h.engines[engine]
	if e == nil {
		return b, fail("VERSION_UNSUPPORTED")
	}
	spec, err := e.Normalize(config)
	if err != nil {
		return b, err
	}
	desc := e.Describe()
	if desc.DealProtocol != api.DealProtocol {
		return b, fail("VERSION_UNSUPPORTED")
	}
	if spec.SeatCount < desc.MinSeats || spec.SeatCount > desc.MaxSeats || spec.RulesetID == "" || spec.RulesetVersion == "" || spec.MatchKey == "" || !json.Valid(spec.Config) || spec.ConfigHash != digest(spec.Config) {
		return b, fail("ENGINE_INVARIANT_BROKEN")
	}
	return api.Binding{Descriptor: desc, Rules: spec}, nil
}
func occupied(d *Data, user string) bool {
	if d.Tickets[user] != nil {
		return true
	}
	for _, r := range d.Rooms {
		for _, m := range r.Members {
			if m.User == user {
				return true
			}
		}
	}
	return false
}
func member(r *Room, user string) (int, error) {
	for i, m := range r.Members {
		if m.User == user {
			return i, nil
		}
	}
	return -1, fail("FORBIDDEN")
}
func newRoom(d *Data, user string, b api.Binding, matched bool, now time.Time) *Room {
	kind := RoomFriend
	if matched {
		kind = RoomMatch
	}
	r := &Room{PresenceSince: now, ID: uuid7(), Host: user, Binding: b, Kind: kind, Status: "waiting", Votes: map[string]bool{}}
	d.Rooms[r.ID] = r
	return r
}
func addMember(r *Room, user string) {
	used := map[api.SeatID]bool{}
	for _, m := range r.Members {
		used[m.Seat] = true
	}
	for n := 0; n < r.Binding.Rules.SeatCount; n++ {
		s := api.SeatID(fmt.Sprint(n))
		if !used[s] {
			r.SeatSwap = nil
			r.Members = append(r.Members, Member{User: user, Seat: s})
			return
		}
	}
}

func (h *Host) Do(ctx context.Context, user string, q Request) Response {
	if IsBotUser(user) {
		return Response{RequestID: q.ID, Code: "UNAUTHENTICATED"}
	}
	out := h.execute(ctx, user, q)
	if out.Code == "OK" {
		rid := q.RoomID
		if rid == "" {
			var room Room
			if json.Unmarshal(out.Data, &room) == nil && room.SessionID != "" {
				rid = room.ID
			}
		}
		if rid != "" {
			if unlock, err := h.locks.acquire(ctx, "room:"+rid); err == nil {
				_ = h.advancePreparedRoom(ctx, rid)
				unlock()
			}
		}
	}
	return out
}
func (h *Host) execute(ctx context.Context, user string, q Request) Response {
	out := Response{RequestID: q.ID, Code: "OK"}
	if user == "" {
		out.Code = "UNAUTHENTICATED"
		return out
	}
	if q.Protocol != ProtocolVersion {
		out.Code = "VERSION_UNSUPPORTED"
		return out
	}
	if q.ID == "" || len(q.ID) > 128 {
		out.Code = "INVALID_PARAMETERS"
		return out
	}
	releaseUser, err := h.locks.acquire(ctx, "user:"+user)
	if err != nil {
		out.Code = code(err)
		return out
	}
	defer releaseUser()
	_, d, err := h.readContext(ctx, storage.Query{Scope: storage.ReceiptScope, UserID: user, RequestID: q.ID})
	if err != nil {
		out.Code = code(err)
		return out
	}
	if prior, ok := d.Receipts[user+"\x00"+q.ID]; ok {
		if prior.Hash != fingerprint(q) {
			out.Code = "REQUEST_CONFLICT"
			return out
		}
		return prior.Response
	}
	release, err := h.commandLocks(ctx, user, q)
	if err != nil {
		out.Code = code(err)
		return out
	}
	defer release()
	for range 128 {
		out = h.doLocked(ctx, user, q)
		if out.Code != "STORE_CONFLICT" {
			return out
		}
		h.codeRetries[h.roomCodes.IssueLength-5].Add(1)
		if err := ctx.Err(); err != nil {
			out.Code = "SERVICE_UNAVAILABLE"
			return out
		}
	}
	out.Code = "ROOM_CODE_UNAVAILABLE"
	return out
}

func (h *Host) doLocked(ctx context.Context, user string, q Request) Response {
	out := Response{RequestID: q.ID, Code: "OK"}
	query, err := h.commandQuery(ctx, user, q)
	if err != nil {
		out.Code = code(err)
		return out
	}
	rev, d, err := h.readContext(ctx, query)
	if err != nil {
		out.Code = "SERVICE_UNAVAILABLE"
		return out
	}
	key := user + "\x00" + q.ID
	hash := fingerprint(q)
	if prior, ok := d.Receipts[key]; ok {
		if prior.Hash != hash {
			out.Code = "REQUEST_CONFLICT"
			return out
		}
		return prior.Response
	}
	before := cloneData(d)
	result, err := h.dispatch(d, user, q, h.now().UTC())
	if err != nil {
		out.Code = code(err)
		// A faulty engine is isolated without retaining its candidate changes.
		if out.Code == "ENGINE_INVARIANT_BROKEN" || out.Code == "CORRUPT_STATE" {
			d = before
			if r := d.Rooms[q.RoomID]; r != nil {
				if s := d.Sessions[r.SessionID]; s != nil {
					s.service("paused", out.Code)
				}
			}
			if e := h.save(ctx, rev, d); e != nil {
				out.Code = "SERVICE_UNAVAILABLE"
			}
		}
		return out
	}
	out.Data = jsonBytes(result)
	d.Receipts[key] = Receipt{Hash: hash, Response: out}
	if err = h.save(ctx, rev, d); err != nil {
		out.Code = "SERVICE_UNAVAILABLE"
		if q.Type == "room.create" && errors.Is(err, storage.ErrConflict) {
			out.Code = "STORE_CONFLICT"
		}
		out.Data = nil
	}
	return out
}

func (h *Host) dispatch(d *Data, user string, q Request, now time.Time) (any, error) {
	if (q.TargetSeat != "" || q.TargetUser != nil) && q.Type != "room.seat" || q.SwapID != "" && q.Type != "room.swap.accept" && q.Type != "room.swap.cancel" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if q.JoinCode != "" && q.Type != "room.join" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if q.ContinuationID != "" && q.Type != "game.continue" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if q.BotCount != nil && q.Type != "room.create" && q.Type != "room.bots" {
		return nil, fail("INVALID_PARAMETERS")
	}
	switch q.Type {
	case "room.create":
		if occupied(d, user) {
			return nil, fail("ALREADY_OCCUPIED")
		}
		b, e := h.binding(q.Engine, q.Config)
		if e != nil {
			return nil, e
		}
		policy := q.VerificationPolicy
		if policy == "" {
			policy = "participants"
		}
		if !validPolicy(policy) {
			return nil, fail("INVALID_PARAMETERS")
		}
		r := newRoom(d, user, b, false, now)
		if err := h.allocateCode(d, r, now); err != nil {
			return nil, err
		}
		r.VerificationPolicy = policy
		addMember(r, user)
		if q.BotCount != nil {
			if err := h.setBots(r, user, *q.BotCount); err != nil {
				return nil, err
			}
		}
		return r, nil
	case "room.join":
		if occupied(d, user) {
			return nil, fail("ALREADY_OCCUPIED")
		}
		if !validJoinCode(q.JoinCode) || q.RoomID == "" {
			return nil, fail("INVALID_PARAMETERS")
		}
		code := d.RoomCodes[q.JoinCode]
		r := d.Rooms[q.RoomID]
		if r == nil || code == nil || code.RoomID != q.RoomID || r.JoinCode != q.JoinCode {
			return nil, fail("ROOM_NOT_FOUND")
		}
		if r.Kind == RoomMatch || r.Status != "waiting" {
			return nil, fail("INVALID_STATE")
		}
		if len(r.Members) >= r.Binding.Rules.SeatCount {
			return nil, fail("ROOM_FULL")
		}
		addMember(r, user)
		return r, nil
	case "match.join":
		if q.VerificationPolicy != "" && q.VerificationPolicy != "participants" {
			return nil, fail("INVALID_PARAMETERS")
		}
		if occupied(d, user) {
			return nil, fail("ALREADY_OCCUPIED")
		}
		b, e := h.binding(q.Engine, q.Config)
		if e != nil {
			return nil, e
		}
		d.Tickets[user] = &Ticket{ID: id(), User: user, Binding: b, Entered: now}
		h.reservePool(d, now, fingerprint(b))
		return d.Tickets[user], nil
	case "match.cancel":
		if q.TicketID == "" {
			return nil, fail("INVALID_PARAMETERS")
		}
		t := d.Tickets[user]
		if t == nil || t.ID != q.TicketID {
			return nil, fail("STALE_TICKET")
		}
		if t.Reservation != "" {
			h.release(d, t.Reservation, user)
		}
		delete(d.Tickets, user)
		return map[string]bool{"cancelled": true}, nil
	case "match.confirm":
		if q.TicketID == "" || q.ReservationID == "" {
			return nil, fail("INVALID_PARAMETERS")
		}
		t := d.Tickets[user]
		if t == nil || t.ID != q.TicketID {
			return nil, fail("STALE_TICKET")
		}
		if t.Reservation == "" || t.Reservation != q.ReservationID {
			return nil, fail("STALE_RESERVATION")
		}
		res := d.Reservations[t.Reservation]
		if res == nil || !now.Before(res.Deadline) {
			return nil, fail("DEADLINE_EXCEEDED")
		}
		t.Confirmed = true
		for _, u := range res.Users {
			if !d.Tickets[u].Confirmed {
				return t, nil
			}
		}
		r := newRoom(d, res.Users[0], t.Binding, true, now)
		r.VerificationPolicy = "participants"
		for _, u := range res.Users {
			addMember(r, u)
			delete(d.Tickets, u)
		}
		delete(d.Reservations, res.ID)
		return r, nil
	}
	r := d.Rooms[q.RoomID]
	if r == nil {
		return nil, fail("ROOM_NOT_FOUND")
	}
	i, e := member(r, user)
	if e != nil {
		return nil, e
	}
	switch q.Type {
	case "room.seat", "room.swap.accept", "room.swap.cancel":
		return changeSeat(r, i, q)
	case "room.bots":
		if q.BotCount == nil {
			return nil, fail("INVALID_PARAMETERS")
		}
		if err := h.setBots(r, user, *q.BotCount); err != nil {
			return nil, err
		}
		return r, nil
	case "room.leave":
		if r.Status != "waiting" {
			return nil, fail("INVALID_STATE")
		}
		if r.Kind == RoomMatch {
			delete(d.Rooms, r.ID)
			return map[string]bool{"left": true}, nil
		}
		r.SeatSwap = nil
		r.Members = append(r.Members[:i], r.Members[i+1:]...)
		delete(r.Votes, user)
		if humanCount(r.Members) == 0 {
			delete(d.Rooms, r.ID)
		} else if r.Host == user {
			for _, m := range r.Members {
				if m.Bot == "" {
					r.Host = m.User
					break
				}
			}
		}
		return map[string]bool{"left": true}, nil
	case "room.ready":
		if r.Status != "waiting" {
			return nil, fail("INVALID_STATE")
		}
		if r.SeatSwap != nil {
			return nil, fail("INVALID_STATE")
		}
		r.Members[i].Ready = true
		if r.Kind == RoomMatch {
			allReady := len(r.Members) == r.Binding.Rules.SeatCount
			for _, m := range r.Members {
				allReady = allReady && m.Ready
			}
			if allReady {
				if err := h.start(d, r, now); err != nil {
					return nil, err
				}
			}
		}
		return r, nil
	case "room.start":
		if r.Host != user || r.Status != "waiting" || r.Kind == RoomMatch {
			return nil, fail("INVALID_STATE")
		}
		if err := h.start(d, r, now); err != nil {
			return nil, err
		}
		return r, nil
	case "room.dissolve":
		return h.dissolve(d, r, user, q, now)
	case "game.continue":
		return h.confirmContinuation(r, d.Sessions[r.SessionID], user, q, now)
	case "game.action":
		s := d.Sessions[r.SessionID]
		if s == nil || s.Status != "running" || q.SessionID != s.ID {
			return nil, fail("INVALID_STATE")
		}
		var found bool
		for _, t := range s.Timers {
			if t.Kind == "decision" && t.ID == q.DecisionID {
				found = true
				if !now.Before(t.Deadline) {
					return nil, fail("DEADLINE_EXCEEDED")
				}
			}
		}
		if !found {
			return nil, fail("STALE_WINDOW")
		}
		var actor bool
		for _, dec := range s.Runtime.Decisions {
			if dec.ID == q.DecisionID {
				for _, a := range dec.Actors {
					if a == r.Members[i].Seat {
						actor = true
					}
				}
			}
		}
		if !actor {
			return nil, fail("FORBIDDEN")
		}
		in := api.Input{ID: id(), ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: r.Members[i].Seat, DecisionID: q.DecisionID, ActionID: q.ActionID, Parameters: q.Parameters}}
		if err := h.handle(s, in, now); err != nil {
			return nil, err
		}
		h.finish(r, s)
		return map[string]string{"session_id": s.ID}, nil
	}
	return nil, fail("UNKNOWN_COMMAND")
}
func (h *Host) reservePool(d *Data, now time.Time, pool string) {
	groups := map[string][]*Ticket{}
	for _, t := range d.Tickets {
		if t.Reservation == "" && (pool == "" || fingerprint(t.Binding) == pool) {
			k := fingerprint(t.Binding)
			groups[k] = append(groups[k], t)
		}
	}
	for _, ts := range groups {
		sort.Slice(ts, func(i, j int) bool {
			if ts[i].Entered.Equal(ts[j].Entered) {
				return ts[i].User < ts[j].User
			}
			return ts[i].Entered.Before(ts[j].Entered)
		})
		n := ts[0].Binding.Rules.SeatCount
		for len(ts) >= n {
			res := &Reservation{ID: id(), Deadline: now.Add(15 * time.Second)}
			for _, t := range ts[:n] {
				res.Users = append(res.Users, t.User)
				t.Reservation = res.ID
				t.Confirmed = false
			}
			d.Reservations[res.ID] = res
			ts = ts[n:]
		}
	}
}
func (h *Host) release(d *Data, resID, remove string) {
	res := d.Reservations[resID]
	if res == nil {
		return
	}
	for _, u := range res.Users {
		t := d.Tickets[u]
		if t == nil {
			continue
		}
		if u == remove || !t.Confirmed {
			delete(d.Tickets, u)
		} else {
			t.Reservation = ""
			t.Confirmed = false
		}
	}
	delete(d.Reservations, resID)
}
func (h *Host) finish(r *Room, s *Session) {
	syncContinuation(r, s, h.now().UTC())
}
func completeRoom(r *Room) {
	r.Continuation = nil
	r.SessionID = ""
	r.Status = "waiting"
	r.Votes = map[string]bool{}
	r.Dissolution = nil
	for i := range r.Members {
		r.Members[i].Ready = r.Members[i].Bot != ""
	}
	if r.Kind == RoomMatch {
		r.Members = nil
		r.Status = "closed"
	}
}
