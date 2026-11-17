package backend

import (
	"context"
	"encoding/json"
	"slices"

	api "mahjong/pkg/engineapi"
)

type ReviewHand struct {
	HandID    string           `json:"hand_id"`
	Number    int              `json:"number"`
	Progress  api.Progress     `json:"progress"`
	Status    string           `json:"status"`
	StartStep int              `json:"start_step"`
	EndStep   int              `json:"end_step"`
	Steps     int              `json:"steps"`
	Changes   map[string]int64 `json:"changes"`
	Result    json.RawMessage  `json:"result,omitempty"`
}
type ReviewHandList struct {
	SessionID       string       `json:"session_id"`
	Binding         api.Binding  `json:"binding"`
	Members         []Member     `json:"members"`
	ReviewAvailable bool         `json:"review_available"`
	Hands           []ReviewHand `json:"hands"`
}

func (h *Host) readReviewSession(ctx context.Context, user, sid string, full bool) (*Session, error) {
	s, release, err := h.readSession(ctx, sid)
	if err != nil {
		return nil, err
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	if !slices.ContainsFunc(s.Members, func(m Member) bool { return m.User == user }) {
		return nil, fail("FORBIDDEN")
	}
	if full && !fullReviewAvailable(s) {
		return nil, fail("REPLAY_NOT_AVAILABLE")
	}
	// Terminal sessions never advance; cold historical audits must not block a new game in the room.
	if s.Status == "ended" || s.Status == "cancelled" {
		release()
		release = nil
	}
	if s.Revision > 0 {
		if _, err = h.auditSession(s); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func reviewHandIndex(s *Session) ([]ReviewHand, error) {
	hands := []ReviewHand{}
	seen := map[string]bool{}
	active := -1
	for step, commit := range s.History {
		for _, change := range commit.Lifecycle {
			if change.Kind != "hand_started" {
				continue
			}
			if active >= 0 || change.Progress == nil || change.Progress.HandID == "" || seen[change.Progress.HandID] {
				return nil, fail("CORRUPT_STATE")
			}
			seen[change.Progress.HandID] = true
			hands = append(hands, ReviewHand{HandID: change.Progress.HandID, Number: len(hands) + 1, Progress: copyPersisted(*change.Progress), Status: "in_progress", StartStep: step, EndStep: len(s.History) - 1, Changes: map[string]int64{}})
			active = len(hands) - 1
		}
		if active >= 0 {
			hand := &hands[active]
			for _, batch := range commit.Ledger {
				for _, line := range batch.Transfers {
					from, ok := checkedAdd(hand.Changes[line.From], -line.Amount)
					if !ok {
						return nil, fail("CORRUPT_STATE")
					}
					hand.Changes[line.From] = from
					to, ok := checkedAdd(hand.Changes[line.To], line.Amount)
					if !ok {
						return nil, fail("CORRUPT_STATE")
					}
					hand.Changes[line.To] = to
				}
			}
		}
		for _, change := range commit.Lifecycle {
			if change.Kind != "hand_ended" {
				continue
			}
			if active < 0 || change.Progress != nil && change.Progress.HandID != hands[active].HandID {
				return nil, fail("CORRUPT_STATE")
			}
			hand := &hands[active]
			hand.EndStep = step
			hand.Status = "completed"
			hand.Result = slices.Clone(change.Result)
			active = -1
		}
	}
	if active >= 0 {
		switch s.Status {
		case "ended":
			return nil, fail("CORRUPT_STATE")
		case "cancelled":
			hands[active].Status = "interrupted"
		case "paused":
			hands[active].Status = "paused"
		}
	}
	for i := range hands {
		hands[i].Steps = hands[i].EndStep - hands[i].StartStep + 1
	}
	return hands, nil
}

func (h *Host) ReviewHands(ctx context.Context, user, sid string) (ReviewHandList, error) {
	s, err := h.readReviewSession(ctx, user, sid, false)
	if err != nil {
		return ReviewHandList{}, err
	}
	hands, err := reviewHandIndex(s)
	if err != nil {
		return ReviewHandList{}, err
	}
	return ReviewHandList{SessionID: s.ID, Binding: copyPersisted(s.Binding), Members: slices.Clone(s.Members), ReviewAvailable: fullReviewAvailable(s), Hands: hands}, nil
}
