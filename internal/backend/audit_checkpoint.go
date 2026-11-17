package backend

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"

	"mahjong/internal/storage"

	"mahjong/pkg/fairness"
)

const checkpointVersion = "mahjong/audit-checkpoint/v1.0.0"

type auditCheckpoint = storage.AuditCheckpoint

// HostOption configures a host before it starts serving requests.
type HostOption func(*Host) error

// WithAuditCheckpointKey enables signed recovery checkpoints. Keep this key
// outside the database and reuse it across restarts; nil disables the feature.
func WithAuditCheckpointKey(key []byte) HostOption {
	owned := append([]byte(nil), key...)
	return func(h *Host) error {
		if len(owned) != 0 && len(owned) < 32 {
			return fail("INVALID_CHECKPOINT_KEY")
		}
		h.checkpointKey = append([]byte(nil), owned...)
		return nil
	}
}

func (h *Host) checkpointMAC(s *Session, digest string) ([]byte, error) {
	head := auditHead(s)
	data, err := json.Marshal(struct {
		Head         Session
		Deals        []fairness.Material
		RecordDigest string
	}{head, s.Deals, digest})
	if err != nil {
		return nil, fail("CORRUPT_STATE")
	}
	mac := hmac.New(sha256.New, h.checkpointKey)
	_, _ = mac.Write([]byte(checkpointVersion + "\n"))
	_, _ = mac.Write(data)
	return mac.Sum(nil), nil
}
func (h *Host) sealCheckpoint(s *Session, digest string) error {
	mac, err := h.checkpointMAC(s, digest)
	if err != nil {
		return err
	}
	s.Checkpoint = &auditCheckpoint{Version: checkpointVersion, RecordDigest: digest, MAC: hex.EncodeToString(mac)}
	return nil
}
func (h *Host) restoreCheckpoint(s *Session) (auditEntry, error) {
	cp := s.Checkpoint
	if cp.Version != checkpointVersion {
		return auditEntry{}, fail("CORRUPT_STATE")
	}
	expected, err := h.checkpointMAC(s, cp.RecordDigest)
	if err != nil {
		return auditEntry{}, err
	}
	actual, err := hex.DecodeString(cp.MAC)
	if err != nil || !hmac.Equal(expected, actual) {
		return auditEntry{}, fail("CORRUPT_STATE")
	}
	// Rebuild the record chain from every record; a valid MAC alone does not validate
	// historical bytes. Rule execution can be skipped only after both agree.
	entry, err := newAuditEntry(s, nil)
	if err != nil {
		return auditEntry{}, err
	}
	if entry.report.RecordDigest != cp.RecordDigest {
		return auditEntry{}, fail("CORRUPT_STATE")
	}
	return entry, nil
}

// Signing a candidate must not promote it before the atomic write succeeds.
func (h *Host) checkpointReport(s *Session) (AuditReport, error) {
	release, err := h.auditLocks.acquire(context.Background(), s.ID)
	if err != nil {
		return AuditReport{}, err
	}
	defer release()
	// New in-memory transitions may encode nil RawMessage as persisted null.
	// Normalize only the current head and new record, keeping the old prefix shared.
	head, err := cloneAuditValue(auditHead(s))
	if err != nil {
		return AuditReport{}, err
	}
	head.History = append([]Commit(nil), s.History...)
	if len(head.History) == 0 {
		return AuditReport{}, fail("CORRUPT_STATE")
	}
	last := len(head.History) - 1
	head.History[last], err = cloneAuditValue(head.History[last])
	if err != nil {
		return AuditReport{}, err
	}
	head.Deals = s.Deals
	s = &head
	for _, cache := range []*sync.Map{&h.audits, &h.auditCandidates} {
		if value, ok := cache.Load(s.ID); ok {
			entry := value.(auditEntry)
			if entry.report.Revision != s.Revision {
				continue
			}
			if !sameAuditHistoryFrom(s.History, entry.tip, auditHistoryCutoff(s, entry, true)) {
				return AuditReport{}, fail("CORRUPT_STATE")
			}
			matched, err := matchAuditHead(s, entry)
			if err != nil {
				return AuditReport{}, err
			}
			return matched.report, nil
		}
	}
	return AuditReport{}, fail("CORRUPT_STATE")
}
