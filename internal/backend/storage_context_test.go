package backend

import (
	"context"

	"mahjong/internal/storage"
)

// Fault injection changes a returned database image without making append-only service writes mutable.
type contextFaultStore struct {
	storage.Store
	alter func(storage.Query, *storage.State)
}

func (s *contextFaultStore) Read(ctx context.Context, q storage.Query) (*storage.State, error) {
	state, err := s.Store.Read(ctx, q)
	if err != nil {
		return nil, err
	}
	s.alter(q, state)
	return state, nil
}
func injectSession(h *Host, value *Session) {
	snapshot := copyPersisted(value)
	h.store = &contextFaultStore{Store: h.store, alter: func(q storage.Query, state *storage.State) {
		row, ok := state.Sessions[snapshot.ID]
		if !ok || row.Value == nil {
			return
		}
		changed := copyPersisted(*snapshot)
		if len(row.Value.ServiceEvents) > len(changed.ServiceEvents) {
			changed.ServiceEvents = append(changed.ServiceEvents, copyPersisted(row.Value.ServiceEvents[len(changed.ServiceEvents):])...)
			changed.Status = row.Value.Status
			if changed.Status == "cancelled" {
				changed.Timers = nil
			}
		}
		if changed.StoredRecordDigest == "" {
			changed.StoredRecordDigest = row.Value.StoredRecordDigest
		}
		row.TotalSteps = changed.Revision
		row.TotalServices = uint64(len(changed.ServiceEvents))
		row.TotalDeals = uint64(len(changed.Deals))
		if q.HeadOnly || q.Scope == storage.RecordsScope {
			changed.History = nil
			changed.Deals = nil
			changed.ServiceEvents = nil
		} else {
			from := row.HistoryFrom
			if from <= uint64(len(changed.History)) {
				changed.History = changed.History[from:]
			}
		}
		row.Value = (*storage.Session)(&changed)
		state.Sessions[snapshot.ID] = row
	}}
}
