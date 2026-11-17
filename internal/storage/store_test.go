package storage_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	api "mahjong/pkg/engineapi"
)

func stores(t *testing.T, run func(*testing.T, storage.Store)) {
	t.Helper()
	t.Run("memory", func(t *testing.T) { run(t, &memory.Store{}) })
	t.Run("sqlite", func(t *testing.T) {
		s, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "state.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		run(t, s)
	})
}
func roomTx(room, user string) storage.Transaction {
	return storage.Transaction{At: time.Unix(1000, 0), Rooms: []storage.Change[storage.Room]{{ID: room, Value: &storage.Room{ID: room, Host: user, Kind: "match", Status: "waiting", VerificationPolicy: "participants", Members: []storage.Member{{User: user, Seat: "0"}}}}}, Claims: []storage.Change[storage.Claim]{{ID: user, Value: &storage.Claim{RoomID: room}}}}
}
func TestScopedStoreOwnershipAndCAS(t *testing.T) {
	stores(t, func(t *testing.T, s storage.Store) {
		ctx := context.Background()
		tx := roomTx("a", "u")
		if err := s.Commit(ctx, tx); err != nil {
			t.Fatal(err)
		}
		tx.Rooms[0].Value.Members[0].User = "altered"
		state, err := s.Read(ctx, storage.Query{Scope: storage.RoomScope, RoomID: "a"})
		if err != nil {
			t.Fatal(err)
		}
		if state.Rooms["a"].Value.Members[0].User != "u" {
			t.Fatal("caller mutation escaped into store")
		}
		state.Rooms["a"].Value.Members[0].User = "modified read"
		state, err = s.Read(ctx, storage.Query{Scope: storage.RoomScope, RoomID: "a"})
		if err != nil {
			t.Fatal(err)
		}
		if state.Rooms["a"].Value.Members[0].User != "u" {
			t.Fatal("read aliases store")
		}
		if err = s.Commit(ctx, roomTx("a", "other")); !errors.Is(err, storage.ErrConflict) {
			t.Fatal("stale write accepted", err)
		}
		if err = s.Commit(ctx, roomTx("b", "v")); err != nil {
			t.Fatal("independent room blocked", err)
		}
		selected, err := s.Read(ctx, storage.Query{Scope: storage.UserScope, UserID: "u"})
		if err != nil {
			t.Fatal(err)
		}
		if len(selected.Rooms) != 1 || selected.Rooms["b"].Value != nil {
			t.Fatal("user scope leaked another room")
		}
		cancel, stop := context.WithCancel(ctx)
		stop()
		if _, err = s.Read(cancel, storage.Query{Scope: storage.RoomScope, RoomID: "a"}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err = s.Commit(cancel, roomTx("c", "z")); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}
func TestAtomicRollbackAndVacantClaimFence(t *testing.T) {
	stores(t, func(t *testing.T, s storage.Store) {
		ctx := context.Background()
		if err := s.Commit(ctx, roomTx("a", "u")); err != nil {
			t.Fatal(err)
		}
		bad := roomTx("b", "v")
		bad.Claims = append(bad.Claims, storage.Change[storage.Claim]{ID: "u", Expected: 0, Value: &storage.Claim{RoomID: "b"}})
		if err := s.Commit(ctx, bad); !errors.Is(err, storage.ErrConflict) {
			t.Fatal("missing claim CAS", err)
		}
		state, err := s.Read(ctx, storage.Query{Scope: storage.RoomScope, RoomID: "b"})
		if err != nil || state.Rooms["b"].Value != nil {
			t.Fatal("partial room survived rollback", err)
		}
		close := storage.Transaction{At: time.Unix(1001, 0), Rooms: []storage.Change[storage.Room]{{ID: "a", Expected: 1}}, Claims: []storage.Change[storage.Claim]{{ID: "u", Expected: 1, Value: &storage.Claim{}}}}
		if err = s.Commit(ctx, close); err != nil {
			t.Fatal(err)
		}
		stale := roomTx("c", "u")
		stale.Claims[0].Expected = 0
		if err = s.Commit(ctx, stale); !errors.Is(err, storage.ErrConflict) {
			t.Fatal("claim revision reused", err)
		}
		stale.Claims[0].Expected = 2
		if err = s.Commit(ctx, stale); err != nil {
			t.Fatal("vacant claim could not be reused", err)
		}
	})
}
func TestSQLiteRestartAndConcurrentRoomCAS(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "space & ?.sqlite")
	first, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Commit(ctx, roomTx("a", "u")); err != nil {
		t.Fatal(err)
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	state, err := a.Read(ctx, storage.Query{Scope: storage.RoomScope, RoomID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 24)
	for i := range 24 {
		wg.Go(func() {
			s := a
			if i%2 == 0 {
				s = b
			}
			room := *state.Rooms["a"].Value
			room.Members = append([]storage.Member(nil), room.Members...)
			room.Members[0].Ready = true
			results <- s.Commit(ctx, storage.Transaction{At: time.Unix(1001, 0), Rooms: []storage.Change[storage.Room]{{ID: "a", Expected: 1, Value: &room}}})
		})
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		if err == nil {
			wins++
		} else if !errors.Is(err, storage.ErrConflict) {
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatal("non-atomic CAS", wins)
	}
}

func TestIndexedTimestampKeepsNanosecondDeadline(t *testing.T) {
	stores(t, func(t *testing.T, s storage.Store) {
		at := time.Date(2026, 11, 9, 12, 0, 0, 123456789, time.FixedZone("local", 8*3600))
		tx := roomTx("time", "u")
		tx.Rooms[0].Value.Continuation = &storage.Continuation{ID: "barrier", Deadline: at}
		if err := s.Commit(context.Background(), tx); err != nil {
			t.Fatal(err)
		}
		state, err := s.Read(context.Background(), storage.Query{Scope: storage.RoomScope, RoomID: "time"})
		if err != nil {
			t.Fatal(err)
		}
		if !state.Rooms["time"].Value.Continuation.Deadline.Equal(at) {
			t.Fatal("deadline lost precision")
		}
		for _, delta := range []time.Duration{-1, 0, 1} {
			state, err = s.Read(context.Background(), storage.Query{Scope: storage.ScheduleScope, At: at.Add(delta)})
			if err != nil {
				t.Fatal(err)
			}
			if (state.Rooms["time"].Value != nil) != (delta >= 0) {
				t.Fatal("deadline boundary", delta)
			}
		}
		bad := roomTx("bad-time", "v")
		bad.At = time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)
		if err = s.Commit(context.Background(), bad); !errors.Is(err, storage.ErrInvalidMutation) {
			t.Fatal("unrepresentable timestamp accepted", err)
		}
	})
}

func TestPreparedFirstDealIsScheduledEvenAfterClockRollback(t *testing.T) {
	stores(t, func(t *testing.T, s storage.Store) {
		tx := roomTx("preparing-room", "u")
		tx.Rooms[0].Value.SessionID = "preparing-session"
		tx.Rooms[0].Value.Status = "running"
		tx.Sessions = []storage.SessionChange{{ID: "preparing-session", NextWakeAt: tx.At, Head: storage.Session{ID: "preparing-session", RoomID: "preparing-room", Status: "preparing", PendingDeal: "first-hand", VerificationPolicy: "participants", Members: tx.Rooms[0].Value.Members, Accounts: map[string]api.Account{}}}}
		if err := s.Commit(context.Background(), tx); err != nil {
			t.Fatal(err)
		}
		state, err := s.Read(context.Background(), storage.Query{Scope: storage.ScheduleScope, At: tx.At.Add(-time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if state.Rooms["preparing-room"].Value == nil {
			t.Fatal("prepared first deal was skipped until the idle sweep")
		}
	})
}
