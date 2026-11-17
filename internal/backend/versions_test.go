package backend

import (
	"testing"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

type describedEngine struct {
	api.Engine
	descriptor api.Descriptor
}

func (e describedEngine) Describe() api.Descriptor { return e.descriptor }

func TestRegistryRequiresCurrentIdentity(t *testing.T) {
	engine := &testengine.Engine{ID: "registry"}
	for _, change := range []func(*api.Descriptor){
		func(d *api.Descriptor) { d.ImplementationID = "" },
		func(d *api.Descriptor) { d.DealProtocol = "" },
		func(d *api.Descriptor) { d.APIVersion = "unknown" },
	} {
		d := engine.Describe()
		change(&d)
		if _, err := NewRegistry([]api.Engine{describedEngine{Engine: engine, descriptor: d}}); code(err) != "INVALID_ENGINE" {
			t.Fatal("unsupported identity registered", err)
		}
	}
	if _, err := NewRegistry([]api.Engine{engine, engine}); code(err) != "DUPLICATE_ENGINE" {
		t.Fatal(err)
	}
	other := engine.Describe()
	other.EngineVersion = "other"
	other.ImplementationID = "other"
	if _, err := NewRegistry([]api.Engine{engine, describedEngine{Engine: engine, descriptor: other}}); code(err) != "DUPLICATE_ENGINE_ID" {
		t.Fatal("multiple implementations per engine accepted", err)
	}
	other.ImplementationID = engine.Describe().ImplementationID
	if _, err := NewRegistry([]api.Engine{engine, describedEngine{Engine: engine, descriptor: other}}); code(err) != "IMPLEMENTATION_ID_CONFLICT" {
		t.Fatal(err)
	}
}
func TestRecoveryRejectsUnsupportedBindingWithoutRewriting(t *testing.T) {
	for _, kind := range []string{"room", "ticket", "session", "completed"} {
		t.Run(kind, func(t *testing.T) {
			store := &memory.Store{}
			engine := &testengine.Engine{ID: "binding"}
			h, rid, sid := setup(t, engine, store)
			if kind == "completed" {
				finishSynthetic(t, h, rid, sid)
			}
			_, data, err := h.load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "room":
				data.Rooms[rid].Binding.Descriptor.ImplementationID = ""
			case "ticket":
				binding := data.Rooms[rid].Binding
				binding.Descriptor.ArtifactDigest = "unknown"
				data.Tickets["other"] = &Ticket{ID: "ticket", User: "other", Binding: binding}
			default:
				data.Sessions[sid].Binding.Descriptor.EngineVersion = "unsupported"
			}
			faulty := &contextFaultStore{Store: store, alter: func(_ storage.Query, state *storage.State) {
				switch kind {
				case "room":
					row := state.Rooms[rid]
					if row.Value != nil {
						row.Value.Binding = data.Rooms[rid].Binding
						state.Rooms[rid] = row
					}
				case "ticket":
					state.Tickets["other"] = storage.Row[storage.Ticket]{Revision: 1, Value: data.Tickets["other"]}
					state.Claims["other"] = storage.Row[storage.Claim]{Revision: 1, Value: &storage.Claim{TicketID: "ticket"}}
				default:
					row := state.Sessions[sid]
					if row.Value != nil {
						row.Value.Binding = data.Sessions[sid].Binding
						state.Sessions[sid] = row
					}
				}
			}}
			before, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
			if err != nil {
				t.Fatal(err)
			}
			restarted, err := New(faulty, engine)
			if err != nil {
				t.Fatal(err)
			}
			if err = restarted.Recover(ctx); code(err) != "VERSION_UNSUPPORTED" {
				t.Fatal("unknown binding accepted", err)
			}
			after, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
			if err != nil {
				t.Fatal(err)
			}
			if string(jsonBytes(before)) != string(jsonBytes(after)) {
				t.Fatal("failed recovery rewrote evidence")
			}
		})
	}
}

func TestCurrentSessionsRequireCommitments(t *testing.T) {
	h, _, sid := setup(t, &testengine.Engine{ID: "commitment-required"}, &memory.Store{})
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[sid]
	s.VerificationPolicy = ""
	s.Deals = nil
	if err = validateFairness(s); code(err) != "CORRUPT_STATE" {
		t.Fatal("session without commitment policy accepted", err)
	}
}

func TestUnsupportedProtocolDoesNotChangeStorage(t *testing.T) {
	store := &memory.Store{}
	h, _, _ := setup(t, &testengine.Engine{ID: "protocol"}, store)
	before, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"", "1", "v2.0.0"} {
		out := h.Do(ctx, "other", Request{Protocol: version, ID: "unsupported", Type: "room.create", Engine: "protocol"})
		if out.Code != "VERSION_UNSUPPORTED" {
			t.Fatal("unsupported protocol accepted", version, out)
		}
	}
	after, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
	if err != nil {
		t.Fatal(err)
	}
	if string(jsonBytes(before)) != string(jsonBytes(after)) {
		t.Fatal("unsupported protocol changed storage")
	}
}
func TestUnknownCommandDoesNotChangeSession(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "commands"}, &memory.Store{})
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: "unknown", Type: "room.unknown", RoomID: rid, SessionID: sid})
	if out.Code != "UNKNOWN_COMMAND" {
		t.Fatal(out)
	}
	_, data, err := h.load(ctx)
	if err != nil || data.Sessions[sid].Status != "running" {
		t.Fatal("unknown command changed session", err)
	}
}
