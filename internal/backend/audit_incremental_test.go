package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"mahjong/internal/storage"
)

func TestIncrementalAuditOwnsCachedEvidence(t *testing.T) {
	for _, kind := range []string{"history", "state", "accounts", "deals", "seen"} {
		t.Run(kind, func(t *testing.T) {
			h, _, _, _, sid := setupAuditRiichi(t)
			first, err := h.Audit(ctx, "a", sid, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, data, err := h.load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s := data.Sessions[sid]
			switch kind {
			case "history":
				s.History[0].Events[0].Data[0] ^= 1
			case "state":
				s.Blob.Data[0] ^= 1
			case "accounts":
				key := string(s.Members[0].Seat)
				account := s.Accounts[key]
				account.Balance++
				s.Accounts[key] = account
			case "deals":
				s.Deals[0].Seed[0] ^= 1
			case "seen":
				s.SeenDecisions["forged"] = true
			}
			if _, err = h.auditSession(s); code(err) != "CORRUPT_STATE" {
				t.Fatal("modified data poisoned cache", kind, err)
			}
			again, err := h.Audit(ctx, "a", sid, nil)
			if err != nil || again != first {
				t.Fatal("cache was not independently owned", err)
			}
		})
	}
}
func TestIncrementalCandidateReusesVerifiedPrefix(t *testing.T) {
	h, _, _, rid, sid := setupAuditRiichi(t)
	if _, err := h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	value, _ := h.audits.Load(sid)
	before := value.(auditEntry)
	discardThroughHost(t, h, rid, sid)
	value, ok := h.auditCandidates.Load(sid)
	if !ok {
		t.Fatal("candidate missing")
	}
	candidate := value.(auditEntry)
	if candidate.tip.previous != before.tip || candidate.report.Revision != 2 || candidate.report.RecordDigest == before.report.RecordDigest {
		t.Fatal("candidate did not extend the verified chain")
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	s.History[1].Events[0].Data[0] ^= 1
	if _, err = h.auditSession(s); code(err) != "CORRUPT_STATE" {
		t.Fatal("candidate mutated together with untrusted record", err)
	}
	if _, err = h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
}
func TestIncrementalAuditAllowsAdministrativeStopOnly(t *testing.T) {
	h, _, _, _, sid := setupAuditRiichi(t)
	baseline, err := h.Audit(ctx, "a", sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	s.service("paused", "test")
	report, err := h.auditSession(s)
	if err != nil || report != baseline {
		t.Fatal("valid pause rejected", err)
	}
	s.ServiceEvents[0].Reason = "rewritten"
	if _, err = h.auditSession(s); code(err) != "CORRUPT_STATE" {
		t.Fatal("past service event rewritten", err)
	}
}
func TestIncrementalAuditRejectsTruncatedHistoryWithoutPanic(t *testing.T) {
	h, _, _, _, sid := setupAuditRiichi(t)
	if _, err := h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	s.History = nil
	if err = h.checkAuditPrefix(s); code(err) != "CORRUPT_STATE" {
		t.Fatal(err)
	}
}
func TestAuditRejectsStorageIdentityRebinding(t *testing.T) {
	h, _, _, _, sid := setupAuditRiichi(t)
	if _, err := h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data.Sessions[sid].ID = "other-session"
	h.store = &contextFaultStore{Store: h.store, alter: func(_ storage.Query, state *storage.State) {
		row := state.Sessions[sid]
		if row.Value != nil {
			row.Value.ID = "other-session"
			state.Sessions[sid] = row
		}
	}}
	if _, err = h.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal("session bypassed cache by changing ID", err)
	}
}

func TestAuditChainPrefixStableAfterExtension(t *testing.T) {
	h, _, _, rid, sid := setupAuditRiichi(t)
	original, err := h.Audit(ctx, "a", sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	discardThroughHost(t, h, rid, sid)
	next, err := h.Audit(ctx, "a", sid, &AuditAnchor{Revision: original.Revision, RecordDigest: original.RecordDigest})
	if err != nil || next.Revision != 2 {
		t.Fatal(next, err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	cold, err := newAuditEntry(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := h.audits.Load(sid)
	hot := value.(auditEntry)
	if cold.report != hot.report {
		t.Fatal("cold and incremental chains differ")
	}
	if !reflect.DeepEqual(cold.tip.record, hot.tip.record) || !bytes.Equal(cold.head.Blob.Data, hot.head.Blob.Data) {
		t.Fatal("cold and incremental evidence differs")
	}
}

func TestAuditRoomWaitHonorsCancellation(t *testing.T) {
	// Waiting for a busy room must remain cancellable.
	h, _, _, _, sid := setupAuditRiichi(t)
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	report, err := h.Audit(ctx, "a", sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	release, err := h.locks.acquire(ctx, "room:"+s.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	_, err = h.Audit(deadline, "a", sid, &AuditAnchor{Revision: 1, RecordDigest: report.RecordDigest})
	release()
	if err == nil {
		t.Fatal("blocked audit ignored context cancellation")
	}
}

func TestAuditCandidateHeaderIsPersistedShape(t *testing.T) {
	h, _, _, rid, sid := setupAuditRiichi(t)
	discardThroughHost(t, h, rid, sid)
	value, ok := h.auditCandidates.Load(sid)
	if !ok {
		t.Fatal("no candidate")
	}
	candidate := value.(auditEntry)
	raw, err := json.Marshal(candidate.head)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Session
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&decoded, candidate.head) {
		t.Fatal("candidate not normalized for persistence")
	}
	if len(candidate.head.History) != 0 || len(candidate.head.Deals) != 0 {
		t.Fatal("header retained complete history")
	}
	if candidate.tip.record.Input == nil || candidate.tip.record.Input.Kind != "player_action" {
		t.Fatal("candidate input not retained")
	}
}
