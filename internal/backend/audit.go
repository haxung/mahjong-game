package backend

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

const auditVersion = "mahjong/session-audit/v1.0.0"

// AuditAnchor is a previously retained record prefix, with revision in engine transitions.
type AuditAnchor struct {
	Revision     uint64 `json:"revision"`
	RecordDigest string `json:"record_digest"`
}

// AuditReport contains no private state or random material. Digests bind the
// precise engine artifact and transcript, not an external timestamp or signature.
type AuditReport struct {
	Version      string `json:"version"`
	SessionID    string `json:"session_id"`
	Revision     uint64 `json:"revision"`
	StateDigest  string `json:"state_digest"`
	RecordDigest string `json:"record_digest"`
	HistoryScope string `json:"history_scope"`
	// CheckedFromRevision is inclusive and one-based; earlier records may rely on a verified segment.
	CheckedFromRevision uint64 `json:"checked_from_revision"`
}
type auditNode struct {
	previous      *auditNode
	record        Commit
	revision      uint64
	digest        string
	sealedThrough uint64
}
type auditEntry struct {
	head         *Session
	deals        []fairness.Material
	tip          *auditNode
	report       AuditReport
	ended        bool
	fullRequired bool
}

func auditStatus(ended bool, status string) bool {
	if ended {
		return status == "ended"
	}
	return status == "running" || status == "paused" || status == "cancelled"
}
func (h *Host) checkAuditPrefix(s *Session) error {
	release, err := h.auditLocks.acquire(context.Background(), s.ID)
	if err != nil {
		return err
	}
	defer release()
	return h.checkAuditPrefixLocked(s)
}
func (h *Host) checkAuditPrefixLocked(s *Session) error {
	for _, cache := range []*sync.Map{&h.audits, &h.auditCandidates} {
		if value, ok := cache.Load(s.ID); ok {
			entry := value.(auditEntry)
			if cache == &h.audits && s.Revision < entry.report.Revision {
				return fail("CORRUPT_STATE")
			}
			if entry.report.Revision <= s.Revision && (entry.report.Revision > uint64(len(s.History)) || !sameAuditHistory(s.History[:entry.report.Revision], entry.tip)) {
				return fail("CORRUPT_STATE")
			}
		}
	}
	return nil
}

func (h *Host) rememberAuditCandidate(s *Session) error {
	if s.Revision == 0 || s.Revision != uint64(len(s.History)) {
		return fail("CORRUPT_STATE")
	}
	release, err := h.auditLocks.acquire(context.Background(), s.ID)
	if err != nil {
		return err
	}
	defer release()
	var parent *auditEntry
	if s.Revision > 1 {
		value, ok := h.audits.Load(s.ID)
		if !ok {
			return fail("CORRUPT_STATE")
		}
		entry := value.(auditEntry)
		if entry.report.Revision+1 != s.Revision {
			return fail("CORRUPT_STATE")
		}
		parent = &entry
		if closesAuditSegment(s.History[len(s.History)-1]) || s.Status != "running" {
			if !sameAuditHistory(s.History[:len(s.History)-1], entry.tip) {
				h.requireFullAuditLocked(s.ID)
				return fail("CORRUPT_STATE")
			}
		}
	}
	entry, err := newAuditEntry(s, parent)
	if err != nil {
		return err
	}
	h.auditCandidates.Store(s.ID, entry)
	return nil
}
func (h *Host) auditSession(s *Session) (AuditReport, error) {
	full, err := h.completeAuditHistory(s)
	if err != nil {
		h.latchAuditFailure(s.ID, err)
		return AuditReport{}, err
	}
	return h.auditSessionScope(full, false)
}
func (h *Host) auditLiveSession(s *Session) (AuditReport, error) {
	if cached, ok := h.audits.Load(s.ID); ok && cached.(auditEntry).fullRequired && s.StoredHistoryFrom > 0 {
		return h.auditSession(s)
	}
	return h.auditSessionScope(s, true)
}
func (h *Host) auditSessionScope(s *Session, live bool) (out AuditReport, auditErr error) {
	release, err := h.auditLocks.acquire(context.Background(), s.ID)
	if err != nil {
		return AuditReport{}, err
	}
	defer func() {
		if code(auditErr) == "CORRUPT_STATE" {
			h.requireFullAuditLocked(s.ID)
		}
		release()
	}()
	if s.Revision == 0 || s.Revision != uint64(len(s.History)) {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	if s.ID != s.Start.SessionID || !reflect.DeepEqual(s.Start.Rules, s.Binding.Rules) || len(s.Members) != len(s.Start.Seats) {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	for i, m := range s.Members {
		if m.Seat != s.Start.Seats[i] {
			return AuditReport{}, fail("CORRUPT_STATE")
		}
	}
	e, err := h.engine(s.Binding)
	if err != nil {
		return AuditReport{}, err
	}
	// A known writer must recognize every committed extension. Failed commit
	// candidates ahead of the stored tip do not invalidate a legitimate retry.
	known := false
	for _, cache := range []*sync.Map{&h.audits, &h.auditCandidates} {
		if value, ok := cache.Load(s.ID); ok {
			entry := value.(auditEntry)
			if cache == &h.audits && s.Revision < entry.report.Revision {
				return AuditReport{}, fail("CORRUPT_STATE")
			}
			if entry.report.Revision > s.Revision {
				continue
			}
			known = true
			if entry.report.Revision != s.Revision {
				continue
			}
			if s.StoredRecordDigest != "" && s.StoredRecordDigest != entry.report.RecordDigest {
				return AuditReport{}, fail("CORRUPT_STATE")
			}
			if !sameAuditHistoryFrom(s.History, entry.tip, auditHistoryCutoff(s, entry, live)) {
				return AuditReport{}, fail("CORRUPT_STATE")
			}
			updated, err := matchAuditHead(s, entry)
			if err != nil {
				return AuditReport{}, err
			}
			// A successful full check can release a previous corruption latch.
			if err = validateAuditSegments(s, updated); err != nil {
				return AuditReport{}, err
			}
			updated.fullRequired = false
			h.audits.Store(s.ID, updated)
			if value, ok := h.auditCandidates.Load(s.ID); ok && value.(auditEntry).report.Revision <= s.Revision {
				h.auditCandidates.Delete(s.ID)
			}
			return scopedAuditReport(s, updated, live && !entry.fullRequired), nil
		}
	}
	if known {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	if err = validateFairness(s); err != nil {
		return AuditReport{}, err
	}
	ended := false
	for _, record := range s.History {
		for _, change := range record.Lifecycle {
			ended = ended || change.Kind == "session_ended"
		}
	}
	if err = validateServiceEvents(s, ended); err != nil {
		return AuditReport{}, err
	}
	if s.Checkpoint != nil && len(h.checkpointKey) > 0 {
		entry, err := h.restoreCheckpoint(s)
		if err != nil {
			return AuditReport{}, err
		}
		if s.StoredRecordDigest != "" && s.StoredRecordDigest != entry.report.RecordDigest {
			return AuditReport{}, fail("CORRUPT_STATE")
		}
		if err = validateAuditSegments(s, entry); err != nil {
			return AuditReport{}, err
		}
		h.audits.Store(s.ID, entry)
		return entry.report, nil
	}
	if err = protect(func() error { return h.reexecuteSession(e, s) }); err != nil {
		return AuditReport{}, err
	}
	entry, err := newAuditEntry(s, nil)
	if err != nil {
		return AuditReport{}, err
	}
	if s.StoredRecordDigest != "" && s.StoredRecordDigest != entry.report.RecordDigest {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	if err = validateAuditSegments(s, entry); err != nil {
		return AuditReport{}, err
	}
	h.audits.Store(s.ID, entry)
	h.auditCandidates.Delete(s.ID)
	return entry.report, nil
}
func (h *Host) reexecuteSession(e api.Engine, s *Session) (err error) {
	stage := "initialization"
	defer func() {
		if err != nil {
			err = fmt.Errorf("audit %s: %w", stage, err)
		}
	}()
	bad := func() error { return fail("CORRUPT_STATE") }
	// JSON copies prevent a faulty engine from mutating the saved transcript.
	raw, err := json.Marshal(s.Start)
	if err != nil {
		return bad()
	}
	var start api.StartRequest
	if json.Unmarshal(raw, &start) != nil {
		return bad()
	}
	shadow := &Session{ID: s.ID, Start: s.Start, VerificationPolicy: s.VerificationPolicy, Deals: s.Deals, Binding: s.Binding, Members: s.Members, Status: "running", Accounts: map[string]api.Account{}, Batches: map[string]bool{}, SeenDecisions: map[string]bool{}, SeenEntropy: map[string]bool{}, SeenContinue: map[string]bool{}}
	var state api.State
	for i, record := range s.History {
		stage = fmt.Sprintf("engine revision %d", i+1)
		var transition api.Transition
		var input *api.Input
		if i == 0 {
			if record.Input != nil {
				return bad()
			}
			transition, err = e.Start(start)
		} else {
			if record.Input == nil {
				return bad()
			}
			encoded, copyErr := json.Marshal(record.Input)
			if copyErr != nil {
				return bad()
			}
			input = &api.Input{}
			if json.Unmarshal(encoded, input) != nil {
				return bad()
			}
			// Persistence encodes absent RawMessage parameters as null; restore
			// the absent representation before calling the engine.
			if input.Action != nil && bytes.Equal(bytes.TrimSpace(input.Action.Parameters), []byte("null")) {
				input.Action.Parameters = nil
			}
			transition, err = e.Handle(state, *input)
		}
		if err != nil {
			return fmt.Errorf("recorded command refused (%s): %w", code(err), bad())
		}
		if i == 0 {
			shadow.PendingDeal = s.Start.HandID
		} else if input.Entropy != nil {
			for _, material := range s.Deals {
				if material.Commitment.Context.RequestID == input.Entropy.RequestID {
					shadow.PendingDeal = material.Commitment.Context.HandID
					break
				}
			}
		}
		stage = fmt.Sprintf("apply revision %d", i+1)
		if err = h.apply(e, shadow, transition, input, time.Time{}); err != nil {
			return bad()
		}
		stage = fmt.Sprintf("record revision %d", i+1)
		generated := shadow.History[len(shadow.History)-1]
		generated.Timers = nil
		expected := record
		expected.Timers = nil
		a, err := auditChainHash(generated)
		if err != nil {
			return err
		}
		b, err := auditChainHash(expected)
		if err != nil || a != b {
			return bad()
		}
		if input != nil && input.Entropy != nil {
			shadow.SeenEntropy[input.Entropy.RequestID] = true
		}
		state, err = e.Decode(shadow.Blob)
		if err != nil {
			return bad()
		}
	}
	// Wall-clock deadlines are service facts; they must still match the stored
	// last plan. Their legitimacy is not inferred from Mahjong state.
	stage = "timer plan"
	if s.Status == "cancelled" {
		if len(s.Timers) != 0 {
			return bad()
		}
	} else if !reflect.DeepEqual(s.Timers, s.History[len(s.History)-1].Timers) {
		return bad()
	}
	stage = "status"
	if !auditStatus(shadow.Status == "ended", s.Status) {
		return bad()
	}
	stage = "projection"
	projection := func(v *Session) any {
		return struct {
			Blob                         api.StateBlob
			Revision                     uint64
			Runtime                      api.Runtime
			Accounts                     map[string]api.Account
			Batches                      map[string]bool
			Progress                     *api.Progress
			Result                       json.RawMessage
			Decisions, Entropy, Continue map[string]bool
		}{v.Blob, v.Revision, v.Runtime, v.Accounts, v.Batches, v.Progress, v.Result, v.SeenDecisions, v.SeenEntropy, v.SeenContinue}
	}
	a, err := auditChainHash(projection(shadow))
	if err != nil {
		return err
	}
	b, err := auditChainHash(projection(s))
	if err != nil || a != b {
		return bad()
	}
	return nil
}

// Audit verifies a participant's current session, optionally against a prefix
// retained outside this host. It never releases seeds, hands or the transcript.
func (h *Host) Audit(ctx context.Context, user, sid string, expected *AuditAnchor) (AuditReport, error) {
	if user == "" {
		return AuditReport{}, fail("UNAUTHENTICATED")
	}
	if expected != nil {
		decoded, err := hex.DecodeString(expected.RecordDigest)
		if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != expected.RecordDigest || expected.Revision == 0 {
			return AuditReport{}, fail("INVALID_PARAMETERS")
		}
	}
	s, release, err := h.readSession(ctx, sid)
	if err != nil {
		return AuditReport{}, err
	}
	defer release()
	allowed := false
	for _, m := range s.Members {
		allowed = allowed || m.User == user
	}
	if !allowed {
		return AuditReport{}, fail("FORBIDDEN")
	}
	if s.Revision == 0 {
		return AuditReport{}, fail("AUDIT_NOT_AVAILABLE")
	}
	report, err := h.auditSession(s)
	if err != nil {
		return AuditReport{}, err
	}
	if expected == nil {
		return report, nil
	}
	if expected.Revision > s.Revision {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	value, ok := h.audits.Load(s.ID)
	if !ok {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	node := value.(auditEntry).tip
	for node != nil && node.revision > expected.Revision {
		node = node.previous
	}
	if node != nil && node.digest == expected.RecordDigest {
		return report, nil
	}
	return AuditReport{}, fail("CORRUPT_STATE")
}

// Read paths take the same room lock as commands before auditing, so an older
// MVCC snapshot cannot be mistaken for a malicious rollback of a verified tip.
func (h *Host) readSession(ctx context.Context, sid string) (*Session, func(), error) {
	_, d, err := h.readContext(ctx, storage.Query{Scope: storage.SessionScope, SessionID: sid, HeadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	s := d.Sessions[sid]
	if s == nil {
		return nil, nil, fail("NOT_FOUND")
	}
	release, err := h.locks.acquire(ctx, "room:"+s.RoomID)
	if err != nil {
		return nil, nil, err
	}
	_, fresh, err := h.readContext(ctx, storage.Query{Scope: storage.SessionScope, SessionID: sid})
	if err != nil {
		release()
		return nil, nil, err
	}
	current := fresh.Sessions[sid]
	if current == nil || current.RoomID != s.RoomID {
		release()
		return nil, nil, fail("CORRUPT_STATE")
	}
	return current, release, nil
}
