package backend

import (
	"context"
	"encoding/json"
	"slices"

	api "mahjong/pkg/engineapi"
)

type ReviewSeat struct {
	Seat        api.SeatID      `json:"seat"`
	Observation api.Observation `json:"observation"`
}
type ReviewFrame struct {
	Step        int          `json:"step"`
	SessionStep int          `json:"session_step"`
	Revision    uint64       `json:"revision"`
	Views       []ReviewSeat `json:"views"`
}
type ReviewPage struct {
	SessionID    string        `json:"session_id"`
	HandID       string        `json:"hand_id"`
	StartStep    int           `json:"start_step"`
	SessionSteps int           `json:"session_steps"`
	Steps        int           `json:"steps"`
	From         int           `json:"from"`
	Mode         string        `json:"mode"`
	Binding      api.Binding   `json:"binding"`
	Members      []Member      `json:"members"`
	Frames       []ReviewFrame `json:"frames"`
}

func fullReviewAvailable(s *Session) bool {
	return s.Status == "ended" || s.Status == "cancelled"
}

// Review composes seat observations only after authorization; opaque rule state
// and entropy never become part of the replay response.
func (h *Host) Review(ctx context.Context, user, sid, handID, mode string, from, limit int) (out ReviewPage, err error) {
	if handID == "" || mode != "all" && mode != "self" || from < 0 || limit < 1 || limit > 64 {
		return out, fail("INVALID_PARAMETERS")
	}
	s, err := h.readReviewSession(ctx, user, sid, mode == "all")
	if err != nil {
		return out, err
	}
	hands, err := reviewHandIndex(s)
	if err != nil {
		return out, err
	}
	index := slices.IndexFunc(hands, func(hand ReviewHand) bool { return hand.HandID == handID })
	if index < 0 {
		return out, fail("NOT_FOUND")
	}
	hand := hands[index]
	if from >= hand.Steps {
		return out, fail("INVALID_PARAMETERS")
	}
	e, err := h.engine(s.Binding)
	if err != nil {
		return out, err
	}
	out = ReviewPage{SessionID: s.ID, HandID: hand.HandID, StartStep: hand.StartStep, SessionSteps: len(s.History), Steps: hand.Steps, From: from, Mode: mode, Binding: copyPersisted(s.Binding), Members: slices.Clone(s.Members), Frames: []ReviewFrame{}}
	err = protect(func() error {
		var state api.State
		start := hand.StartStep + from
		end := min(start+limit, hand.EndStep+1)
		for i, c := range s.History[:end] {
			if err := ctx.Err(); err != nil {
				return err
			}
			for _, event := range c.Events {
				state, err = e.Reduce(state, event)
				if err != nil {
					return err
				}
			}
			blob, err := e.Encode(state)
			if err != nil {
				return err
			}
			if blob.Digest != c.Digest {
				return fail("CORRUPT_STATE")
			}
			if i < start {
				continue
			}
			frame := ReviewFrame{Step: i - hand.StartStep, SessionStep: i, Revision: uint64(i + 1), Views: []ReviewSeat{}}
			for _, m := range s.Members {
				if mode == "self" && m.User != user {
					continue
				}
				obs, err := e.Observe(state, api.Viewer{SeatID: m.Seat})
				if err != nil {
					return err
				}
				if obs.Version != s.Binding.Descriptor.ViewVersion || !json.Valid(obs.Public) || len(obs.Private) > 0 && !json.Valid(obs.Private) {
					return fail("ENGINE_INVARIANT_BROKEN")
				}
				obs.Actions = nil
				frame.Views = append(frame.Views, ReviewSeat{Seat: m.Seat, Observation: obs})
			}
			out.Frames = append(out.Frames, frame)
		}
		return nil
	})
	if err != nil {
		return ReviewPage{}, err
	}
	return out, nil
}
