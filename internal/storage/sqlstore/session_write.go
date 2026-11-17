package sqlstore

import (
	"encoding/json"
	"reflect"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
)

func nullableJSON(value any) (any, error) {
	if raw, ok := value.(json.RawMessage); ok {
		if len(raw) == 0 {
			return nil, nil
		}
		return string(raw), nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if string(b) == "null" {
		return nil, nil
	}
	return string(b), nil
}
func (w *writer) session(change storage.SessionChange) error {
	s := &change.Head
	if s.ID != change.ID || s.Revision != change.ExpectedStep+uint64(len(change.Commits)) || len(s.History) > 0 || len(s.Deals) > 0 || len(s.ServiceEvents) > 0 {
		return storage.ErrInvalidMutation
	}
	binding, err := jsonText(s.Binding)
	if err != nil {
		return err
	}
	start, err := jsonText(s.Start)
	if err != nil {
		return err
	}
	result, err := nullableJSON(s.Result)
	if err != nil {
		return err
	}
	var ended any
	if s.Status == "ended" || s.Status == "cancelled" {
		ended = w.at
	}
	if change.Expected == 0 {
		if change.ExpectedStep != 0 || change.ExpectedDeals != 0 || change.ExpectedServices != 0 {
			return storage.ErrConflict
		}
		err = w.exec("INSERT INTO sessions(id,room_id,revision,binding_json,start_json,verification_policy,status,head_step,service_seq,audit_record_digest,result_json,created_at,ended_at) VALUES(?,?,1,?,?,?,?,?,?,?,?,?,?)", s.ID, s.RoomID, binding, start, s.VerificationPolicy, s.Status, s.Revision, len(change.Services), optional(change.RecordDigest), result, w.at, ended)
		if err != nil {
			return err
		}
		for i, m := range s.Members {
			if err = w.member("session_members", "session_id", s.ID, i, m); err != nil {
				return err
			}
		}
	} else {
		r := reader{store: w.store, tx: w.tx, ctx: w.ctx}
		members, err := r.members("session_members", "session_id", s.ID)
		if err != nil {
			return err
		}
		if !storage.SameJSON(members, s.Members) {
			return storage.ErrCorrupt
		}
		err = w.cas("UPDATE sessions SET revision=revision+1,status=?,head_step=?,service_seq=?,audit_record_digest=?,result_json=?,ended_at=COALESCE(ended_at,?) WHERE id=? AND revision=? AND head_step=? AND service_seq=? AND room_id=? AND binding_json=? AND start_json=? AND verification_policy=?", s.Status, s.Revision, change.ExpectedServices+uint64(len(change.Services)), optional(change.RecordDigest), result, ended, s.ID, change.Expected, change.ExpectedStep, change.ExpectedServices, s.RoomID, binding, start, s.VerificationPolicy)
		if err != nil {
			return err
		}
	}
	var deals uint64
	if err = w.tx.QueryRowContext(w.ctx, w.store.bind("SELECT COUNT(*) FROM deal_materials WHERE session_id=?"), s.ID).Scan(&deals); err != nil {
		return err
	}
	if deals != change.ExpectedDeals {
		return storage.ErrConflict
	}
	r := reader{store: w.store, tx: w.tx, ctx: w.ctx}
	accounts := map[string]api.Account{}
	rows, err := r.rows("SELECT account_id,unit,balance FROM session_accounts WHERE session_id=?", s.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var account api.Account
		if err = rows.Scan(&account.ID, &account.Unit, &account.Balance); err != nil {
			_ = rows.Close()
			return err
		}
		accounts[account.ID] = account
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	original := map[string]api.Account{}
	for id, account := range accounts {
		original[id] = account
	}
	for i, record := range change.Commits {
		step := change.ExpectedStep + uint64(i+1)
		if step > 1 && len(record.InitialAccounts) > 0 {
			return storage.ErrCorrupt
		}
		if err = storage.ApplyAccounts(accounts, record); err != nil {
			return err
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return err
		}
		var input any
		if record.Input != nil {
			input = record.Input.ID
		}
		if err = w.exec("INSERT INTO session_commits(session_id,step,input_id,commit_data,state_digest) VALUES(?,?,?,?,?)", s.ID, step, input, encoded, record.Digest); err != nil {
			return err
		}
		for _, initial := range record.InitialAccounts {
			if err = w.exec("INSERT INTO session_accounts(session_id,account_id,unit,initial_balance,balance) VALUES(?,?,?,?,?)", s.ID, initial.ID, initial.Unit, initial.Balance, initial.Balance); err != nil {
				return err
			}
		}
		for position, batch := range record.Ledger {
			details, err := nullableJSON(batch.Details)
			if err != nil {
				return err
			}
			if err = w.exec("INSERT INTO ledger_batches(session_id,batch_id,step,batch_position,reason_code,unit,details_json) VALUES(?,?,?,?,?,?,?)", s.ID, batch.ID, step, position, batch.Reason, batch.Unit, details); err != nil {
				return err
			}
			for j, transfer := range batch.Transfers {
				if err = w.exec("INSERT INTO ledger_transfers(session_id,batch_id,position,from_account_id,to_account_id,amount) VALUES(?,?,?,?,?,?)", s.ID, batch.ID, j, transfer.From, transfer.To, transfer.Amount); err != nil {
					return err
				}
			}
		}
	}
	if !reflect.DeepEqual(accounts, s.Accounts) {
		return storage.ErrCorrupt
	}
	for id, account := range accounts {
		if old, ok := original[id]; ok && old == account {
			continue
		}
		if err = w.exec("UPDATE session_accounts SET balance=? WHERE session_id=? AND account_id=? AND unit=?", account.Balance, s.ID, id, account.Unit); err != nil {
			return err
		}
	}
	for i, event := range change.Services {
		if event.Revision > s.Revision {
			return storage.ErrCorrupt
		}
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if err = w.exec("INSERT INTO session_service_events(session_id,seq,at_step,kind,event_data) VALUES(?,?,?,?,?)", s.ID, change.ExpectedServices+uint64(i+1), event.Revision, event.Kind, data); err != nil {
			return err
		}
	}
	for _, material := range change.Deals {
		context := material.Commitment.Context
		if context.SessionID != s.ID {
			return storage.ErrCorrupt
		}
		data, err := json.Marshal(material)
		if err != nil {
			return err
		}
		if err = w.exec("INSERT INTO deal_materials(session_id,hand_id,request_id,previous_step,material_data) VALUES(?,?,?,?,?)", s.ID, context.HandID, context.RequestID, context.PreviousRevision, data); err != nil {
			return err
		}
	}
	old := storage.SessionRow{Value: s}
	if err = r.readHands(&old); err != nil {
		return err
	}
	hands, err := storage.AdvanceHands(old.Hands, change.Commits, change.ExpectedStep)
	if err != nil {
		return err
	}
	for i, hand := range hands {
		if i < len(old.Hands) && storage.SameJSON(hand, old.Hands[i]) {
			continue
		}
		progress, err := jsonText(hand.Progress)
		if err != nil {
			return err
		}
		changes, err := jsonText(hand.Changes)
		if err != nil {
			return err
		}
		var end any
		if hand.EndStep > 0 {
			end = hand.EndStep
		}
		var result any
		if len(hand.Result) > 0 {
			result = string(hand.Result)
		}
		if i >= len(old.Hands) {
			err = w.exec("INSERT INTO session_hands(session_id,hand_id,hand_number,start_step,end_step,progress_json,result_json,changes_json) VALUES(?,?,?,?,?,?,?,?)", s.ID, hand.ID, hand.Number, hand.StartStep, end, progress, result, changes)
		} else {
			err = w.exec("UPDATE session_hands SET end_step=?,result_json=?,changes_json=? WHERE session_id=? AND hand_id=?", end, result, changes, s.ID, hand.ID)
		}
		if err != nil {
			return err
		}
	}
	if err = r.readSegments(&old); err != nil {
		return err
	}
	previousTo, previousNumber := uint64(0), uint64(0)
	previousDigest := ""
	if len(old.Segments) > 0 {
		last := old.Segments[len(old.Segments)-1]
		previousTo = last.ToStep
		previousNumber = last.Number
		previousDigest = last.RecordDigest
	}
	for _, segment := range change.Segments {
		if segment.Number != previousNumber+1 || segment.FromStep != previousTo+1 || segment.ToStep <= change.ExpectedStep || segment.ToStep > s.Revision || previousDigest != "" && segment.PreviousDigest != previousDigest {
			return storage.ErrCorrupt
		}
		matched := false
		for _, hand := range hands {
			if hand.ID == segment.HandID && hand.StartStep == segment.HandStartStep && hand.EndStep == segment.ToStep {
				matched = true
			}
		}
		if !matched || segment.StateDigest != change.Commits[segment.ToStep-change.ExpectedStep-1].Digest {
			return storage.ErrCorrupt
		}
		if err = w.exec("INSERT INTO session_audit_segments(session_id,segment_number,hand_id,from_step,hand_start_step,to_step,previous_digest,record_digest,state_digest) VALUES(?,?,?,?,?,?,?,?,?)", s.ID, segment.Number, segment.HandID, segment.FromStep, segment.HandStartStep, segment.ToStep, segment.PreviousDigest, segment.RecordDigest, segment.StateDigest); err != nil {
			return err
		}
		previousTo = segment.ToStep
		previousNumber = segment.Number
		previousDigest = segment.RecordDigest
	}
	runtime, err := jsonText(s.Runtime)
	if err != nil {
		return err
	}
	timers, err := jsonText(s.Timers)
	if err != nil {
		return err
	}
	progress, err := nullableJSON(s.Progress)
	if err != nil {
		return err
	}
	checkpoint, err := nullableJSON(s.Checkpoint)
	if err != nil {
		return err
	}
	wake := nanos(change.NextWakeAt)
	var version, state, digest any
	if s.Blob.Version != "" {
		version = s.Blob.Version
		state = s.Blob.Data
		digest = s.Blob.Digest
	}
	return w.exec("INSERT INTO session_states(session_id,head_step,state_version,state_data,state_digest,runtime_json,timers_json,progress_json,pending_hand_id,next_wakeup_at,checkpoint_json,entropy_pending) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(session_id) DO UPDATE SET head_step=excluded.head_step,state_version=excluded.state_version,state_data=excluded.state_data,state_digest=excluded.state_digest,runtime_json=excluded.runtime_json,timers_json=excluded.timers_json,progress_json=excluded.progress_json,pending_hand_id=excluded.pending_hand_id,next_wakeup_at=excluded.next_wakeup_at,checkpoint_json=excluded.checkpoint_json,entropy_pending=excluded.entropy_pending", s.ID, s.Revision, version, state, digest, runtime, timers, progress, optional(s.PendingDeal), wake, checkpoint, flag(storage.MaterialPending(s)))
}
