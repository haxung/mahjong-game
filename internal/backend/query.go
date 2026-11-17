package backend

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

type Snapshot struct {
	Rooms       []*Room      `json:"rooms"`
	Ticket      *Ticket      `json:"ticket,omitempty"`
	Reservation *Reservation `json:"reservation,omitempty"`
	Views       []View       `json:"views,omitempty"`
}

func (h *Host) Snapshot(ctx context.Context, user string) (out Snapshot, err error) {
	if user == "" {
		return out, fail("UNAUTHENTICATED")
	}
	_, d, err := h.readContext(ctx, storage.Query{Scope: storage.UserScope, UserID: user})
	if err != nil {
		return out, err
	}
	out.Ticket = d.Tickets[user]
	if out.Ticket != nil {
		out.Reservation = d.Reservations[out.Ticket.Reservation]
	}
	keys := make([]string, 0, len(d.Rooms))
	for k := range d.Rooms {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := d.Rooms[k]
		if _, err := member(r, user); err != nil {
			continue
		}
		release, err := h.locks.acquire(ctx, "room:"+r.ID)
		if err != nil {
			return out, err
		}
		_, fresh, err := h.readRoom(ctx, r.ID)
		if err != nil {
			release()
			return out, err
		}
		r = fresh.Rooms[r.ID]
		if r == nil {
			release()
			continue
		}
		if _, err := member(r, user); err != nil {
			release()
			continue
		}
		users, _ := h.electorate(r, h.now().UTC())
		if !h.ballotValid(r, users) {
			r.Dissolution = nil
			r.Votes = nil
		}
		out.Rooms = append(out.Rooms, r)
		if s := fresh.Sessions[r.SessionID]; s != nil {
			if err := validateContinuation(r, s); err != nil {
				release()
				return out, err
			}
			syncContinuation(r, s, h.now().UTC())
			v, e := preparingView(s), error(nil)
			if s.Revision > 0 {
				v, e = h.observe(s, user, s.Blob)
			}
			if e != nil {
				release()
				return out, e
			}
			out.Views = append(out.Views, v)
		}
		release()

	}
	return out, nil
}
func (h *Host) observe(s *Session, user string, blob api.StateBlob) (out View, err error) {
	var seat api.SeatID
	found := false
	for _, m := range s.Members {
		if m.User == user {
			seat = m.Seat
			found = true
		}
	}
	if !found {
		return out, fail("FORBIDDEN")
	}
	report, err := h.auditLiveSession(s)
	if err != nil {
		return out, err
	}
	e, err := h.engine(s.Binding)
	if err != nil {
		return out, err
	}
	err = protect(func() error {
		if !blob.Valid(s.Binding.Descriptor.StateVersion) {
			return fail("CORRUPT_STATE")
		}
		state, err := e.Decode(blob)
		if err != nil {
			return err
		}
		obs, err := e.Observe(state, api.Viewer{SeatID: seat})
		if err != nil {
			return err
		}
		if obs.Version != s.Binding.Descriptor.ViewVersion || !json.Valid(obs.Public) || (len(obs.Private) > 0 && !json.Valid(obs.Private)) {
			return fail("ENGINE_INVARIANT_BROKEN")
		}
		out = View{Audit: &report, Commitments: commitments(s), SessionID: s.ID, Status: s.Status, Observation: obs, Timers: append([]Timer(nil), s.Timers...)}
		return nil
	})
	return out, err
}

type Record struct {
	ReviewAvailable    bool                  `json:"review_available"`
	VerificationPolicy string                `json:"verification_policy,omitempty"`
	Commitments        []fairness.Commitment `json:"commitments,omitempty"`
	Steps              int                   `json:"steps"`
	ID                 string                `json:"id"`
	Status             string                `json:"status"`
	Binding            api.Binding           `json:"binding"`
	Result             json.RawMessage       `json:"result,omitempty"`
}

func (h *Host) Records(ctx context.Context, user string) ([]Record, error) {
	d := &Data{}
	d.init()
	for after := ""; ; {
		base, page, err := h.readContext(ctx, storage.Query{Scope: storage.RecordsScope, UserID: user, After: after, Limit: 256})
		if err != nil {
			return nil, err
		}
		for id, value := range page.Sessions {
			d.Sessions[id] = value
		}
		if base.state.Next == "" {
			break
		}
		after = base.state.Next
	}
	out := []Record{}
	for _, s := range d.Sessions {
		for _, m := range s.Members {
			if m.User == user {
				current, err := h.readReviewSession(ctx, user, s.ID, false)
				if err != nil {
					return out, err
				}
				out = append(out, Record{ReviewAvailable: fullReviewAvailable(current), VerificationPolicy: current.VerificationPolicy, Commitments: commitments(current), Steps: len(current.History), ID: current.ID, Status: current.Status, Binding: copyPersisted(current.Binding), Result: append(json.RawMessage(nil), current.Result...)})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (h *Host) Replay(ctx context.Context, user, sid string, step int) (out View, err error) {
	s, release, err := h.readSession(ctx, sid)
	if err != nil {
		return out, err
	}
	defer release()

	allowed := false
	for _, m := range s.Members {
		if m.User == user {
			allowed = true
		}
	}
	if !allowed {
		return out, fail("FORBIDDEN")
	}
	if step < 0 || step >= len(s.History) {
		return out, fail("INVALID_PARAMETERS")
	}
	if _, err := h.auditSession(s); err != nil {
		return out, err
	}
	e, err := h.engine(s.Binding)
	if err != nil {
		return out, err
	}
	err = protect(func() error {
		var state api.State
		for _, c := range s.History[:step+1] {
			for _, ev := range c.Events {
				state, err = e.Reduce(state, ev)
				if err != nil {
					return err
				}
			}
			b, err := e.Encode(state)
			if err != nil {
				return err
			}
			if b.Digest != c.Digest {
				return fail("CORRUPT_STATE")
			}
		}
		blob, err := e.Encode(state)
		if err != nil {
			return err
		}
		out, err = h.observe(s, user, blob)
		out.Status = "replay"
		out.Audit = nil
		out.Timers = nil
		return err
	})
	return out, err
}

// Tick advances independent rooms concurrently, while each room has one writer.
func (h *Host) Tick(ctx context.Context) error { return h.tick(ctx, true, nil, nil) }
func (h *Host) tick(ctx context.Context, wait bool, workers *sync.WaitGroup, onError func(error)) error {
	d := &Data{}
	d.init()
	poolsToTick := map[string]bool{}
	now := h.now().UTC()
	last := h.lastSweep.Load()
	idle := wait || now.UnixMicro()-last >= time.Minute.Microseconds()
	if idle {
		h.lastSweep.CompareAndSwap(last, now.UnixMicro())
	}
	for after := ""; ; {
		base, page, err := h.readContext(ctx, storage.Query{Scope: storage.ScheduleScope, After: after, IncludeIdle: idle, HeadOnly: true, Limit: 256})
		if err != nil {
			return err
		}
		for id, room := range page.Rooms {
			d.Rooms[id] = room
		}
		for id := range base.state.Pools {
			poolsToTick[id] = true
		}
		if base.state.Next == "" {
			break
		}
		after = base.state.Next
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failures []error
	report := func(err error) {
		if err != nil {
			if !wait {
				if onError != nil {
					onError(err)
				}
				return
			}
			mu.Lock()
			failures = append(failures, err)
			mu.Unlock()
		}
	}
	for rid, room := range d.Rooms {
		if room.Status == "closed" {
			continue
		}
		release, ok := h.locks.try("room:" + rid)
		if !ok {
			continue
		}
		wg.Add(1)
		if workers != nil {
			workers.Add(1)
		}
		go func() {
			defer wg.Done()
			if workers != nil {
				defer workers.Done()
			}
			err := h.tickRoom(ctx, rid)
			release()
			report(err)
			if err == nil {
				report(h.tickBots(ctx, rid))
			}
		}()
	}
	for pool := range poolsToTick {
		release, ok := h.locks.try("pool:" + pool)
		if !ok {
			continue
		}
		report(h.tickPool(ctx, pool))
		release()
	}
	if wait {
		wg.Wait()
		return errors.Join(failures...)
	}
	return nil
}
func (h *Host) tickRoom(ctx context.Context, rid string) error {
	if closed, err := h.closeOfflineRoom(ctx, rid); err != nil || closed {
		return err
	}
	if err := h.advancePreparedRoom(ctx, rid); err != nil {
		return err
	}
	_, view, err := h.readRoomHead(ctx, rid)
	if err != nil {
		return err
	}
	r := view.Rooms[rid]
	if r == nil {
		return nil
	}
	current := view.Sessions[r.SessionID]
	if current == nil {
		return nil
	}
	nowView := h.now().UTC()
	due := current.Status == "running" && current.Runtime.Entropy != nil
	if current.Status == "ended" {
		due = r.Continuation != nil && !nowView.Before(r.Continuation.Deadline)
	}
	if current.Status == "running" {
		for _, timer := range current.Timers {
			due = due || !nowView.Before(timer.Deadline)
		}
	}
	if !due {
		return nil
	}

	base, d, err := h.loadRoom(ctx, rid, false)
	if err != nil {
		return err
	}
	room := d.Rooms[rid]
	if room == nil {
		return nil
	}
	s := d.Sessions[room.SessionID]
	if s == nil {
		return nil
	}
	now := h.now().UTC()
	if s.Status == "ended" {
		syncContinuation(room, s, now)
		if room.Continuation == nil || now.Before(room.Continuation.Deadline) {
			return nil
		}
		completeRoom(room)
		return h.save(ctx, base, d)
	}
	if s.Status != "running" {
		return nil
	}
	if req := s.Runtime.Entropy; req != nil {
		if err = h.prepareDeal(s, req.HandID, req.ID, req.Size); err != nil {
			s.service("paused", code(err))
		}
	} else {
		var input *api.Input
		for _, timer := range s.Timers {
			if now.Before(timer.Deadline) {
				continue
			}
			in := api.Input{ID: s.ID + ":" + timer.Kind + ":" + timer.ID, ExpectedRevision: s.Revision}
			if timer.Kind == "decision" {
				in.Kind = "timeout"
				in.Timeout = &api.Timeout{DecisionID: timer.ID, Generation: timer.Generation}
			} else {
				in.Kind = "continue"
				in.ContinueID = timer.ID
			}
			input = &in
			break
		}
		if input == nil {
			return nil
		}
		backup := cloneSession(s)
		if err = h.handle(s, *input, now); err != nil {
			s = backup
			d.Sessions[s.ID] = s
			s.service("paused", code(err))
		} else {
			h.finish(room, s)
		}
	}
	if err = h.save(ctx, base, d); err != nil {
		return err
	}
	return h.advancePreparedRoom(ctx, rid)
}
func (h *Host) tickPool(ctx context.Context, pool string) error {
	base, d, err := h.readContext(ctx, storage.Query{Scope: storage.PoolScope, PoolID: pool})
	if err != nil {
		return err
	}
	now := h.now().UTC()
	for id, res := range d.Reservations {
		if now.Before(res.Deadline) || len(res.Users) == 0 {
			continue
		}
		t := d.Tickets[res.Users[0]]
		if t != nil && fingerprint(t.Binding) == pool {
			h.release(d, id, "")
		}
	}
	h.reservePool(d, now, pool)
	return h.save(ctx, base, d)
}
func (h *Host) Run(ctx context.Context, onError func(error)) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := h.tick(ctx, false, &workers, onError); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}

func (h *Host) Catalog() []api.Descriptor {
	out := []api.Descriptor{}
	for _, engine := range h.engines {
		out = append(out, engine.Describe())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EngineID < out[j].EngineID })
	return out
}

// Recover validates pinned active snapshots before accepting writes.
func (h *Host) Recover(ctx context.Context) error {
	for after := ""; ; {
		base, d, err := h.readContext(ctx, storage.Query{Scope: storage.RecoveryScope, After: after, Limit: 256})
		if err != nil {
			return err
		}
		if err := h.checkBindings(d); err != nil {
			return err
		}
		for _, room := range d.Rooms {
			if d.Sessions[room.SessionID] == nil {
				continue
			}
			if err := validateContinuation(room, d.Sessions[room.SessionID]); err != nil {
				return err
			}
		}
		for _, s := range d.Sessions {
			for _, ev := range s.ServiceEvents {
				if err := validateDissolution(s, ev); err != nil {
					return err
				}
			}
			if err := h.checkAuditPrefix(s); err != nil {
				return err
			}
			if err := validateFairness(s); err != nil {
				return err
			}
			if s.Revision == 0 {
				if s.PendingDeal != "" && (s.Status == "preparing" || s.Status == "paused" || s.Status == "cancelled") {
					if s.Status != "cancelled" {
						if _, err := h.engine(s.Binding); err != nil {
							return err
						}
					}
					continue
				}
				return fail("CORRUPT_STATE")
			}
			report, auditErr := h.auditSession(s)
			if auditErr != nil {
				return auditErr
			}
			if len(h.checkpointKey) > 0 && s.Checkpoint == nil {
				if err := h.sealCheckpoint(s, report.RecordDigest); err != nil {
					return err
				}
			}
		}
		if err = h.save(ctx, base, d); err != nil {
			return err
		}
		if base.state.Next == "" {
			return nil
		}
		after = base.state.Next
	}
}
