package backend

import (
	"time"

	api "mahjong/pkg/engineapi"
)

const settlementTimeout = 30 * time.Second

func completionID(s *Session) string { return s.ID + "/completion" }

func syncContinuation(r *Room, s *Session, now time.Time) {
	if r == nil || r.Status != "running" {
		return
	}
	if s.Status == "ended" {
		if r.Continuation == nil || r.Continuation.ID != completionID(s) {
			r.Continuation = &Continuation{ID: completionID(s), Deadline: now.Add(settlementTimeout), Confirmed: map[string]bool{}}
		}
		return
	}
	if s.Status == "running" && s.Runtime.Continue != nil {
		for _, timer := range s.Timers {
			if timer.Kind == "continue" && timer.ID == s.Runtime.Continue.ID {
				if r.Continuation == nil || r.Continuation.ID != timer.ID {
					r.Continuation = &Continuation{ID: timer.ID, Deadline: timer.Deadline, Confirmed: map[string]bool{}}
				}
				return
			}
		}
	}
	r.Continuation = nil
}

func (h *Host) confirmContinuation(r *Room, s *Session, user string, q Request, now time.Time) (any, error) {
	if q.SessionID == "" || q.ContinuationID == "" {
		return nil, fail("INVALID_PARAMETERS")
	}
	if s == nil || r.SessionID != q.SessionID {
		return nil, fail("STALE_SESSION")
	}
	if r.Status != "running" || (s.Status != "running" && s.Status != "ended") {
		return nil, fail("INVALID_STATE")
	}
	syncContinuation(r, s, now)
	c := r.Continuation
	if c == nil || c.ID != q.ContinuationID {
		return nil, fail("STALE_CONTINUATION")
	}
	if !now.Before(c.Deadline) {
		return nil, fail("DEADLINE_EXCEEDED")
	}
	if c.Confirmed == nil {
		c.Confirmed = map[string]bool{}
	}
	c.Confirmed[user] = true
	for _, m := range r.Members {
		if m.Bot == "" && !c.Confirmed[m.User] {
			return map[string]bool{"confirmed": true}, nil
		}
	}
	if s.Status == "ended" {
		completeRoom(r)
	} else {
		if s.Runtime.Continue == nil || s.Runtime.Continue.ID != c.ID {
			return nil, fail("STALE_CONTINUATION")
		}
		in := api.Input{ID: s.ID + ":continue:" + c.ID, ExpectedRevision: s.Revision, Kind: "continue", ContinueID: c.ID}
		if err := h.handle(s, in, now); err != nil {
			return nil, err
		}
		h.finish(r, s)
	}
	return map[string]bool{"confirmed": true}, nil
}

func validateContinuation(r *Room, s *Session) error {
	c := r.Continuation
	if c == nil {
		return nil
	}
	if r.Status != "running" || s == nil || c.ID == "" || c.Deadline.IsZero() {
		return fail("CORRUPT_STATE")
	}
	if s.Status == "ended" {
		if c.ID != completionID(s) {
			return fail("CORRUPT_STATE")
		}
	} else {
		found := false
		if (s.Status == "running" || s.Status == "paused") && s.Runtime.Continue != nil && s.Runtime.Continue.ID == c.ID {
			for _, timer := range s.Timers {
				found = found || (timer.Kind == "continue" && timer.ID == c.ID && timer.Deadline.Equal(c.Deadline))
			}
		}
		if !found {
			return fail("CORRUPT_STATE")
		}
	}
	for user, confirmed := range c.Confirmed {
		index, err := member(r, user)
		if err != nil || !confirmed || r.Members[index].Bot != "" {
			return fail("CORRUPT_STATE")
		}
	}
	return nil
}
