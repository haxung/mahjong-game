package backend

import (
	"os"
	"testing"

	"mahjong/internal/storage/postgres"
	"mahjong/internal/testengine"
)

func TestPostgresRoundTrip(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL absent; requires disposable PostgreSQL database")
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if _, err = store.DB.ExecContext(ctx, "TRUNCATE command_receipts,user_claims,room_codes,room_code_pools,match_tickets,match_reservations,match_pools,room_members,rooms,sessions CASCADE"); err != nil {
		t.Fatal(err)
	}
	h, rid, sid := setup(t, &testengine.Engine{ID: "pg"}, store)
	mustOK(t, action(h, "alice", rid, sid, "d0", "pg-action"))
	restored, err := New(store, &testengine.Engine{ID: "pg"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := restored.Replay(ctx, "alice", sid, 1)
	if err != nil || len(v.Observation.Public) == 0 {
		t.Fatal(err)
	}
}
