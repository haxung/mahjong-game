package backend

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

const ProtocolVersion = "v1.0.0"

func fail(code string) error { return &api.Error{Code: code} }
func code(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "SERVICE_UNAVAILABLE"
}
func id() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func digest(b []byte) string   { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func jsonBytes(v any) []byte   { b, _ := json.Marshal(v); return b }
func fingerprint(v any) string { return digest(jsonBytes(v)) }

type Member = storage.Member
type Continuation = storage.Continuation
type Room = storage.Room
type Timer = storage.Timer
type Commit = storage.Commit
type ServiceEvent = storage.ServiceEvent
type Ticket = storage.Ticket
type Reservation = storage.Reservation
type Receipt = storage.Receipt
type Session storage.Session
type Data struct {
	RoomCodes    map[string]*RoomCode     `json:"room_codes"`
	CodePools    map[string]*RoomCodePool `json:"code_pools"`
	Rooms        map[string]*Room         `json:"rooms"`
	Sessions     map[string]*Session      `json:"sessions"`
	Tickets      map[string]*Ticket       `json:"tickets"`
	Reservations map[string]*Reservation  `json:"reservations"`
	Receipts     map[string]Receipt       `json:"receipts"`
}

func (d *Data) init() {
	if d.RoomCodes == nil {
		d.RoomCodes = map[string]*RoomCode{}
	}
	if d.CodePools == nil {
		d.CodePools = map[string]*RoomCodePool{}
	}
	if d.Rooms == nil {
		d.Rooms = map[string]*Room{}
	}
	if d.Sessions == nil {
		d.Sessions = map[string]*Session{}
	}
	if d.Tickets == nil {
		d.Tickets = map[string]*Ticket{}
	}
	if d.Reservations == nil {
		d.Reservations = map[string]*Reservation{}
	}
	if d.Receipts == nil {
		d.Receipts = map[string]Receipt{}
	}
}

type Request struct {
	TargetSeat         api.SeatID      `json:"target_seat,omitempty"`
	TargetUser         *string         `json:"target_user,omitempty"`
	SwapID             string          `json:"swap_id,omitempty"`
	JoinCode           string          `json:"join_code,omitempty"`
	ContinuationID     string          `json:"continuation_id,omitempty"`
	BotCount           *int            `json:"bot_count,omitempty"`
	TicketID           string          `json:"ticket_id,omitempty"`
	ReservationID      string          `json:"reservation_id,omitempty"`
	VerificationPolicy string          `json:"verification_policy,omitempty"`
	Protocol           string          `json:"protocol_version"`
	ID                 string          `json:"request_id"`
	Type               string          `json:"type"`
	RoomID             string          `json:"room_id,omitempty"`
	SessionID          string          `json:"session_id,omitempty"`
	Engine             string          `json:"engine_id,omitempty"`
	Config             json.RawMessage `json:"config,omitempty"`
	DecisionID         string          `json:"decision_id,omitempty"`
	ActionID           string          `json:"action_id,omitempty"`
	Parameters         json.RawMessage `json:"parameters,omitempty"`
}
type Response = storage.Response
type View struct {
	Audit       *AuditReport          `json:"audit,omitempty"`
	Commitments []fairness.Commitment `json:"commitments,omitempty"`
	SessionID   string                `json:"session_id"`
	Status      string                `json:"status"`
	Observation api.Observation       `json:"observation"`
	Timers      []Timer               `json:"timers"`
}
