package backend

import (
	"context"
	"testing"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
)

func TestScopedReadRejectsSameRevisionStateTamperingAndRollback(t *testing.T) {
	h, _, _, rid, sid := setupAuditRiichi(t)
	if _, err := h.Snapshot(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	original := copyPersisted(data.Sessions[sid])
	baseStore := h.store
	account := data.Sessions[sid].Accounts["0"]
	account.Balance++
	data.Sessions[sid].Accounts["0"] = account
	injectSession(h, data.Sessions[sid])
	if _, err = h.Snapshot(ctx, "a"); code(err) != "CORRUPT_STATE" {
		t.Fatal("same-version byte change hidden", err)
	}
	h.store = baseStore
	if _, err = h.Snapshot(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	discardThroughHost(t, h, rid, sid)
	if _, err = h.Snapshot(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	injectSession(h, original)
	if _, err = h.Snapshot(ctx, "a"); code(err) != "CORRUPT_STATE" {
		t.Fatal("rollback hidden by row revision", err)
	}
}

type observedStore struct {
	storage.Store
	queries      []storage.Query
	transactions []storage.Transaction
}

func (s *observedStore) Read(ctx context.Context, q storage.Query) (*storage.State, error) {
	s.queries = append(s.queries, q)
	return s.Store.Read(ctx, q)
}
func (s *observedStore) Commit(ctx context.Context, tx storage.Transaction) error {
	s.transactions = append(s.transactions, tx)
	return s.Store.Commit(ctx, tx)
}
func TestRoomCommandReadsOnlyRelatedSessionAndAppendsOneCommit(t *testing.T) {
	store := &observedStore{Store: &memory.Store{}}
	h, err := New(store, &testengine.Engine{ID: "scoped"})
	if err != nil {
		t.Fatal(err)
	}
	a, as := roomFor(t, h, "scoped", "a", "b")
	_, bs := roomFor(t, h, "scoped", "c", "d")
	h.store = &contextFaultStore{Store: store, alter: func(_ storage.Query, state *storage.State) {
		if row, ok := state.Sessions[bs]; ok && row.Value != nil {
			row.Value.Blob.Data = []byte("broken")
			state.Sessions[bs] = row
		}
	}}
	store.queries = nil
	store.transactions = nil
	mustOK(t, action(h, "a", a, as, "d0", "one"))
	for _, query := range store.queries {
		if query.Scope == storage.RecoveryScope || query.SessionID == bs {
			t.Fatal("unrelated history queried", query)
		}
	}
	found := false
	for _, tx := range store.transactions {
		for _, change := range tx.Sessions {
			if change.ID == as {
				found = true
				if change.ExpectedStep != 1 || len(change.Commits) != 1 || len(change.Head.History) != 0 {
					t.Fatal("whole history rewritten", change.ExpectedStep, len(change.Commits))
				}
			}
		}
	}
	if !found {
		t.Fatal("no append committed")
	}
	if _, err = h.Replay(ctx, "c", bs, 0); code(err) != "CORRUPT_STATE" {
		t.Fatal("target corruption accepted", err)
	}
}
