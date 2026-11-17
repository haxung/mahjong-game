package backend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
)

func createCodeRoom(t *testing.T, h *Host, user string) Room {
	t.Helper()
	out := h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "codes"})
	mustOK(t, out)
	var r Room
	if err := json.Unmarshal(out.Data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRoomCodesFreshPriorityPersistenceAndExpansion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codes.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	e := &testengine.Engine{ID: "codes"}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	first := createCodeRoom(t, h, "alice")
	parsed, err := uuid.Parse(first.ID)
	if err != nil || parsed.Version() != 7 || first.Kind != RoomFriend || len(first.JoinCode) != 6 {
		t.Fatal(first, err)
	}
	preview, err := h.ResolveRoom(ctx, "bob", first.JoinCode)
	if err != nil || preview.RoomID != first.ID || !preview.Joinable {
		t.Fatal(preview, err)
	}
	for _, q := range []Request{
		{RoomID: first.ID}, {RoomID: first.ID, JoinCode: "1234"}, {RoomID: "other", JoinCode: first.JoinCode},
	} {
		q.Protocol = "v1.0.0"
		q.ID = id()
		q.Type = "room.join"
		if got := h.Do(ctx, "bob", q); got.Code == "OK" {
			t.Fatal("invalid binding joined", got)
		}
	}
	mustOK(t, command(h, "alice", "room.leave", first.ID))
	if _, err := h.ResolveRoom(ctx, "bob", first.JoinCode); code(err) != "ROOM_NOT_FOUND" {
		t.Fatal(err)
	}
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	deadline := d.RoomCodes[first.JoinCode].ReusableAt
	if !deadline.Equal(now.Add(24 * time.Hour)) {
		t.Fatal("wrong cooldown", deadline)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	h, err = New(reopened, e)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(48 * time.Hour)
	h.now = func() time.Time { return now }
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	next := createCodeRoom(t, h, "bob")
	if next.JoinCode == first.JoinCode {
		t.Fatal("reused code despite virgin capacity")
	}
	_, d, err = h.load(ctx)
	if err != nil || !d.RoomCodes[first.JoinCode].ReusableAt.Equal(deadline) {
		t.Fatal("cooldown changed on restart", err)
	}
	usages, err := h.RoomCodeUsage(ctx)
	if err != nil || usages[1].Fresh != 999998 || usages[1].Active != 1 || usages[1].Cooling != 0 || usages[1].Reusable != 1 {
		t.Fatal("wrong capacity accounting", usages, err)
	}
	for _, length := range []int{5, 7, 8, 6} {
		h.roomCodes.IssueLength = length
		r := createCodeRoom(t, h, fmt.Sprint("length-", length))
		if len(r.JoinCode) != length {
			t.Fatal("wrong length", r)
		}
	}
	preview, err = h.ResolveRoom(ctx, "newcomer", next.JoinCode)
	if err != nil || preview.RoomID != next.ID {
		t.Fatal("length expansion changed old binding", err)
	}
	for _, bad := range []string{"1234", "123456789", "１２３４５６", "12 345", " 12345"} {
		if _, err := h.ResolveRoom(ctx, "newcomer", bad); code(err) != "INVALID_PARAMETERS" {
			t.Fatal("invalid code accepted", bad, err)
		}
	}
}

func TestRoomCodesKeepRoomAcrossHalfGames(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "codes"}, &memory.Store{})
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	join := d.Rooms[rid].JoinCode
	parsed, err := uuid.Parse(sid)
	if err != nil || parsed.Version() != 7 || sid == rid {
		t.Fatal("session identity", err)
	}
	preview, err := h.ResolveRoom(ctx, "charlie", join)
	if err != nil || preview.Joinable {
		t.Fatal("running room joinable", preview, err)
	}
	if out := h.Do(ctx, "charlie", Request{Protocol: "v1.0.0", ID: id(), Type: "room.join", RoomID: rid, JoinCode: join}); out.Code != "INVALID_STATE" {
		t.Fatal(out)
	}
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	mustOK(t, action(h, "bob", rid, sid, "d1", id()))
	continueAll(t, h, rid, sid)
	_, d, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := jsonBytes(d.Sessions[sid])
	if d.Rooms[rid].JoinCode != join || d.Rooms[rid].SessionID != "" || d.Rooms[rid].Status != "waiting" {
		t.Fatal("room identity lost")
	}
	mustOK(t, command(h, "bob", "room.leave", rid))
	mustOK(t, h.Do(ctx, "charlie", Request{Protocol: "v1.0.0", ID: id(), Type: "room.join", RoomID: rid, JoinCode: join}))
	mustOK(t, command(h, "alice", "room.ready", rid))
	mustOK(t, command(h, "charlie", "room.ready", rid))
	mustOK(t, command(h, "alice", "room.start", rid))
	_, d, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	r := d.Rooms[rid]
	if r.SessionID == sid || r.JoinCode != join || !bytes.Equal(old, jsonBytes(d.Sessions[sid])) || d.Sessions[r.SessionID].Members[1].User != "charlie" {
		t.Fatal("new game changed prior game or room binding")
	}
}

func TestRoomCodesConcurrentCreateAndUncertainCommit(t *testing.T) {
	shared := &memory.Store{}
	e := &testengine.Engine{ID: "codes"}
	h1, err := New(shared, e)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := New(shared, e)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan Response, 24)
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := h1
			if i%2 == 1 {
				h = h2
			}
			results <- h.Do(ctx, fmt.Sprint("u", i), Request{Protocol: "v1.0.0", ID: "create", Type: "room.create", Engine: e.ID})
		}()
	}
	wg.Wait()
	close(results)
	codes := map[string]bool{}
	for out := range results {
		mustOK(t, out)
		var r Room
		if err := json.Unmarshal(out.Data, &r); err != nil {
			t.Fatal(err)
		}
		if codes[r.JoinCode] {
			t.Fatal("duplicate allocation")
		}
		codes[r.JoinCode] = true
	}
	if len(codes) != 24 {
		t.Fatal("missing room")
	}
	uncertain := &failingStore{}
	h, err := New(uncertain, e)
	if err != nil {
		t.Fatal(err)
	}
	q := Request{Protocol: "v1.0.0", ID: "lost-create", Type: "room.create", Engine: e.ID}
	uncertain.uncertain = true
	if out := h.Do(ctx, "lost", q); out.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(out)
	}
	uncertain.uncertain = false
	first := h.Do(ctx, "lost", q)
	mustOK(t, first)
	second := h.Do(ctx, "lost", q)
	mustOK(t, second)
	if !bytes.Equal(first.Data, second.Data) {
		t.Fatal("retry reallocated room")
	}
	_, d, err := h.load(ctx)
	if err != nil || len(d.Rooms) != 1 || len(d.RoomCodes) != 1 {
		t.Fatal("lost commit duplicated room or code", err)
	}
}

func TestRoomCodesExhaustionCooldownAndOldPreview(t *testing.T) {
	e := &testengine.Engine{ID: "codes"}
	store := &memory.Store{}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	h.roomCodes.IssueLength = 5
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	base, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	size := codeSpace(5)
	d.CodePools["5"] = &RoomCodePool{Next: size, Step: 1}
	for i := uint64(0); i < size; i++ {
		d.RoomCodes[fmt.Sprintf("%05d", i)] = &RoomCode{ReleasedAt: now, ReusableAt: now.Add(time.Hour)}
	}
	if err := h.save(ctx, base, d); err != nil {
		t.Fatal(err)
	}
	q := Request{Protocol: "v1.0.0", ID: "exhausted", Type: "room.create", Engine: e.ID}
	if out := h.Do(ctx, "alice", q); out.Code != "ROOM_CODE_UNAVAILABLE" {
		t.Fatal(out)
	}
	// Only this code becomes reusable; other codes remain in cooldown.
	base, d, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.RoomCodes["00000"].ReleasedAt = now.Add(-2 * time.Hour)
	d.RoomCodes["00000"].ReusableAt = now
	if err := h.save(ctx, base, d); err != nil {
		t.Fatal(err)
	}
	r := createCodeRoom(t, h, "alice")
	if r.JoinCode != "00000" {
		t.Fatal("did not reuse eligible code", r)
	}
	preview, err := h.ResolveRoom(ctx, "bob", r.JoinCode)
	if err != nil {
		t.Fatal(err)
	}
	leave := Request{Protocol: "v1.0.0", ID: id(), Type: "room.leave", RoomID: r.ID}
	mustOK(t, h.Do(ctx, "alice", leave))
	if out := h.Do(ctx, "bob", q); out.Code != "ROOM_CODE_UNAVAILABLE" {
		t.Fatal("reused cooling code", out)
	}
	now = now.Add(24 * time.Hour)
	// Keep every other number cooling so reallocation is deterministic.
	base, d, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for code, record := range d.RoomCodes {
		if code != "00000" {
			record.ReusableAt = now.Add(time.Hour)
		}
	}
	if err := h.save(ctx, base, d); err != nil {
		t.Fatal(err)
	}
	replacement := createCodeRoom(t, h, "charlie")
	if replacement.JoinCode != r.JoinCode || replacement.ID == r.ID {
		t.Fatal("bad reassignment")
	}
	stale := h.Do(ctx, "bob", Request{Protocol: "v1.0.0", ID: id(), Type: "room.join", RoomID: preview.RoomID, JoinCode: preview.JoinCode})
	if stale.Code != "ROOM_NOT_FOUND" {
		t.Fatal("old preview joined replacement", stale)
	}
	mustOK(t, h.Do(ctx, "alice", leave))
	after, err := h.ResolveRoom(ctx, "bob", replacement.JoinCode)
	if err != nil || after.RoomID != replacement.ID {
		t.Fatal("old close released new binding", err)
	}
}

func TestRoomCodeCorruptionRejectedWithoutMutation(t *testing.T) {
	e := &testengine.Engine{ID: "codes"}
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "corrupt-code.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	room := createCodeRoom(t, h, "alice")
	if _, err = store.DB.ExecContext(ctx, "DELETE FROM room_codes WHERE code=?", room.JoinCode); err != nil {
		t.Fatal(err)
	}
	var before, after uint64
	if err = store.DB.QueryRowContext(ctx, "SELECT revision FROM rooms WHERE id=?", room.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err = New(store, e); code(err) != "CORRUPT_STATE" {
		t.Fatal("corrupt mapping accepted", err)
	}
	if err = store.DB.QueryRowContext(ctx, "SELECT revision FROM rooms WHERE id=?", room.ID).Scan(&after); err != nil || before != after {
		t.Fatal("rejected store changed", err)
	}

}

func TestRoomCodeFailedCreateIsAtomic(t *testing.T) {
	store := &failingStore{}
	e := &testengine.Engine{ID: "codes"}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	store.fail = true
	q := Request{Protocol: "v1.0.0", ID: "create", Type: "room.create", Engine: e.ID}
	if out := h.Do(ctx, "alice", q); out.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(out)
	}
	store.fail = false
	_, d, err := h.load(ctx)
	if err != nil || len(d.Rooms) != 0 || len(d.RoomCodes) != 0 || len(d.CodePools) != 0 {
		t.Fatal("partial failed create", err)
	}
}
