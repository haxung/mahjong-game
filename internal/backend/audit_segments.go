package backend

import (
	"context"
	"sync"

	api "mahjong/pkg/engineapi"
)

func (h *Host) requireFullAuditLocked(sid string) {
	for _, cache := range []*sync.Map{&h.audits, &h.auditCandidates} {
		if value, ok := cache.Load(sid); ok {
			entry := value.(auditEntry)
			entry.fullRequired = true
			cache.Store(sid, entry)
		}
	}
}

func closesAuditSegment(record Commit) bool {
	for _, change := range record.Lifecycle {
		if change.Kind == "hand_ended" {
			return true
		}
	}
	return false
}

func auditHistoryCutoff(s *Session, entry auditEntry, live bool) uint64 {
	// Only trusted cache nodes can seal old history. A closing candidate and all
	// terminal/administrative states must still check every supplied record.
	if !live || entry.fullRequired || s.Status != "running" || entry.tip == nil || closesAuditSegment(entry.tip.record) {
		return 0
	}
	return entry.tip.sealedThrough
}

func scopedAuditReport(s *Session, entry auditEntry, live bool) AuditReport {
	report := entry.report
	if cutoff := auditHistoryCutoff(s, entry, live); cutoff > 0 {
		report.HistoryScope = "current_segment"
		report.CheckedFromRevision = cutoff + 1
	}
	return report
}

func closesTransitionSegment(t api.Transition) bool {
	return closesAuditSegment(Commit{Lifecycle: t.LifecycleChanges})
}

func (h *Host) latchAuditFailure(sid string, err error) {
	if code(err) != "CORRUPT_STATE" {
		return
	}
	release, lockErr := h.auditLocks.acquire(context.Background(), sid)
	if lockErr != nil {
		return
	}
	defer release()
	h.requireFullAuditLocked(sid)
}
func validateAuditSegments(s *Session, entry auditEntry) error {
	if s.StoredRevision == 0 {
		return nil
	}
	var nodes []*auditNode
	for node := entry.tip; node != nil; node = node.previous {
		if closesAuditSegment(node.record) {
			nodes = append(nodes, node)
		}
	}
	if len(nodes) != len(s.StoredSegments) {
		return fail("CORRUPT_STATE")
	}
	previousTo := uint64(0)
	root, err := auditChainRoot(s)
	if err != nil {
		return err
	}
	previousDigest := root
	for i := len(nodes) - 1; i >= 0; i-- {
		node := nodes[i]
		segment := s.StoredSegments[len(nodes)-1-i]
		if segment.Number != uint64(len(nodes)-i) || segment.FromStep != previousTo+1 || segment.ToStep != node.revision || segment.PreviousDigest != previousDigest || segment.RecordDigest != node.digest || segment.StateDigest != node.record.Digest {
			return fail("CORRUPT_STATE")
		}
		start := node
		found := false
		for start != nil && start.revision > previousTo {
			for _, life := range start.record.Lifecycle {
				if life.Kind == "hand_started" && life.Progress != nil {
					if segment.HandID != life.Progress.HandID || segment.HandStartStep != start.revision {
						return fail("CORRUPT_STATE")
					}
					found = true
					break
				}
			}
			if found {
				break
			}
			start = start.previous
		}
		if !found {
			return fail("CORRUPT_STATE")
		}
		previousTo = node.revision
		previousDigest = node.digest
	}
	return nil
}
