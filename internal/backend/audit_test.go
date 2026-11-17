package backend

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/rules/riichi"
)

func setupAuditRiichi(t *testing.T) (*Host, *memory.Store, *riichi.Engine, string, string) {
	t.Helper()
	e, err := riichi.NewEngine(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memory.Store{}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Unix(1000, 0) }
	response := h.Do(ctx, "a", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "riichi"})
	mustOK(t, response)
	var room Room
	if err = json.Unmarshal(response.Data, &room); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"b", "c", "d"} {
		mustOK(t, command(h, user, "room.join", room.ID))
	}
	for _, user := range []string{"a", "b", "c", "d"} {
		mustOK(t, command(h, user, "room.ready", room.ID))
	}
	mustOK(t, command(h, "a", "room.start", room.ID))
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, store, e, room.ID, data.Rooms[room.ID].SessionID
}
func discardThroughHost(t *testing.T, h *Host, rid, sid string) {
	t.Helper()
	for _, user := range []string{"a", "b", "c", "d"} {
		snapshot, err := h.Snapshot(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		view := snapshot.Views[0]
		var public struct {
			Decision string `json:"decision_id"`
		}
		if err = json.Unmarshal(view.Observation.Public, &public); err != nil {
			t.Fatal(err)
		}
		for _, a := range view.Observation.Actions {
			if a.Type == "riichi.discard" {
				mustOK(t, h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: rid, SessionID: sid, DecisionID: public.Decision, ActionID: a.ID}))
				return
			}
		}
	}
	t.Fatal("no discard actor")
}
func decodeAuditObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		t.Fatal(err)
	}
	return object
}
func auditInt(t *testing.T, value any) int {
	t.Helper()
	switch n := value.(type) {
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			t.Fatal(err)
		}
		return int(i)
	case int:
		return n
	default:
		t.Fatalf("not an integer: %T", value)
	}
	return 0
}
func rewriteAuditState(t *testing.T, e api.Engine, s *Session, mutate func(map[string]any)) {
	t.Helper()
	state := decodeAuditObject(t, s.Blob.Data)
	mutate(state)
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	candidate := api.StateBlob{Version: s.Blob.Version, Data: raw, Digest: api.Digest(raw)}
	// Structural validation must accept this forgery; otherwise the test would
	// only exercise existing tile-count or ordinary checksum checks.
	decoded, err := e.Decode(candidate)
	if err != nil {
		t.Fatal("forgery was not structurally valid", err)
	}
	s.Blob, err = e.Encode(decoded)
	if err != nil {
		t.Fatal(err)
	}
	last := &s.History[len(s.History)-1]
	var event map[string]json.RawMessage
	if err = json.Unmarshal(last.Events[0].Data, &event); err != nil {
		t.Fatal(err)
	}
	event["State"] = s.Blob.Data
	last.Events[0].Data, err = json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	last.Digest = s.Blob.Digest
	var previous api.State
	for _, record := range s.History {
		for _, event := range record.Events {
			previous, err = e.Reduce(previous, event)
			if err != nil {
				t.Fatal("old event replay already rejected forgery", err)
			}
		}
	}
	reduced, err := e.Encode(previous)
	if err != nil || reduced.Digest != s.Blob.Digest {
		t.Fatal("forged event chain mismatch", err)
	}
}
func TestAuditDetectsStructurallyValidCardTampering(t *testing.T) {
	for _, kind := range []string{"future_wall", "opponent_hands", "discard", "balanced_accounts"} {
		t.Run(kind, func(t *testing.T) {
			h, _, e, rid, sid := setupAuditRiichi(t)
			if kind == "discard" {
				discardThroughHost(t, h, rid, sid)
			}
			_, data, err := h.load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s := data.Sessions[sid]
			if kind != "balanced_accounts" {
				rewriteAuditState(t, e, s, func(state map[string]any) {
					players := state["Players"].([]any)
					switch kind {
					case "future_wall":
						wall := state["Wall"].(map[string]any)
						front := auditInt(t, wall["Front"])
						tiles := wall["Tiles"].([]any)
						tiles[front], tiles[front+1] = tiles[front+1], tiles[front]
					case "opponent_hands":
						turn := auditInt(t, state["Turn"])
						a := players[(turn+1)%4].(map[string]any)["Hand"].([]any)
						b := players[(turn+2)%4].(map[string]any)["Hand"].([]any)
						a[0], b[0] = b[0], a[0]
						sort.Slice(a, func(i, j int) bool { return auditInt(t, a[i]) < auditInt(t, a[j]) })
						sort.Slice(b, func(i, j int) bool { return auditInt(t, b[i]) < auditInt(t, b[j]) })
					case "discard":
						pending := state["Pending"].(map[string]any)
						seat := auditInt(t, pending["Seat"])
						player := players[seat].(map[string]any)
						hand := player["Hand"].([]any)
						history := player["Discards"].([]any)
						last := history[len(history)-1].(map[string]any)
						hand[0], last["Tile"] = last["Tile"], hand[0]
						pending["Tile"] = last["Tile"]
						sort.Slice(hand, func(i, j int) bool { return auditInt(t, hand[i]) < auditInt(t, hand[j]) })
					}
				})
			}
			if kind == "balanced_accounts" {
				from, to := string(s.Members[0].Seat), string(s.Members[1].Seat)
				a, b := s.Accounts[from], s.Accounts[to]
				a.Balance -= 100
				b.Balance += 100
				s.Accounts[from] = a
				s.Accounts[to] = b
			}
			injectSession(h, data.Sessions[sid])
			cold, err := New(h.store, e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = cold.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
				t.Fatal("forgery passed seed-and-command replay", kind, err)
			}
			if err = cold.Recover(ctx); code(err) != "CORRUPT_STATE" {
				t.Fatal("recovery accepted forgery", err)
			}
			if _, err = cold.Snapshot(ctx, "a"); code(err) != "CORRUPT_STATE" {
				t.Fatal("snapshot exposed forged state", err)
			}
			if _, err = cold.Replay(ctx, "a", sid, 0); code(err) != "CORRUPT_STATE" {
				t.Fatal("replay exposed forged history", err)
			}
		})
	}
}
func TestAuditRejectsRecordedCommandChanges(t *testing.T) {
	h, _, e, rid, sid := setupAuditRiichi(t)
	discardThroughHost(t, h, rid, sid)
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	s.History[1].Input.Action.ActionID = "forged-action"
	injectSession(h, data.Sessions[sid])
	cold, err := New(h.store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cold.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal(err)
	}
}
func TestAuditAnchorSurvivesRestartAndDoesNotLeak(t *testing.T) {
	h, store, e, rid, sid := setupAuditRiichi(t)
	first, err := h.Audit(ctx, "a", sid, nil)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	discardThroughHost(t, h, rid, sid)
	saved := AuditAnchor{Revision: first.Revision, RecordDigest: first.RecordDigest}
	cold, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}

	report, err := cold.Audit(ctx, "a", sid, &saved)
	if err != nil || report.Revision != 2 {
		t.Fatal(report, err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range data.Sessions[sid].Deals {
		for _, secret := range [][]byte{m.Seed, m.Salt} {
			if bytes.Contains(encoded, []byte(base64.StdEncoding.EncodeToString(secret))) {
				t.Fatal("private audit material exposed")
			}
		}
	}
	for _, user := range []string{"", "outsider"} {
		_, err = cold.Audit(ctx, user, sid, nil)
		want := "FORBIDDEN"
		if user == "" {
			want = "UNAUTHENTICATED"
		}
		if code(err) != want {
			t.Fatal(user, err)
		}
	}
	saved.RecordDigest = strings.Repeat("0", 64)
	if _, err = cold.Audit(ctx, "a", sid, &saved); code(err) != "CORRUPT_STATE" {
		t.Fatal("retained anchor ignored", err)
	}
	saved.RecordDigest = "not-a-digest"
	if _, err = cold.Audit(ctx, "a", sid, &saved); code(err) != "INVALID_PARAMETERS" {
		t.Fatal(err)
	}
}
func TestAuditRejectsInProcessRollback(t *testing.T) {
	h, _, _, rid, sid := setupAuditRiichi(t)
	_, old, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	discardThroughHost(t, h, rid, sid)
	if _, err = h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	_, current, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	current.Sessions[sid] = old.Sessions[sid]
	injectSession(h, current.Sessions[sid])
	if _, err = h.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal("verified revision rolled back", err)
	}
}

func TestAuditBlocksFurtherActionsAfterCardTamper(t *testing.T) {
	h, _, e, rid, sid := setupAuditRiichi(t)
	var actor string
	var decision, chosen string
	for _, user := range []string{"a", "b", "c", "d"} {
		snapshot, err := h.Snapshot(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		view := snapshot.Views[0]
		var public struct {
			ID string `json:"decision_id"`
		}
		if err = json.Unmarshal(view.Observation.Public, &public); err != nil {
			t.Fatal(err)
		}
		for _, option := range view.Observation.Actions {
			if option.Type == "riichi.discard" {
				actor = user
				decision = public.ID
				chosen = option.ID
				break
			}
		}
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	revision := s.Revision
	rewriteAuditState(t, e, s, func(state map[string]any) {
		wall := state["Wall"].(map[string]any)
		tiles := wall["Tiles"].([]any)
		front := auditInt(t, wall["Front"])
		tiles[front], tiles[front+1] = tiles[front+1], tiles[front]
	})
	injectSession(h, data.Sessions[sid])
	response := h.Do(ctx, actor, Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: rid, SessionID: sid, DecisionID: decision, ActionID: chosen})
	if response.Code != "CORRUPT_STATE" {
		t.Fatal(response.Code)
	}
	_, data, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s = data.Sessions[sid]
	if s.Status != "paused" || s.Revision != revision {
		t.Fatal("tampered game advanced")
	}
}
func TestRetainedAuditAnchorDetectsConsistentHistoryRewrite(t *testing.T) {
	h, _, e, rid, sid := setupAuditRiichi(t)
	discardThroughHost(t, h, rid, sid)
	original, err := h.Audit(ctx, "a", sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	alternate := *s
	alternate.Revision = 0
	alternate.History = nil
	alternate.Blob = api.StateBlob{}
	alternate.Runtime = api.Runtime{}
	alternate.Timers = nil
	alternate.Progress = nil
	alternate.Result = nil
	alternate.Status = "running"
	alternate.PendingDeal = s.Start.HandID
	alternate.Accounts = map[string]api.Account{}
	alternate.Batches = map[string]bool{}
	alternate.SeenDecisions = map[string]bool{}
	alternate.SeenEntropy = map[string]bool{}
	alternate.SeenContinue = map[string]bool{}
	start, err := e.Start(s.Start)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.apply(e, &alternate, start, nil, h.now()); err != nil {
		t.Fatal(err)
	}
	input := *s.History[1].Input
	action := *input.Action
	input.Action = &action
	input.Action.Parameters = nil
	options, err := e.Observe(start.NextState, api.Viewer{SeatID: input.Action.SeatID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, option := range options.Actions {
		if option.Type == "riichi.discard" && option.ID != input.Action.ActionID {
			input.Action.ActionID = option.ID
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no alternative legal discard")
	}
	next, err := e.Handle(start.NextState, input)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.apply(e, &alternate, next, &input, h.now()); err != nil {
		t.Fatal(err)
	}
	data.Sessions[sid] = &alternate
	entry, err := newAuditEntry(&alternate, nil)
	if err != nil {
		t.Fatal(err)
	}
	alternate.StoredRecordDigest = entry.report.RecordDigest
	injectSession(h, data.Sessions[sid])
	// With no retained anchor, this is indistinguishable from a different legal
	// game using the same seed. An external prefix makes the rewrite detectable.
	cold, err := New(h.store, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cold.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal("alternative transcript was not legal", err)
	}
	anchor := AuditAnchor{Revision: original.Revision, RecordDigest: original.RecordDigest}
	if _, err = cold.Audit(ctx, "a", sid, &anchor); code(err) != "CORRUPT_STATE" {
		t.Fatal("externally retained history ignored", err)
	}
	if _, err = h.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal("live in-memory anchor ignored", err)
	}
}

func TestLiveAuditRejectsUnsubmittedLegalCommandAppend(t *testing.T) {
	h, _, e, _, sid := setupAuditRiichi(t)
	if _, err := h.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	rev, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	state, err := e.Decode(s.Blob)
	if err != nil {
		t.Fatal(err)
	}
	var input api.Input
	found := false
	for _, member := range s.Members {
		observation, err := e.Observe(state, api.Viewer{SeatID: member.Seat})
		if err != nil {
			t.Fatal(err)
		}
		var public struct {
			Decision string `json:"decision_id"`
		}
		if err = json.Unmarshal(observation.Public, &public); err != nil {
			t.Fatal(err)
		}
		for _, option := range observation.Actions {
			if option.Type == "riichi.discard" {
				input = api.Input{ID: "unsubmitted", ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: member.Seat, DecisionID: public.Decision, ActionID: option.ID}}
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no legal append candidate")
	}
	next, err := e.Handle(state, input)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.apply(e, s, next, &input, h.now()); err != nil {
		t.Fatal(err)
	}
	if err = h.save(ctx, rev, data); err != nil {
		t.Fatal(err)
	}
	if _, err = h.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal("an unsubmitted command was accepted as trusted history", err)
	}
}
