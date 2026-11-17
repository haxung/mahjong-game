package backend

import (
	"context"
	"sort"
	"sync"
	"time"

	"mahjong/internal/storage"
)

const OfflineGrace = 5 * time.Minute

type presenceTracker struct {
	locks   keyLocks
	mu      sync.Mutex
	epoch   string
	started time.Time
	seen    map[string]time.Time
	swept   time.Time
}

// TouchPresence accepts authenticated activity only; transport adapters own identity verification.
func (h *Host) TouchPresence(user string) {
	if user == "" || IsBotUser(user) {
		return
	}
	p := &h.presence
	release, err := p.locks.acquire(context.Background(), user)
	if err != nil {
		return
	}
	defer release()
	now := h.now().UTC()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen == nil {
		p.seen = map[string]time.Time{}
	}
	if now.Sub(p.swept) >= time.Minute {
		for user, seen := range p.seen {
			if now.Sub(seen) > OfflineGrace {
				delete(p.seen, user)
			}
		}
		p.swept = now
	}
	p.seen[user] = now
}

type DissolutionResult = storage.DissolutionResult
type Dissolution = storage.Dissolution

func (h *Host) electorate(r *Room, now time.Time) ([]string, int) {
	p := &h.presence
	p.mu.Lock()
	defer p.mu.Unlock()
	baseline := p.started
	if r.PresenceSince.After(baseline) {
		baseline = r.PresenceSince
	}
	users := []string{}
	for _, m := range r.Members {
		if m.Bot != "" {
			continue
		}
		seen := p.seen[m.User]
		if seen.Before(baseline) {
			seen = baseline
		}
		if now.Sub(seen) < OfflineGrace {
			users = append(users, m.User)
		}
	}
	sort.Strings(users)
	return users, dissolutionRequired(r.Binding.Rules.SeatCount, humanCount(r.Members), len(users))
}

func (h *Host) ballotValid(r *Room, users []string) bool {
	b := r.Dissolution
	return b != nil && b.SessionID == r.SessionID && b.PresenceEpoch == h.presence.epoch && fingerprint(b.Electorate) == fingerprint(users)
}

func (h *Host) dissolve(d *Data, r *Room, user string, q Request, now time.Time) (any, error) {
	if q.SessionID == "" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if q.SessionID != r.SessionID {
		return nil, fail("STALE_SESSION")
	}
	s := d.Sessions[r.SessionID]
	if r.Status != "running" || s == nil || (s.Status != "running" && s.Status != "paused" && s.Status != "preparing") {
		return nil, fail("INVALID_STATE")
	}
	users, required := h.electorate(r, now)
	eligible := false
	for _, u := range users {
		if u == user {
			eligible = true
		}
	}
	if !eligible {
		return nil, fail("PRESENCE_REQUIRED")
	}
	if !h.ballotValid(r, users) {
		r.Votes = map[string]bool{}
		r.Dissolution = &Dissolution{SessionID: r.SessionID, Electorate: users, Required: required, PresenceEpoch: h.presence.epoch}
	}
	r.Votes[user] = true
	if len(r.Votes) < required {
		return r, nil
	}
	if s.Revision > 0 {
		if _, err := h.auditSession(s); err != nil {
			return nil, err
		}
	}
	s.service("cancelled", "majority_dissolution")
	voters := make([]string, 0, len(r.Votes))
	for voter := range r.Votes {
		voters = append(voters, voter)
	}
	sort.Strings(voters)
	s.ServiceEvents[len(s.ServiceEvents)-1].Dissolution = &DissolutionResult{Ballot: *r.Dissolution, Voters: voters, TotalSeats: r.Binding.Rules.SeatCount, DecidedAt: now}
	closeDissolvedRoom(d, r, s)
	return r, nil
}

func dissolutionRequired(seats, members, eligible int) int {
	if seats > 2 && eligible == 2 && eligible < members {
		return 1
	}
	return eligible/2 + 1
}

func validateDissolution(s *Session, ev ServiceEvent) error {
	proof := ev.Dissolution
	if ev.Reason != "majority_dissolution" {
		if proof != nil {
			return fail("CORRUPT_STATE")
		}
		return nil
	}
	if proof == nil || ev.Kind != "cancelled" {
		return fail("CORRUPT_STATE")
	}
	b := proof.Ballot
	if b.SessionID != s.ID || proof.TotalSeats != s.Binding.Rules.SeatCount || b.PresenceEpoch == "" || proof.DecidedAt.IsZero() || b.Required != dissolutionRequired(proof.TotalSeats, humanCount(s.Members), len(b.Electorate)) || len(proof.Voters) < b.Required {
		return fail("CORRUPT_STATE")
	}
	members := map[string]bool{}
	for _, m := range s.Members {
		if m.Bot == "" {
			members[m.User] = true
		}
	}
	eligible := map[string]bool{}
	for _, user := range b.Electorate {
		if !members[user] || eligible[user] {
			return fail("CORRUPT_STATE")
		}
		eligible[user] = true
	}
	voters := map[string]bool{}
	for _, user := range proof.Voters {
		if !eligible[user] || voters[user] {
			return fail("CORRUPT_STATE")
		}
		voters[user] = true
	}
	return nil
}

func closeDissolvedRoom(d *Data, r *Room, s *Session) {
	if s != nil {
		s.Timers = nil
	}
	r.Status = "closed"
	delete(d.Rooms, r.ID)
}

// Serialize only this room's activity with closure; never hold the global presence index lock across storage.
func (h *Host) closeOfflineRoom(ctx context.Context, rid string) (bool, error) {
	_, d, err := h.readRoomHead(ctx, rid)
	if err != nil {
		return false, err
	}
	r := d.Rooms[rid]
	if r == nil || len(r.Members) == 0 || r.Status == "closed" {
		return false, nil
	}
	p := &h.presence
	keys := make([]string, 0, len(r.Members))
	for _, m := range r.Members {
		if m.Bot == "" {
			keys = append(keys, m.User)
		}
	}
	release, err := p.locks.acquire(ctx, keys...)
	if err != nil {
		return false, err
	}
	defer release()
	p.mu.Lock()
	latest := p.started
	if r.PresenceSince.After(latest) {
		latest = r.PresenceSince
	}
	for _, m := range r.Members {
		if m.Bot == "" && p.seen[m.User].After(latest) {
			latest = p.seen[m.User]
		}
	}
	p.mu.Unlock()
	now := h.now().UTC()
	if !now.After(latest.Add(OfflineGrace)) {
		return false, nil
	}
	base, d, err := h.loadRoom(ctx, rid, false)
	if err != nil {
		return false, err
	}
	r = d.Rooms[rid]
	if r == nil {
		return false, nil
	}
	s := d.Sessions[r.SessionID]
	if s != nil && s.Status != "ended" && s.Status != "cancelled" {
		if s.Revision > 0 {
			if _, err := h.auditSession(s); err != nil {
				return false, err
			}
		}
		s.service("cancelled", "all_offline")
	}
	closeDissolvedRoom(d, r, s)
	if err := h.save(ctx, base, d); err != nil {
		return false, err
	}
	return true, nil
}
