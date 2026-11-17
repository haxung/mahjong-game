package backend

import (
	"context"
	"fmt"
	"time"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
)

// Registry is immutable after construction; each engine ID has one explicit implementation.
type Registry struct {
	engines map[string]api.Engine
}

func NewRegistry(engines []api.Engine) (*Registry, error) {
	identities := map[string]string{}
	r := &Registry{engines: map[string]api.Engine{}}
	for _, e := range engines {
		d := e.Describe()
		if d.APIVersion != api.Version || d.StateVersion == "" || d.EventVersion == "" || d.ViewVersion == "" || d.EngineID == "" || d.EngineVersion == "" || d.ArtifactDigest == "" || d.MinSeats < 1 || d.MaxSeats > 16 || d.MaxSeats < d.MinSeats || d.ImplementationID == "" || d.DealProtocol != api.DealProtocol {
			return nil, fail("INVALID_ENGINE")
		}
		identity := fingerprint(d)
		if prior := identities[d.ImplementationID]; prior != "" && prior != identity {
			return nil, fail("IMPLEMENTATION_ID_CONFLICT")
		}
		identities[d.ImplementationID] = identity
		if previous := r.engines[d.EngineID]; previous != nil {
			if fingerprint(previous.Describe()) == identity {
				return nil, fail("DUPLICATE_ENGINE")
			}
			return nil, fail("DUPLICATE_ENGINE_ID")
		}
		r.engines[d.EngineID] = e
	}
	return r, nil
}
func NewWithRegistry(ctx context.Context, store storage.Store, registry *Registry, options ...HostOption) (*Host, error) {
	if store == nil || registry == nil {
		return nil, fail("INVALID_STORE")
	}
	h := &Host{botDelay: botDelay, roomCodes: RoomCodeConfig{IssueLength: 6, ReuseDelay: 24 * time.Hour}, store: store, engines: registry.engines, now: time.Now, presence: presenceTracker{epoch: id(), started: time.Now().UTC()}}
	for _, option := range options {
		if err := option(h); err != nil {
			return nil, err
		}
	}
	if err := h.initialize(ctx); err != nil {
		return nil, err
	}
	return h, nil
}
func (h *Host) checkBindings(d *Data) error {
	for _, room := range d.Rooms {
		if err := h.checkBots(room.Binding, room.Members); err != nil {
			return err
		}
		if room.Status != "closed" {
			if _, err := h.engine(room.Binding); err != nil {
				return fmt.Errorf("room %s: %w", room.ID, err)
			}
		}
	}
	for _, ticket := range d.Tickets {
		if _, err := h.engine(ticket.Binding); err != nil {
			return fmt.Errorf("ticket %s: %w", ticket.ID, err)
		}
	}
	for _, s := range d.Sessions {
		if err := h.checkBots(s.Binding, s.Members); err != nil {
			return err
		}
		if _, err := h.engine(s.Binding); err != nil {
			return fmt.Errorf("session %s: %w", s.ID, err)
		}
	}
	return nil
}
