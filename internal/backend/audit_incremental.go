package backend

import (
	"encoding/json"
	"reflect"

	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

func cloneAuditValue[T any](value T) (T, error) {
	var out T
	data, err := json.Marshal(value)
	if err != nil {
		return out, fail("CORRUPT_STATE")
	}
	if json.Unmarshal(data, &out) != nil {
		return out, fail("CORRUPT_STATE")
	}
	return out, nil
}
func auditHead(s *Session) Session {
	head := *s
	head.StoredRecordDigest = ""
	head.StoredRevision = 0
	head.StoredHistoryFrom = 0
	head.StoredSegments = nil
	head.Checkpoint = nil
	head.History = nil
	head.Deals = nil
	return head
}
func auditChainHash(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fail("CORRUPT_STATE")
	}
	data, err = api.CanonicalJSON(data)
	if err != nil {
		return "", fail("CORRUPT_STATE")
	}
	return api.Digest(append([]byte(auditVersion+"\n"), data...)), nil
}
func auditChainRoot(s *Session) (string, error) {
	return auditChainHash(struct {
		SessionID, RoomID, Policy string
		Binding                   api.Binding
		Start                     api.StartRequest
		Members                   []Member
	}{s.ID, s.RoomID, s.VerificationPolicy, s.Binding, s.Start, s.Members})
}
func auditChainStep(previous string, record Commit, deals []fairness.Material) (string, error) {
	return auditChainHash(struct {
		Previous string
		Record   Commit
		Deals    []fairness.Material
	}{previous, record, deals})
}

// Cached records own their bytes; full checks compare them without re-encoding.
func sameAuditHistory(history []Commit, tip *auditNode) bool {
	return sameAuditHistoryFrom(history, tip, 0)
}
func sameAuditHistoryFrom(history []Commit, tip *auditNode, cutoff uint64) bool {
	if tip == nil {
		return len(history) == 0 && cutoff == 0
	}
	if uint64(len(history)) != tip.revision || cutoff > tip.revision {
		return false
	}
	for i := len(history) - 1; i >= int(cutoff); i-- {
		if tip == nil || !reflect.DeepEqual(history[i], tip.record) {
			return false
		}
		tip = tip.previous
	}
	return cutoff == 0 && tip == nil || cutoff > 0 && tip != nil && tip.revision == cutoff
}
func newAuditEntry(s *Session, parent *auditEntry) (auditEntry, error) {
	if s.Revision == 0 || s.Revision != uint64(len(s.History)) {
		return auditEntry{}, fail("CORRUPT_STATE")
	}
	head := auditHead(s)
	// The caller marks a consumed entropy request immediately after Handle. Its
	// candidate must describe the persisted shape, not the transient false flag.
	last := s.History[len(s.History)-1]
	if last.Input != nil && last.Input.Entropy != nil {
		head.SeenEntropy = make(map[string]bool, len(s.SeenEntropy)+1)
		for k, v := range s.SeenEntropy {
			head.SeenEntropy[k] = v
		}
		head.SeenEntropy[last.Input.Entropy.RequestID] = true
	}
	frozen, err := cloneAuditValue(head)
	if err != nil {
		return auditEntry{}, err
	}
	deals, err := cloneAuditValue(s.Deals)
	if err != nil {
		return auditEntry{}, err
	}
	var tip *auditNode
	var previous string
	start := 0
	if parent != nil {
		tip = parent.tip
		previous = tip.digest
		start = int(tip.revision)
		if s.Revision != tip.revision+1 {
			return auditEntry{}, fail("CORRUPT_STATE")
		}
	} else {
		previous, err = auditChainRoot(s)
		if err != nil {
			return auditEntry{}, err
		}
	}
	for i := start; i < len(s.History); i++ {
		record, err := cloneAuditValue(s.History[i])
		if err != nil {
			return auditEntry{}, err
		}
		var material []fairness.Material
		for _, deal := range deals {
			if deal.Commitment.Context.PreviousRevision == uint64(i) {
				material = append(material, deal)
			}
		}
		hash, err := auditChainStep(previous, record, material)
		if err != nil {
			return auditEntry{}, err
		}
		sealed := uint64(0)
		if tip != nil {
			sealed = tip.sealedThrough
		}
		if closesAuditSegment(record) {
			sealed = uint64(i + 1)
		}
		tip = &auditNode{previous: tip, record: record, revision: uint64(i + 1), digest: hash, sealedThrough: sealed}
		previous = hash
	}
	return auditEntry{head: &frozen, deals: deals, tip: tip, ended: s.Status == "ended", report: AuditReport{Version: auditVersion, SessionID: s.ID, Revision: s.Revision, StateDigest: s.Blob.Digest, RecordDigest: tip.digest, HistoryScope: "session", CheckedFromRevision: 1}}, nil
}
func matchAuditHead(s *Session, entry auditEntry) (auditEntry, error) {
	bad := func() (auditEntry, error) { return auditEntry{}, fail("CORRUPT_STATE") }
	if !auditStatus(entry.ended, s.Status) {
		return bad()
	}
	if err := validateServiceEvents(s, entry.ended); err != nil {
		return auditEntry{}, err
	}
	head := auditHead(s)
	expected := *entry.head
	if len(s.ServiceEvents) < len(expected.ServiceEvents) || len(expected.ServiceEvents) > 0 && !reflect.DeepEqual(s.ServiceEvents[:len(expected.ServiceEvents)], expected.ServiceEvents) {
		return bad()
	}
	if s.Status == "cancelled" {
		if len(s.Timers) != 0 {
			return bad()
		}
	} else if !reflect.DeepEqual(s.Timers, expected.Timers) {
		return bad()
	}
	prepared := false
	if !reflect.DeepEqual(s.Deals, entry.deals) || s.PendingDeal != expected.PendingDeal {
		if expected.PendingDeal != "" || s.PendingDeal == "" || len(s.Deals) != len(entry.deals)+1 || !reflect.DeepEqual(s.Deals[:len(entry.deals)], entry.deals) {
			return bad()
		}
		request := s.Runtime.Entropy
		last := s.Deals[len(s.Deals)-1]
		if request == nil || request.HandID != s.PendingDeal || last.Commitment.Context.HandID != s.PendingDeal || last.Commitment.Context.RequestID != request.ID || len(last.Seed) != request.Size {
			return bad()
		}
		if err := validateFairness(s); err != nil {
			return auditEntry{}, err
		}
		prepared = true
	}
	head.Status = expected.Status
	head.Timers = expected.Timers
	head.ServiceEvents = expected.ServiceEvents
	head.PendingDeal = expected.PendingDeal
	if !reflect.DeepEqual(&head, entry.head) {
		return bad()
	}
	if prepared || s.Status != expected.Status || !reflect.DeepEqual(s.ServiceEvents, expected.ServiceEvents) {
		frozen, err := cloneAuditValue(auditHead(s))
		if err != nil {
			return auditEntry{}, err
		}
		entry.head = &frozen
		if prepared {
			entry.deals, err = cloneAuditValue(s.Deals)
			if err != nil {
				return auditEntry{}, err
			}
		}
	}
	return entry, nil
}
