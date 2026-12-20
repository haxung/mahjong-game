package backend

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"time"

	api "mahjong/pkg/engineapi"
)

func protect(fn func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = fail("ENGINE_INVARIANT_BROKEN")
		}
	}()
	return fn()
}
func (h *Host) start(d *Data, r *Room, now time.Time) error {
	if r.SeatSwap != nil || len(r.Members) != r.Binding.Rules.SeatCount {
		return fail("INVALID_STATE")
	}
	for _, m := range r.Members {
		if !m.Ready {
			return fail("INVALID_STATE")
		}
	}
	_, err := h.engine(r.Binding)
	if err != nil {
		return err
	}
	if !validPolicy(r.VerificationPolicy) {
		return fail("CORRUPT_STATE")
	}
	s := &Session{ID: uuid7(), RoomID: r.ID, Binding: r.Binding, Members: append([]Member(nil), r.Members...), Status: "preparing", VerificationPolicy: r.VerificationPolicy, Accounts: map[string]api.Account{}, Batches: map[string]bool{}, SeenDecisions: map[string]bool{}, SeenEntropy: map[string]bool{}, SeenContinue: map[string]bool{}}
	sort.Slice(s.Members, func(i, j int) bool { return s.Members[i].Seat < s.Members[j].Seat })
	s.Start = api.StartRequest{SessionID: s.ID, HandID: s.ID + "/hand/1", Rules: r.Binding.Rules, Initialization: json.RawMessage(`{}`)}
	for _, m := range s.Members {
		s.Start.Seats = append(s.Start.Seats, m.Seat)
	}
	if err = h.prepareDeal(s, s.Start.HandID, "start", 32); err != nil {
		return err
	}
	s.Start.RandomMaterial = append([]byte(nil), s.Deals[0].Seed...)
	r.Status = "running"
	r.SessionID = s.ID
	r.PresenceSince = now
	r.Dissolution = nil
	r.Votes = map[string]bool{}
	d.Sessions[s.ID] = s
	h.finish(r, s)
	return nil
}
func (h *Host) handle(s *Session, in api.Input, now time.Time) error {
	if _, err := h.auditLiveSession(s); err != nil {
		return err
	}
	e, err := h.engine(s.Binding)
	if err != nil {
		return err
	}
	return protect(func() error {
		if !s.Blob.Valid(s.Binding.Descriptor.StateVersion) {
			return fail("CORRUPT_STATE")
		}
		state, err := e.Decode(s.Blob)
		if err != nil {
			return err
		}
		t, err := e.Handle(state, in)
		if err != nil {
			return err
		}
		if closesTransitionSegment(t) && s.StoredHistoryFrom > 0 {
			if _, err = h.auditSession(s); err != nil {
				return err
			}
		}
		if err = h.apply(e, s, t, &in, now); err != nil {
			return err
		}
		return h.rememberAuditCandidate(s)
	})
}
func checkedAdd(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}
func (h *Host) apply(e api.Engine, s *Session, t api.Transition, in *api.Input, now time.Time) error {
	bad := func() error { return fail("ENGINE_INVARIANT_BROKEN") }
	if t.BaseRevision != s.Revision || t.NextRevision != s.Revision+1 || len(t.Events) == 0 {
		return bad()
	}
	blob, err := e.Encode(t.NextState)
	if err != nil {
		return err
	}
	if blob.Version != s.Binding.Descriptor.StateVersion || !json.Valid(blob.Data) || blob.Digest != digest(blob.Data) {
		return bad()
	}
	var prior api.State
	if s.Revision > 0 {
		prior, err = e.Decode(s.Blob)
		if err != nil {
			return err
		}
	}
	for _, ev := range t.Events {
		if ev.Version != s.Binding.Descriptor.EventVersion || ev.Type == "" || !json.Valid(ev.Data) {
			return bad()
		}
		prior, err = e.Reduce(prior, ev)
		if err != nil {
			return err
		}
	}
	replay, err := e.Encode(prior)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(replay, blob) {
		return bad()
	}
	if err := applyOutputs(s, t); err != nil {
		return err
	}
	if err := confirmDeal(s, t, in); err != nil {
		return err
	}
	timers, err := schedule(s, t.Runtime, t.NextRevision, now)
	if err != nil {
		return err
	}
	if s.Status == "ended" && (len(timers) > 0 || t.Runtime.Entropy != nil) {
		return bad()
	}
	if s.Status == "running" && len(timers) == 0 && t.Runtime.Entropy == nil {
		return bad()
	}
	s.Timers = timers
	s.Runtime = t.Runtime
	s.Blob = blob
	s.Revision = t.NextRevision
	s.StoredRecordDigest = ""
	s.History = append(s.History, Commit{InitialAccounts: t.InitialAccounts, Input: in, Events: t.Events, Runtime: t.Runtime, Timers: timers, Ledger: t.LedgerBatches, Lifecycle: t.LifecycleChanges, Digest: blob.Digest})
	return nil
}
func hasSeat(s *Session, seat api.SeatID) bool {
	for _, m := range s.Members {
		if m.Seat == seat {
			return true
		}
	}
	return false
}
func duration(class string) (time.Duration, bool) {
	switch class {
	case "turn":
		return 25 * time.Second, true
	case "response":
		return 8 * time.Second, true
	case "settlement":
		return settlementTimeout, true
	}
	return 0, false
}
func schedule(s *Session, r api.Runtime, revision uint64, now time.Time) ([]Timer, error) {
	bad := func() ([]Timer, error) { return nil, fail("ENGINE_INVARIANT_BROKEN") }
	if (r.Continue != nil || r.Entropy != nil) && len(r.Decisions) > 0 {
		return bad()
	}
	if r.Continue != nil && r.Entropy != nil {
		return bad()
	}
	var result []Timer
	seen := map[string]bool{}
	add := func(id, kind, class string) error {
		dur, ok := duration(class)
		if id == "" || !ok || seen[id] {
			return fail("ENGINE_INVARIANT_BROKEN")
		}
		seen[id] = true
		for _, old := range s.Timers {
			if old.ID == id && old.Kind == kind {
				result = append(result, old)
				return nil
			}
		}
		if kind == "decision" {
			if s.SeenDecisions[id] {
				return fail("ENGINE_INVARIANT_BROKEN")
			}
			s.SeenDecisions[id] = true
		} else {
			if s.SeenContinue[id] {
				return fail("ENGINE_INVARIANT_BROKEN")
			}
			s.SeenContinue[id] = true
		}
		result = append(result, Timer{ID: id, Kind: kind, Generation: revision, Deadline: now.Add(dur)})
		return nil
	}
	for _, dec := range r.Decisions {
		if len(dec.Actors) == 0 {
			return bad()
		}
		actors := map[api.SeatID]bool{}
		for _, a := range dec.Actors {
			if !hasSeat(s, a) || actors[a] {
				return bad()
			}
			actors[a] = true
		}
		if err := add(dec.ID, "decision", dec.DeadlineClass); err != nil {
			return nil, err
		}
	}
	if r.Continue != nil {
		if err := add(r.Continue.ID, "continue", r.Continue.DeadlineClass); err != nil {
			return nil, err
		}
	}
	if r.Entropy != nil {
		if r.Entropy.ID == "" || r.Entropy.Size < 1 || r.Entropy.Size > 4096 || s.SeenEntropy[r.Entropy.ID] {
			return bad()
		}
	}
	return result, nil
}

func applyOutputs(s *Session, t api.Transition) error {
	bad := func() error { return fail("ENGINE_INVARIANT_BROKEN") }
	if s.Revision > 0 && len(t.InitialAccounts) > 0 {
		return bad()
	}
	for _, a := range t.InitialAccounts {
		if a.ID == "" || a.Unit == "" {
			return bad()
		}
		if _, ok := s.Accounts[a.ID]; ok {
			return bad()
		}
		s.Accounts[a.ID] = a
	}
	for _, batch := range t.LedgerBatches {
		if batch.ID == "" || batch.Unit == "" || batch.Reason == "" || s.Batches[batch.ID] {
			return bad()
		}
		s.Batches[batch.ID] = true
		for _, tr := range batch.Transfers {
			a, ok := s.Accounts[tr.From]
			b, ok2 := s.Accounts[tr.To]
			if !ok || !ok2 || a.Unit != batch.Unit || b.Unit != batch.Unit || tr.Amount < 0 || tr.From == tr.To {
				return bad()
			}
			var valid bool
			a.Balance, valid = checkedAdd(a.Balance, -tr.Amount)
			if !valid {
				return bad()
			}
			b.Balance, valid = checkedAdd(b.Balance, tr.Amount)
			if !valid {
				return bad()
			}
			s.Accounts[a.ID] = a
			s.Accounts[b.ID] = b
		}
	}
	started := s.Revision > 0
	for _, change := range t.LifecycleChanges {
		switch change.Kind {
		case "session_started":
			if started {
				return bad()
			}
			started = true
		case "hand_started", "dealer_changed":
			if !started || change.Progress == nil || change.Progress.HandID == "" {
				return bad()
			}
			if change.Progress.Dealer != "" && !hasSeat(s, change.Progress.Dealer) {
				return bad()
			}
			s.Progress = change.Progress
		case "hand_ended":
			if !started || !json.Valid(change.Result) {
				return bad()
			}
		case "session_ended":
			if !started || s.Status != "running" || !json.Valid(change.Result) {
				return bad()
			}
			s.Status = "ended"
			s.Result = change.Result
		default:
			return bad()
		}
	}
	if !started {
		return bad()
	}

	return nil
}
