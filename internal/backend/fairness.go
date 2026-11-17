package backend

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"reflect"

	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

func validPolicy(p string) bool { return p == "participants" || p == "public" || p == "never" }
func commitments(s *Session) []fairness.Commitment {
	out := make([]fairness.Commitment, 0, len(s.Deals))
	for _, m := range s.Deals {
		out = append(out, copyPersisted(m.Commitment))
	}
	return out
}
func (s *Session) pendingMaterial() *fairness.Material {
	for i := range s.Deals {
		if s.Deals[i].Commitment.Context.HandID == s.PendingDeal {
			return &s.Deals[i]
		}
	}
	return nil
}
func (h *Host) prepareDeal(s *Session, hand, request string, size int) error {
	if !validPolicy(s.VerificationPolicy) || s.PendingDeal != "" || hand == "" || request == "" || size < 1 || size > 4096 {
		return fail("ENGINE_INVARIANT_BROKEN")
	}
	for _, m := range s.Deals {
		if m.Commitment.Context.HandID == hand || m.Commitment.Context.RequestID == request {
			return fail("ENGINE_INVARIANT_BROKEN")
		}
	}
	seed, salt := make([]byte, size), make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		return err
	}
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	context := fairness.Context{SessionID: s.ID, HandID: hand, RequestID: request, PreviousRevision: s.Revision, Binding: s.Binding, Seats: s.Start.Seats, InitializationDigest: digest(s.Start.Initialization), Policy: s.VerificationPolicy}
	m, err := fairness.New(context, seed, salt)
	if err != nil {
		return err
	}
	s.Deals = append(s.Deals, m)
	s.PendingDeal = hand
	return nil
}
func confirmDeal(s *Session, t api.Transition, in *api.Input) error {
	if !validPolicy(s.VerificationPolicy) {
		return fail("ENGINE_INVARIANT_BROKEN")
	}
	hand := ""
	count := 0
	for _, change := range t.LifecycleChanges {
		if change.Kind == "hand_started" {
			if change.Progress == nil {
				return fail("ENGINE_INVARIANT_BROKEN")
			}
			hand = change.Progress.HandID
			count++
		}
	}
	if s.PendingDeal == "" {
		if count > 0 {
			return fail("ENGINE_INVARIANT_BROKEN")
		}
		return nil
	}
	m := s.pendingMaterial()
	if m == nil || count != 1 || hand != s.PendingDeal {
		return fail("ENGINE_INVARIANT_BROKEN")
	}
	if in == nil {
		if m.Commitment.Context.RequestID != "start" || !bytes.Equal(m.Seed, s.Start.RandomMaterial) {
			return fail("CORRUPT_STATE")
		}
	} else if in.Entropy == nil || in.Entropy.RequestID != m.Commitment.Context.RequestID || !bytes.Equal(in.Entropy.Material, m.Seed) {
		return fail("CORRUPT_STATE")
	}
	s.PendingDeal = ""
	return nil
}
func validateFairness(s *Session) error {
	if !validPolicy(s.VerificationPolicy) || len(s.Deals) == 0 {
		return fail("CORRUPT_STATE")
	}
	hands, requests := map[string]bool{}, map[string]bool{}
	for _, m := range s.Deals {
		c := m.Commitment.Context
		if fairness.Verify(m.Commitment, m) != nil || c.SessionID != s.ID || fingerprint(c.Binding) != fingerprint(s.Binding) || !reflect.DeepEqual(c.Seats, s.Start.Seats) || c.InitializationDigest != digest(s.Start.Initialization) || c.Policy != s.VerificationPolicy || hands[c.HandID] || requests[c.RequestID] {
			return fail("CORRUPT_STATE")
		}
		hands[c.HandID] = true
		requests[c.RequestID] = true
		if c.RequestID == "start" {
			if c.HandID != s.Start.HandID || c.PreviousRevision != 0 || !bytes.Equal(s.Start.RandomMaterial, m.Seed) {
				return fail("CORRUPT_STATE")
			}
		}
		if c.HandID == s.PendingDeal {
			if c.PreviousRevision != s.Revision {
				return fail("CORRUPT_STATE")
			}
			continue
		}
		if c.PreviousRevision >= uint64(len(s.History)) {
			return fail("CORRUPT_STATE")
		}
		record := s.History[c.PreviousRevision]
		found := false
		for _, change := range record.Lifecycle {
			if change.Kind == "hand_started" && change.Progress != nil && change.Progress.HandID == c.HandID {
				found = true
			}
		}
		if !found {
			return fail("CORRUPT_STATE")
		}
		if c.RequestID != "start" {
			if record.Input == nil || record.Input.Entropy == nil || record.Input.Entropy.RequestID != c.RequestID || !bytes.Equal(record.Input.Entropy.Material, m.Seed) {
				return fail("CORRUPT_STATE")
			}
		}
	}
	if !requests["start"] {
		return fail("CORRUPT_STATE")
	}
	for _, record := range s.History {
		for _, change := range record.Lifecycle {
			if change.Kind == "hand_started" && (change.Progress == nil || !hands[change.Progress.HandID]) {
				return fail("CORRUPT_STATE")
			}
		}
	}
	if s.PendingDeal != "" && s.pendingMaterial() == nil {
		return fail("CORRUPT_STATE")
	}
	return nil
}

// advancePreparedRoom consumes only random material already persisted by Store.Commit.
func (h *Host) advancePreparedRoom(ctx context.Context, roomID string) error {
	_, view, err := h.readRoomHead(ctx, roomID)
	if err != nil {
		return err
	}
	roomView := view.Rooms[roomID]
	if roomView == nil {
		return nil
	}
	sessionView := view.Sessions[roomView.SessionID]
	if sessionView == nil || sessionView.PendingDeal == "" || (sessionView.Status != "preparing" && sessionView.Status != "running") {
		return nil
	}

	revision, d, err := h.loadRoom(ctx, roomID, false)
	if err != nil {
		return err
	}
	changed := false
	room := d.Rooms[roomID]
	if room == nil || room.SessionID == "" {
		return nil
	}
	for _, id := range []string{room.SessionID} {
		s := d.Sessions[id]
		if s.PendingDeal == "" || (s.Status != "preparing" && s.Status != "running") {
			continue
		}
		original := cloneSession(s)
		err = validateFairness(s)
		if err == nil {
			e, eerr := h.engine(s.Binding)
			err = eerr
			if err == nil {
				err = protect(func() error {
					now := h.now().UTC()
					if s.Status == "preparing" {
						s.Status = "running"
						t, err := e.Start(s.Start)
						if err != nil {
							return err
						}
						if err = h.apply(e, s, t, nil, now); err != nil {
							return err
						}
						return h.rememberAuditCandidate(s)
					}
					m := s.pendingMaterial()
					in := api.Input{ID: s.ID + ":entropy:" + m.Commitment.Context.RequestID, ExpectedRevision: s.Revision, Kind: "entropy", Entropy: &api.Entropy{RequestID: m.Commitment.Context.RequestID, Material: append([]byte(nil), m.Seed...)}}
					if err := h.handle(s, in, now); err != nil {
						return err
					}
					s.SeenEntropy[in.Entropy.RequestID] = true
					return nil
				})
			}
		}
		if err != nil {
			s = original
			s.service("paused", code(err))
			d.Sessions[id] = s
		} else {
			h.finish(d.Rooms[s.RoomID], s)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return h.save(ctx, revision, d)
}

type Verification struct {
	SessionID string              `json:"session_id"`
	Policy    string              `json:"policy"`
	Materials []fairness.Material `json:"materials"`
}

func (h *Host) Verification(ctx context.Context, user, sid string) (Verification, error) {
	out := Verification{}
	if user == "" {
		return out, fail("UNAUTHENTICATED")
	}
	s, release, err := h.readSession(ctx, sid)
	if err != nil {
		return out, err
	}
	defer release()
	if !validPolicy(s.VerificationPolicy) {
		return out, fail("CORRUPT_STATE")
	}
	participant := false
	for _, m := range s.Members {
		if m.User == user {
			participant = true
		}
	}
	if s.VerificationPolicy == "never" || (s.VerificationPolicy != "public" && !participant) {
		return out, fail("FORBIDDEN")
	}
	normalEnd := false
	if len(s.History) > 0 {
		for _, change := range s.History[len(s.History)-1].Lifecycle {
			if change.Kind == "session_ended" {
				normalEnd = true
			}
		}
	}
	if s.Status != "ended" || s.PendingDeal != "" || !normalEnd {
		return out, fail("VERIFICATION_NOT_AVAILABLE")
	}
	if err := validateFairness(s); err != nil {
		return out, err
	}
	if _, err := h.auditSession(s); err != nil {
		return out, err
	}
	return Verification{SessionID: sid, Policy: s.VerificationPolicy, Materials: s.Deals}, nil
}

func preparingView(s *Session) View {
	return View{SessionID: s.ID, Status: s.Status, Commitments: commitments(s), Observation: api.Observation{Version: s.Binding.Descriptor.ViewVersion, Public: json.RawMessage(`{}`)}}
}
