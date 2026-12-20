package backend

import (
	"context"
	"math/rand/v2"

	"strings"
	"time"

	api "mahjong/pkg/engineapi"
)

var botNames = [...]string{"阿尔法", "贝塔", "伽马", "德尔塔", "艾普西龙", "泽塔", "伊塔", "西塔", "约塔", "卡帕", "拉姆达", "缪", "纽", "克西", "奥密克戎", "派", "柔", "西格玛", "陶", "宇普西龙", "斐", "卡伊", "普西", "欧米伽"}

func chooseBotName(members []Member) string {
	available := make([]string, 0, len(botNames))
	for _, name := range botNames {
		used := false
		for _, member := range members {
			if member.Name == name || member.User == name {
				used = true
				break
			}
		}
		if !used {
			available = append(available, name)
		}
	}
	return available[rand.IntN(len(available))]
}

const botPrefix = "bot/"
const botDelay = 500 * time.Millisecond
const botBudget = 200 * time.Millisecond

// BotPolicy receives only the seat's observation and returns one of its legal options.
// Implementations must respect context cancellation and be safe for concurrent calls.
type BotPolicy interface {
	ID() string
	Choose(context.Context, api.SeatID, api.Observation) (api.ActionOption, error)
}

func WithBotPolicy(engine string, policy BotPolicy) HostOption {
	return func(h *Host) error {
		if engine == "" || policy == nil || policy.ID() == "" || h.engines[engine] == nil {
			return fail("INVALID_BOT_POLICY")
		}
		if h.botPolicies == nil {
			h.botPolicies = map[string]BotPolicy{}
			h.botSlots = make(chan struct{}, 8)
		}
		if h.botPolicies[engine] != nil {
			return fail("INVALID_BOT_POLICY")
		}
		h.botPolicies[engine] = policy
		return nil
	}
}

// WithBotDelay controls presentation pacing without changing legal actions or deadlines.
func WithBotDelay(delay time.Duration) HostOption {
	return func(h *Host) error {
		if delay < 0 || delay > 2*time.Second {
			return fail("INVALID_BOT_DELAY")
		}
		h.botDelay = delay
		return nil
	}
}

// IsBotUser reserves service-owned identities across every login adapter.
func IsBotUser(user string) bool { return strings.HasPrefix(user, botPrefix) }
func humanCount(members []Member) int {
	n := 0
	for _, m := range members {
		if m.Bot == "" {
			n++
		}
	}
	return n
}
func (h *Host) setBots(r *Room, user string, count int) error {
	if r.Kind == RoomMatch || r.Status != "waiting" {
		return fail("INVALID_STATE")
	}
	if r.Host != user {
		return fail("FORBIDDEN")
	}
	if count < 0 || count > 3 {
		return fail("INVALID_PARAMETERS")
	}
	if humanCount(r.Members)+count > r.Binding.Rules.SeatCount {
		return fail("ROOM_FULL")
	}
	policy := h.botPolicies[r.Binding.Descriptor.EngineID]
	if count > 0 && policy == nil {
		return fail("BOT_UNSUPPORTED")
	}
	kept := make([]Member, 0, len(r.Members))
	remaining := count
	for _, m := range r.Members {
		if m.Bot == "" {
			kept = append(kept, m)
		} else if remaining > 0 {
			kept = append(kept, m)
			remaining--
		}
	}
	if len(kept) != len(r.Members) {
		r.SeatSwap = nil
	}
	r.Members = kept
	for remaining > 0 {
		name := chooseBotName(r.Members)
		addMember(r, botPrefix+id())
		r.Members[len(r.Members)-1].Name = name
		r.Members[len(r.Members)-1].Bot = policy.ID()
		r.Members[len(r.Members)-1].Ready = true
		remaining--
	}
	return nil
}
func (h *Host) checkBots(binding api.Binding, members []Member) error {
	for _, m := range members {
		if (m.Bot != "") != IsBotUser(m.User) {
			return fail("CORRUPT_STATE")
		}
		if m.Bot != "" {
			p := h.botPolicies[binding.Descriptor.EngineID]
			if p == nil || p.ID() != m.Bot {
				return fail("VERSION_UNSUPPORTED")
			}
		}
	}
	return nil
}

type botJob struct {
	room, session, user, decision, policy, engine string
	seat                                          api.SeatID
	obs                                           api.Observation
}

func (h *Host) nextBot(ctx context.Context, rid string) (*botJob, error) {
	release, err := h.locks.acquire(ctx, "room:"+rid)
	if err != nil {
		return nil, err
	}
	defer release()
	_, data, err := h.readRoom(ctx, rid)
	if err != nil {
		return nil, err
	}
	room := data.Rooms[rid]
	if room == nil || room.Status != "running" {
		return nil, nil
	}
	s := data.Sessions[room.SessionID]
	if s == nil || s.Status != "running" {
		return nil, nil
	}
	for _, dec := range s.Runtime.Decisions {
		ready := false
		for _, timer := range s.Timers {
			if timer.Kind == "decision" && timer.ID == dec.ID {
				duration, ok := duration(dec.DeadlineClass)
				if ok && !h.now().Before(timer.Deadline.Add(-duration).Add(h.botDelay)) && h.now().Before(timer.Deadline) {
					ready = true
				}
			}
		}
		if !ready {
			continue
		}
		for _, m := range room.Members {
			if m.Bot == "" {
				continue
			}
			actor := false
			for _, seat := range dec.Actors {
				actor = actor || seat == m.Seat
			}
			if !actor {
				continue
			}
			view, err := h.observe(s, m.User, s.Blob)
			if err != nil {
				return nil, err
			}
			if len(view.Observation.Actions) == 0 {
				continue
			}
			return &botJob{room: rid, session: s.ID, user: m.User, decision: dec.ID, policy: m.Bot, engine: room.Binding.Descriptor.EngineID, seat: m.Seat, obs: view.Observation}, nil
		}
	}
	return nil, nil
}
func (h *Host) tickBots(ctx context.Context, rid string) error {
	if h.botSlots == nil {
		return nil
	}
	select {
	case h.botSlots <- struct{}{}:
		defer func() { <-h.botSlots }()
	default:
		return nil
	}
	release, ok := h.botLocks.try("room:" + rid)
	if !ok {
		return nil
	}
	defer release()
	job, err := h.nextBot(ctx, rid)
	if err != nil || job == nil {
		return err
	}
	// No room lock is held during policy computation.
	policy := h.botPoliciesForJob(job)
	if policy == nil {
		return fail("VERSION_UNSUPPORTED")
	}
	compute, cancel := context.WithTimeout(ctx, botBudget)
	defer cancel()
	var selected api.ActionOption
	err = protect(func() error { var err error; selected, err = policy.Choose(compute, job.seat, job.obs); return err })
	if err != nil {
		return err
	}
	if compute.Err() != nil {
		return compute.Err()
	}
	found := false
	for _, option := range job.obs.Actions {
		if option.ID == selected.ID {
			selected = option
			found = true
			break
		}
	}
	if !found {
		return fail("INVALID_BOT_ACTION")
	}
	// The usual command path rechecks the live decision, actor, deadline and action.
	response := h.execute(ctx, job.user, Request{Protocol: "v1.0.0", ID: "bot:" + fingerprint([]string{job.session, job.decision, string(job.seat)}), Type: "game.action", RoomID: job.room, SessionID: job.session, DecisionID: job.decision, ActionID: selected.ID, Parameters: selected.Parameters})
	switch response.Code {
	case "OK", "STALE_WINDOW", "INVALID_STATE", "DEADLINE_EXCEEDED", "ILLEGAL_ACTION", "STALE_DECISION", "ROOM_NOT_FOUND":
		return nil
	}
	return fail(response.Code)
}
func (h *Host) botPoliciesForJob(job *botJob) BotPolicy {
	p := h.botPolicies[job.engine]
	if p != nil && p.ID() == job.policy {
		return p
	}
	return nil
}
