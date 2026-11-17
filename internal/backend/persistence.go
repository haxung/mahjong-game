package backend

import (
	"context"
	"reflect"
	"strings"
	"time"

	"mahjong/internal/storage"
	"mahjong/pkg/fairness"
)

type snapshot struct{ state *storage.State }

func (h *Host) readContext(ctx context.Context, q storage.Query) (*snapshot, *Data, error) {
	if h.now != nil {
		q.At = h.now().UTC()
	}
	state, err := h.store.Read(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	if err = storage.ValidateContext(state); err != nil {
		return nil, nil, err
	}
	data := &Data{}
	data.init()
	for id, row := range state.Rooms {
		if row.Value != nil {
			data.Rooms[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Tickets {
		if row.Value != nil {
			data.Tickets[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Reservations {
		if row.Value != nil {
			data.Reservations[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Codes {
		if row.Value != nil {
			data.RoomCodes[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.CodePools {
		if row.Value != nil {
			data.CodePools[id] = copyPersisted(row.Value)
		}
	}
	for key, row := range state.Receipts {
		if row.Value != nil {
			data.Receipts[key.UserID+"\x00"+key.RequestID] = copyPersisted(*row.Value)
		}
	}
	for id, row := range state.Sessions {
		if row.Value == nil {
			continue
		}
		owned := *row.Value
		value := (*Session)(&owned)
		value.StoredRevision = row.Revision
		value.StoredHistoryFrom = row.HistoryFrom
		value.StoredSegments = row.Segments
		if value.ID != id || q.Scope != storage.RecordsScope && value.Revision > 0 && value.StoredRecordDigest == "" {
			return nil, nil, fail("CORRUPT_STATE")
		}
		if !q.HeadOnly && q.Scope != storage.RecordsScope {
			if row.HistoryFrom > 0 {
				cached, ok := h.audits.Load(id)
				if !ok {
					return nil, nil, fail("CORRUPT_STATE")
				}
				tip := cached.(auditEntry).tip
				history := make([]Commit, int(row.HistoryFrom)+len(value.History))
				copy(history[row.HistoryFrom:], value.History)
				for tip != nil && tip.revision > row.HistoryFrom {
					tip = tip.previous
				}
				for i := int(row.HistoryFrom) - 1; i >= 0; i-- {
					if tip == nil || tip.revision != uint64(i+1) {
						return nil, nil, fail("CORRUPT_STATE")
					}
					history[i] = tip.record
					tip = tip.previous
				}
				value.History = history
			}
			combined := row
			combined.Value = (*storage.Session)(value)
			combined.HistoryFrom = 0
			if err = storage.ValidateSessionProjection(combined); err != nil {
				h.latchAuditFailure(id, err)
				return nil, nil, err
			}
			if value.Status != "running" || len(value.History) > 0 && closesAuditSegment(value.History[len(value.History)-1]) {
				if row.HistoryFrom > 0 {
					q.HistoryFrom = 0
					return h.readContext(ctx, q)
				}
			}
		}
		data.Sessions[id] = cloneSession(value)
		if room := data.Rooms[value.RoomID]; room != nil && room.SessionID == id {
			h.roomSessions.Store(value.RoomID, id)
		}
	}
	if err = validateRoomCodeRefs(data, state.Complete); err != nil {
		return nil, nil, err
	}
	return &snapshot{state: state}, data, nil
}
func cloneSession(s *Session) *Session {
	head := storage.SessionHead((*storage.Session)(s))
	value := Session(copyPersisted(head))
	value.History = append([]Commit(nil), s.History...)
	value.Deals = copyPersisted(s.Deals)
	value.ServiceEvents = copyPersisted(s.ServiceEvents)
	value.Accounts = copyPersisted(s.Accounts)
	value.Batches = copyPersisted(s.Batches)
	value.SeenDecisions = copyPersisted(s.SeenDecisions)
	value.SeenEntropy = copyPersisted(s.SeenEntropy)
	value.SeenContinue = copyPersisted(s.SeenContinue)
	return &value
}
func cloneData(d *Data) *Data {
	out := &Data{}
	out.init()
	out.Rooms = copyPersisted(d.Rooms)
	out.Tickets = copyPersisted(d.Tickets)
	out.Reservations = copyPersisted(d.Reservations)
	out.RoomCodes = copyPersisted(d.RoomCodes)
	out.CodePools = copyPersisted(d.CodePools)
	out.Receipts = copyPersisted(d.Receipts)
	for id, s := range d.Sessions {
		out.Sessions[id] = cloneSession(s)
	}
	return out
}
func (h *Host) roomQuery(roomID string, headOnly bool) storage.Query {
	q := storage.Query{Scope: storage.RoomScope, RoomID: roomID, HeadOnly: headOnly}
	if headOnly {
		return q
	}
	if sid, ok := h.roomSessions.Load(roomID); ok {
		if cached, exists := h.audits.Load(sid.(string)); exists {
			entry := cached.(auditEntry)
			if !entry.fullRequired && entry.head.Status == "running" && entry.tip != nil && !closesAuditSegment(entry.tip.record) {
				q.HistorySessionID = sid.(string)
				q.HistoryFrom = entry.tip.sealedThrough
			}
		}
	}
	return q
}
func (h *Host) readRoom(ctx context.Context, roomID string) (*snapshot, *Data, error) {
	return h.readContext(ctx, h.roomQuery(roomID, false))
}
func (h *Host) readRoomHead(ctx context.Context, roomID string) (*snapshot, *Data, error) {
	return h.readContext(ctx, h.roomQuery(roomID, true))
}
func (h *Host) loadRoom(ctx context.Context, roomID string, _ bool) (*snapshot, *Data, error) {
	return h.readRoom(ctx, roomID)
}
func (h *Host) load(ctx context.Context) (*snapshot, *Data, error) {
	all := storage.NewState()
	all.Complete = true
	for after := ""; ; {
		base, _, err := h.readContext(ctx, storage.Query{Scope: storage.RecoveryScope, After: after, Limit: 256})
		if err != nil {
			return nil, nil, err
		}
		mergeState(all, base.state)
		if base.state.Next == "" {
			break
		}
		after = base.state.Next
	}
	return h.contextFromState(all)
}
func (h *Host) contextFromState(state *storage.State) (*snapshot, *Data, error) {
	d := &Data{}
	d.init()
	for id, row := range state.Rooms {
		if row.Value != nil {
			d.Rooms[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Tickets {
		if row.Value != nil {
			d.Tickets[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Reservations {
		if row.Value != nil {
			d.Reservations[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Codes {
		if row.Value != nil {
			d.RoomCodes[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.CodePools {
		if row.Value != nil {
			d.CodePools[id] = copyPersisted(row.Value)
		}
	}
	for id, row := range state.Sessions {
		if row.Value != nil {
			value := cloneSession((*Session)(row.Value))
			value.StoredRevision = row.Revision
			value.StoredHistoryFrom = row.HistoryFrom
			value.StoredSegments = row.Segments
			if value.ID != id || value.Revision > 0 && value.StoredRecordDigest == "" {
				return nil, nil, fail("CORRUPT_STATE")
			}
			if err := storage.RebuildIndexes((*storage.Session)(value)); err != nil {
				return nil, nil, err
			}
			d.Sessions[id] = value
		}
	}
	for key, row := range state.Receipts {
		if row.Value != nil {
			d.Receipts[key.UserID+"\x00"+key.RequestID] = copyPersisted(*row.Value)
		}
	}
	return &snapshot{state: state}, d, validateRoomCodeRefs(d, state.Complete)
}
func mergeState(a, b *storage.State) {
	for k, v := range b.Rooms {
		a.Rooms[k] = v
	}
	for k, v := range b.Sessions {
		a.Sessions[k] = v
	}
	for k, v := range b.Tickets {
		a.Tickets[k] = v
	}
	for k, v := range b.Reservations {
		a.Reservations[k] = v
	}
	for k, v := range b.Claims {
		a.Claims[k] = v
	}
	for k, v := range b.Codes {
		a.Codes[k] = v
	}
	for k, v := range b.CodePools {
		a.CodePools[k] = v
	}
	for k, v := range b.Pools {
		a.Pools[k] = v
	}
	for k, v := range b.Receipts {
		a.Receipts[k] = v
	}
}
func changed[T any](original map[string]storage.Row[T], current map[string]*T) []storage.Change[T] {
	var changes []storage.Change[T]
	for id, value := range current {
		old := original[id]
		if !storage.SameJSON(old.Value, value) {
			changes = append(changes, storage.Change[T]{ID: id, Expected: old.Revision, Value: value})
		}
	}
	for id, old := range original {
		if old.Value != nil && current[id] == nil {
			changes = append(changes, storage.Change[T]{ID: id, Expected: old.Revision})
		}
	}
	return changes
}
func (h *Host) save(ctx context.Context, base *snapshot, d *Data) error {
	h.releaseRoomCodes(d, h.now().UTC())
	if err := validateRoomCodeRefs(d, base.state.Complete); err != nil {
		return err
	}
	tx := storage.Transaction{At: h.now().UTC()}
	tx.Rooms = changed(base.state.Rooms, d.Rooms)
	tx.Tickets = changed(base.state.Tickets, d.Tickets)
	tx.Reservations = changed(base.state.Reservations, d.Reservations)
	tx.Codes = changed(base.state.Codes, d.RoomCodes)
	tx.CodePools = changed(base.state.CodePools, d.CodePools)
	for i := range tx.Tickets {
		if old := base.state.Tickets[tx.Tickets[i].ID].Value; old != nil {
			tx.Tickets[i].ExpectedIdentity = old.ID
		}
	}
	claims := map[string]*storage.Claim{}
	for user := range base.state.Claims {
		claims[user] = &storage.Claim{}
	}
	for _, room := range d.Rooms {
		if room.Status == "closed" {
			continue
		}
		for _, m := range room.Members {
			if claim := claims[m.User]; claim != nil && (claim.RoomID != "" || claim.TicketID != "") {
				return fail("CORRUPT_STATE")
			}
			claims[m.User] = &storage.Claim{RoomID: room.ID}
		}
	}
	for user, ticket := range d.Tickets {
		if claim := claims[user]; claim != nil && (claim.RoomID != "" || claim.TicketID != "") {
			return fail("CORRUPT_STATE")
		}
		claims[user] = &storage.Claim{TicketID: ticket.ID}
	}
	tx.Claims = changed(base.state.Claims, claims)
	for key, value := range d.Receipts {
		user, request, ok := strings.Cut(key, "\x00")
		if !ok {
			return storage.ErrInvalidMutation
		}
		id := storage.ReceiptKey{UserID: user, RequestID: request}
		if old := base.state.Receipts[id]; old.Value == nil {
			tx.Receipts = append(tx.Receipts, storage.ReceiptChange{Key: id, Value: value})
		} else if !storage.SameJSON(old.Value, &value) {
			return storage.ErrConflict
		}
	}
	poolsChanged := len(tx.Tickets) > 0 || len(tx.Reservations) > 0
	if poolsChanged {
		for id, row := range base.state.Pools {
			if row.Value != nil {
				tx.Pools = append(tx.Pools, storage.Change[storage.MatchPool]{ID: id, Expected: row.Revision, Value: row.Value})
			}
		}
	}
	for id, s := range d.Sessions {
		original := base.state.Sessions[id]
		if s.Revision != uint64(len(s.History)) || original.TotalSteps > s.Revision || original.TotalServices > uint64(len(s.ServiceEvents)) || original.TotalDeals > uint64(len(s.Deals)) {
			return fail("CORRUPT_STATE")
		}
		if original.Value != nil {
			from := original.HistoryFrom
			if original.TotalSteps > from && !reflect.DeepEqual(original.Value.History, s.History[from:original.TotalSteps]) || original.TotalServices > 0 && !reflect.DeepEqual(original.Value.ServiceEvents, s.ServiceEvents[:original.TotalServices]) || original.TotalDeals > 0 && !reflect.DeepEqual(original.Value.Deals, s.Deals[:original.TotalDeals]) {
				return fail("CORRUPT_STATE")
			}
		}
		head := storage.SessionHead((*storage.Session)(s))
		if original.Value != nil && storage.SameJSON(storage.SessionHead(original.Value), head) && reflect.DeepEqual(original.Value.Accounts, s.Accounts) && (storage.MaterialPending((*storage.Session)(s)) || original.WakeAt.Equal(h.nextWake(s))) && original.TotalSteps == s.Revision && original.TotalServices == uint64(len(s.ServiceEvents)) && original.TotalDeals == uint64(len(s.Deals)) {
			continue
		}
		if len(h.checkpointKey) > 0 && s.Revision > 0 {
			report, err := h.checkpointReport(s)
			if err != nil {
				s.Checkpoint = nil
			} else if err = h.sealCheckpoint(s, report.RecordDigest); err != nil {
				return err
			}
			head = storage.SessionHead((*storage.Session)(s))
		}
		head.Accounts = s.Accounts
		change := storage.SessionChange{ID: id, Expected: original.Revision, ExpectedStep: original.TotalSteps, ExpectedServices: original.TotalServices, ExpectedDeals: original.TotalDeals, Head: head, NextWakeAt: h.nextWake(s), Commits: s.History[original.TotalSteps:], Services: s.ServiceEvents[original.TotalServices:], Deals: s.Deals[original.TotalDeals:]}
		previous := ""
		if original.Value != nil {
			previous = original.Value.StoredRecordDigest
		}
		if previous == "" {
			var err error
			previous, err = auditChainRoot(s)
			if err != nil {
				return err
			}
		}
		lastTo := uint64(0)
		segmentNumber := uint64(0)
		handStart := uint64(0)
		handID := ""
		if len(original.Segments) > 0 {
			last := original.Segments[len(original.Segments)-1]
			lastTo = last.ToStep
			segmentNumber = last.Number
		}
		for _, hand := range original.Hands {
			if hand.EndStep == 0 {
				handStart = hand.StartStep
				handID = hand.ID
			}
		}
		segmentPrevious := previous
		if lastTo < original.TotalSteps {
			if lastTo == 0 {
				var err error
				segmentPrevious, err = auditChainRoot(s)
				if err != nil {
					return err
				}
			} else {
				segmentPrevious = original.Segments[len(original.Segments)-1].RecordDigest
			}
		}
		for i, record := range change.Commits {
			step := original.TotalSteps + uint64(i+1)
			var material []fairness.Material
			for _, deal := range s.Deals {
				if deal.Commitment.Context.PreviousRevision == step-1 {
					material = append(material, deal)
				}
			}
			var err error
			previous, err = auditChainStep(previous, record, material)
			if err != nil {
				return err
			}
			for _, life := range record.Lifecycle {
				if life.Kind == "hand_started" && life.Progress != nil {
					handID = life.Progress.HandID
					handStart = step
				}
				if life.Kind == "hand_ended" {
					segmentNumber++
					change.Segments = append(change.Segments, storage.AuditSegment{Number: segmentNumber, HandID: handID, FromStep: lastTo + 1, HandStartStep: handStart, ToStep: step, PreviousDigest: segmentPrevious, RecordDigest: previous, StateDigest: record.Digest})
					lastTo = step
					segmentPrevious = previous
					handID = ""
					handStart = 0
				}
			}
		}
		if s.Revision > 0 {
			change.RecordDigest = previous
		}
		tx.Sessions = append(tx.Sessions, change)
	}
	if len(tx.Rooms)+len(tx.Tickets)+len(tx.Reservations)+len(tx.Codes)+len(tx.CodePools)+len(tx.Claims)+len(tx.Receipts)+len(tx.Sessions) == 0 {
		return nil
	}
	if err := h.store.Commit(ctx, tx); err != nil {
		return err
	}
	for _, change := range tx.Rooms {
		if change.Value == nil || change.Value.SessionID == "" {
			h.roomSessions.Delete(change.ID)
		} else {
			h.roomSessions.Store(change.ID, change.Value.SessionID)
		}
	}
	return nil
}
func (h *Host) initialize(ctx context.Context) error {
	_, _, err := h.readContext(ctx, storage.Query{Scope: storage.ScheduleScope, IncludeIdle: true, HeadOnly: true})
	return err
}

func (h *Host) commandQuery(ctx context.Context, user string, request Request) (storage.Query, error) {
	query := h.roomQuery(request.RoomID, false)
	query.Scope = storage.CommandScope
	query.UserID = user
	query.RequestID = request.ID
	query.JoinCode = request.JoinCode
	if request.Type == "room.create" {
		query.CodeLength = h.roomCodes.IssueLength
	}
	if request.Type == "match.join" {
		binding, err := h.binding(request.Engine, request.Config)
		if err != nil {
			return query, err
		}
		query.PoolID = fingerprint(binding)
		query.PoolBinding = &binding
	}
	if request.Type == "match.cancel" || request.Type == "match.confirm" {
		_, data, err := h.readContext(ctx, storage.Query{Scope: storage.UserScope, UserID: user})
		if err != nil {
			return query, err
		}
		if ticket := data.Tickets[user]; ticket != nil {
			query.PoolID = fingerprint(ticket.Binding)
			query.PoolBinding = &ticket.Binding
		}
	}
	return query, nil
}
func (h *Host) nextWake(s *Session) time.Time {
	if storage.MaterialPending((*storage.Session)(s)) {
		return h.now().UTC()
	}
	if s.Status != "running" {
		return time.Time{}
	}
	var wake time.Time
	for _, timer := range s.Timers {
		at := timer.Deadline
		if wake.IsZero() || at.Before(wake) {
			wake = at
		}
		for _, decision := range s.Runtime.Decisions {
			if timer.Kind != "decision" || timer.ID != decision.ID {
				continue
			}
			for _, actor := range decision.Actors {
				for _, member := range s.Members {
					if member.Seat == actor && member.Bot != "" {
						duration, ok := duration(decision.DeadlineClass)
						if ok {
							at = timer.Deadline.Add(-duration).Add(h.botDelay)
							if wake.IsZero() || at.Before(wake) {
								wake = at
							}
						}
					}
				}
			}
		}
	}
	return wake
}

// A full check must fetch omitted old bytes, not re-certify their cached substitutes.
func (h *Host) completeAuditHistory(s *Session) (*Session, error) {
	if s.StoredHistoryFrom == 0 {
		return s, nil
	}
	state, err := h.store.Read(context.Background(), storage.Query{Scope: storage.SessionScope, SessionID: s.ID})
	if err != nil {
		return nil, err
	}
	row := state.Sessions[s.ID]
	if row.Value == nil || row.Revision != s.StoredRevision {
		return nil, storage.ErrConflict
	}
	if uint64(len(row.Value.History)) < s.StoredHistoryFrom {
		return nil, fail("CORRUPT_STATE")
	}
	if err = storage.ValidateSessionProjection(row); err != nil {
		return nil, err
	}
	value := *s
	value.History = append([]Commit(nil), s.History...)
	copy(value.History[:s.StoredHistoryFrom], row.Value.History[:s.StoredHistoryFrom])
	value.StoredHistoryFrom = 0
	return &value, nil
}
