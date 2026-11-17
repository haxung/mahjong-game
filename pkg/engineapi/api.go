// Package engineapi defines the versioned boundary between rules and the host.
package engineapi

import "encoding/json"

const Version = "engine-api/v1.0.0"
const DealProtocol = "hand-id/v1.0.0"

type SeatID string
type State any

type Descriptor struct {
	ImplementationID string          `json:"implementation_id"`
	DealProtocol     string          `json:"deal_protocol"`
	EngineID         string          `json:"engine_id"`
	EngineVersion    string          `json:"engine_version"`
	ArtifactDigest   string          `json:"artifact_digest"`
	APIVersion       string          `json:"api_version"`
	StateVersion     string          `json:"state_version"`
	EventVersion     string          `json:"event_version"`
	ViewVersion      string          `json:"view_version"`
	MinSeats         int             `json:"min_seats"`
	MaxSeats         int             `json:"max_seats"`
	ConfigSchema     json.RawMessage `json:"config_schema,omitempty"`
}
type RuleSpec struct {
	RulesetID            string          `json:"ruleset_id"`
	RulesetVersion       string          `json:"ruleset_version"`
	Config               json.RawMessage `json:"normalized_config"`
	ConfigHash           string          `json:"config_hash"`
	MatchKey             string          `json:"match_key"`
	SeatCount            int             `json:"seat_count"`
	InitializationSchema json.RawMessage `json:"initialization_schema,omitempty"`
}
type Binding struct {
	Descriptor Descriptor `json:"descriptor"`
	Rules      RuleSpec   `json:"rules"`
}
type StartRequest struct {
	HandID         string          `json:"hand_id"`
	SessionID      string          `json:"session_id"`
	Seats          []SeatID        `json:"seats"`
	Rules          RuleSpec        `json:"rules"`
	Initialization json.RawMessage `json:"initialization"`
	RandomMaterial []byte          `json:"random_material"`
}
type PlayerAction struct {
	SeatID     SeatID          `json:"seat_id"`
	DecisionID string          `json:"decision_id"`
	ActionID   string          `json:"action_id"`
	Parameters json.RawMessage `json:"parameters"`
}
type Timeout struct {
	DecisionID string `json:"decision_id"`
	Generation uint64 `json:"timer_generation"`
}
type Continuation struct {
	ID            string `json:"continuation_id"`
	DeadlineClass string `json:"deadline_class"`
}
type EntropyRequest struct {
	HandID string `json:"hand_id"`
	ID     string `json:"request_id"`
	Size   int    `json:"size"`
}
type Entropy struct {
	RequestID string `json:"request_id"`
	Material  []byte `json:"random_material"`
}
type Input struct {
	ID               string        `json:"input_id"`
	ExpectedRevision uint64        `json:"expected_revision"`
	Kind             string        `json:"kind"`
	Action           *PlayerAction `json:"player_action,omitempty"`
	Timeout          *Timeout      `json:"timeout,omitempty"`
	ContinueID       string        `json:"continuation_id,omitempty"`
	Entropy          *Entropy      `json:"entropy,omitempty"`
}
type Event struct {
	Type    string `json:"type"`
	Version string `json:"version"`
	Data    []byte `json:"data"`
}
type Decision struct {
	ID            string   `json:"decision_id"`
	Actors        []SeatID `json:"actors"`
	DeadlineClass string   `json:"deadline_class"`
}
type Runtime struct {
	Decisions []Decision      `json:"decisions,omitempty"`
	Continue  *Continuation   `json:"continue,omitempty"`
	Entropy   *EntropyRequest `json:"entropy,omitempty"`
}
type Transfer struct {
	From   string `json:"from_account"`
	To     string `json:"to_account"`
	Amount int64  `json:"amount"`
}
type LedgerBatch struct {
	ID        string          `json:"batch_id"`
	Reason    string          `json:"reason_code"`
	Unit      string          `json:"unit"`
	Transfers []Transfer      `json:"transfers"`
	Details   json.RawMessage `json:"details,omitempty"`
}
type Account struct {
	ID      string `json:"id"`
	Unit    string `json:"unit"`
	Balance int64  `json:"balance"`
}
type Progress struct {
	HandID     string          `json:"hand_id"`
	Dealer     SeatID          `json:"dealer_seat,omitempty"`
	RoundLabel string          `json:"round_label,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
}
type Lifecycle struct {
	Kind     string          `json:"kind"`
	Progress *Progress       `json:"progress,omitempty"`
	Result   json.RawMessage `json:"result,omitempty"`
}
type Transition struct {
	BaseRevision     uint64
	NextRevision     uint64
	NextState        State
	Events           []Event
	Runtime          Runtime
	InitialAccounts  []Account
	LedgerBatches    []LedgerBatch
	LifecycleChanges []Lifecycle
}
type ActionOption struct {
	ID         string          `json:"action_id"`
	Type       string          `json:"action_type"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}
type Viewer struct {
	SeatID SeatID
	Public bool
}
type Observation struct {
	Version string          `json:"version"`
	Public  json.RawMessage `json:"public"`
	Private json.RawMessage `json:"private,omitempty"`
	Actions []ActionOption  `json:"actions,omitempty"`
}
type StateBlob struct {
	Version string `json:"version"`
	Data    []byte `json:"data"`
	Digest  string `json:"digest"`
}

type Engine interface {
	Describe() Descriptor
	Normalize(json.RawMessage) (RuleSpec, error)
	Start(StartRequest) (Transition, error)
	Handle(State, Input) (Transition, error)
	Observe(State, Viewer) (Observation, error)
	Encode(State) (StateBlob, error)
	Decode(StateBlob) (State, error)
	// Reduce must accept nil state for the first initialization event.
	Reduce(State, Event) (State, error)
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code }
