package sqlstore

import (
	"database/sql"
	"errors"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

func (r *reader) sessionSummary(id string) error {
	if !r.visit("session", id) {
		return nil
	}
	var value storage.Session
	var row storage.SessionRow
	var binding string
	var result sql.NullString
	err := r.one("SELECT revision,room_id,binding_json,verification_policy,status,head_step,service_seq,result_json FROM sessions WHERE id=?", id).Scan(&row.Revision, &value.RoomID, &binding, &value.VerificationPolicy, &value.Status, &value.Revision, &row.TotalServices, &result)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Sessions[id] = row
		return nil
	}
	if err != nil {
		return err
	}
	value.ID = id
	if err = decode(binding, &value.Binding); err != nil {
		return err
	}
	if result.Valid {
		value.Result = []byte(result.String)
	}
	value.Members, err = r.members("session_members", "session_id", id)
	if err != nil {
		return err
	}
	row.TotalSteps = value.Revision
	row.Value = &value
	r.out.Sessions[id] = row
	return nil
}
func (r *reader) session(id string) error {
	if !r.visit("session", id) {
		return nil
	}
	var value storage.Session
	var row storage.SessionRow
	var binding, start string
	var result, recordDigest sql.NullString
	err := r.one("SELECT revision,room_id,binding_json,start_json,verification_policy,status,head_step,service_seq,result_json,audit_record_digest FROM sessions WHERE id=?", id).Scan(&row.Revision, &value.RoomID, &binding, &start, &value.VerificationPolicy, &value.Status, &value.Revision, &row.TotalServices, &result, &recordDigest)
	if errors.Is(err, sql.ErrNoRows) {
		r.out.Sessions[id] = row
		return nil
	}
	if err != nil {
		return err
	}
	value.ID = id
	value.StoredRecordDigest = recordDigest.String
	if err = decode(binding, &value.Binding); err != nil {
		return err
	}
	if err = decode(start, &value.Start); err != nil {
		return err
	}
	if result.Valid {
		value.Result = []byte(result.String)
	}
	value.Members, err = r.members("session_members", "session_id", id)
	if err != nil {
		return err
	}
	var stateRevision uint64
	var version, digest, progress, pending, checkpoint sql.NullString
	var stateData []byte
	var runtime, timers string
	var wake sql.NullInt64
	var ready bool
	blobFields := "state_version,state_data,state_digest"
	if r.q.HeadOnly {
		blobFields = "NULL,NULL,NULL"
	}
	err = r.one("SELECT head_step,"+blobFields+",runtime_json,timers_json,progress_json,pending_hand_id,checkpoint_json,next_wakeup_at,entropy_pending FROM session_states WHERE session_id=?", id).Scan(&stateRevision, &version, &stateData, &digest, &runtime, &timers, &progress, &pending, &checkpoint, &wake, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrCorrupt
	}
	if err != nil {
		return err
	}
	if stateRevision != value.Revision {
		return storage.ErrCorrupt
	}
	value.Blob = api.StateBlob{Version: version.String, Data: stateData, Digest: digest.String}
	value.PendingDeal = pending.String
	if err = decode(runtime, &value.Runtime); err != nil {
		return err
	}
	if err = decode(timers, &value.Timers); err != nil {
		return err
	}
	if progress.Valid {
		if err = decode(progress.String, &value.Progress); err != nil {
			return err
		}
	}
	if checkpoint.Valid {
		if err = decode(checkpoint.String, &value.Checkpoint); err != nil {
			return err
		}
	}
	row.Value = &value
	row.TotalSteps = value.Revision
	if ready != storage.MaterialPending(&value) {
		return storage.ErrCorrupt
	}
	row.WakeAt = fromNanos(wake)
	if r.q.HeadOnly {
		r.out.Sessions[id] = row
		return nil
	}
	from := r.q.HistoryFrom
	if r.q.HistorySessionID != "" && r.q.HistorySessionID != id {
		from = 0
	}
	if from > value.Revision {
		return storage.ErrCorrupt
	}
	row.HistoryFrom = from
	rows, err := r.rows("SELECT step,input_id,commit_data,state_digest FROM session_commits WHERE session_id=? AND step>? ORDER BY step", id, row.HistoryFrom)
	if err != nil {
		return err
	}
	for rows.Next() {
		var step uint64
		var input sql.NullString
		var stateDigest string
		var data []byte
		var commit storage.Commit
		if err = rows.Scan(&step, &input, &data, &stateDigest); err != nil {
			_ = rows.Close()
			return err
		}
		if step != row.HistoryFrom+uint64(len(value.History))+1 {
			_ = rows.Close()
			return storage.ErrCorrupt
		}
		if err = decode(string(data), &commit); err != nil {
			_ = rows.Close()
			return err
		}
		if commit.Digest != stateDigest || commit.Input == nil && input.Valid || commit.Input != nil && (!input.Valid || input.String != commit.Input.ID) {
			_ = rows.Close()
			return storage.ErrCorrupt
		}
		value.History = append(value.History, commit)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if row.HistoryFrom+uint64(len(value.History)) != value.Revision {
		return storage.ErrCorrupt
	}
	rows, err = r.rows("SELECT seq,at_step,kind,event_data FROM session_service_events WHERE session_id=? ORDER BY seq", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var seq, atStep uint64
		var kind string
		var data []byte
		var event storage.ServiceEvent
		if err = rows.Scan(&seq, &atStep, &kind, &data); err != nil {
			_ = rows.Close()
			return err
		}
		if seq != uint64(len(value.ServiceEvents)+1) {
			_ = rows.Close()
			return storage.ErrCorrupt
		}
		if err = decode(string(data), &event); err != nil {
			_ = rows.Close()
			return err
		}
		if event.Revision != atStep || event.Kind != kind {
			_ = rows.Close()
			return storage.ErrCorrupt
		}
		value.ServiceEvents = append(value.ServiceEvents, event)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if uint64(len(value.ServiceEvents)) != row.TotalServices {
		return storage.ErrCorrupt
	}
	rows, err = r.rows("SELECT hand_id,request_id,previous_step,material_data FROM deal_materials WHERE session_id=? ORDER BY previous_step,hand_id", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var data []byte
		var material fairness.Material
		var hand, request string
		var previous uint64
		if err = rows.Scan(&hand, &request, &previous, &data); err != nil {
			_ = rows.Close()
			return err
		}
		if err = decode(string(data), &material); err != nil {
			_ = rows.Close()
			return err
		}
		if material.Commitment.Context.HandID != hand || material.Commitment.Context.RequestID != request || material.Commitment.Context.PreviousRevision != previous {
			_ = rows.Close()
			return storage.ErrCorrupt
		}
		value.Deals = append(value.Deals, material)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	row.TotalDeals = uint64(len(value.Deals))
	value.Accounts = map[string]api.Account{}
	row.InitialAccounts = map[string]api.Account{}
	rows, err = r.rows("SELECT account_id,unit,initial_balance,balance FROM session_accounts WHERE session_id=? ORDER BY account_id", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var account api.Account
		var initial int64
		if err = rows.Scan(&account.ID, &account.Unit, &initial, &account.Balance); err != nil {
			_ = rows.Close()
			return err
		}
		value.Accounts[account.ID] = account
		first := account
		first.Balance = initial
		row.InitialAccounts[account.ID] = first
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if err = r.readLedger(&row); err != nil {
		return err
	}
	if err = r.readHands(&row); err != nil {
		return err
	}
	if err = r.readSegments(&row); err != nil {
		return err
	}
	r.out.Sessions[id] = row
	return nil
}
func (r *reader) readLedger(row *storage.SessionRow) error {
	rows, err := r.rows(`SELECT b.batch_id,b.step,b.batch_position,b.reason_code,b.unit,b.details_json,t.position,t.from_account_id,t.to_account_id,t.amount FROM ledger_batches b LEFT JOIN ledger_transfers t ON t.session_id=b.session_id AND t.batch_id=b.batch_id WHERE b.session_id=? ORDER BY b.step,b.batch_position,t.position`, row.Value.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	lastID := ""
	var lastStep uint64
	positionInStep := 0
	for rows.Next() {
		var item storage.LedgerRecord
		var details, from, to sql.NullString
		var position, amount sql.NullInt64
		if err = rows.Scan(&item.Batch.ID, &item.Step, &item.Position, &item.Batch.Reason, &item.Batch.Unit, &details, &position, &from, &to, &amount); err != nil {
			return err
		}
		if item.Batch.ID != lastID {
			if item.Step != lastStep {
				positionInStep = 0
				lastStep = item.Step
			}
			if item.Position != positionInStep {
				return storage.ErrCorrupt
			}
			positionInStep++
			if details.Valid {
				item.Batch.Details = []byte(details.String)
			}
			row.Ledger = append(row.Ledger, item)
			lastID = item.Batch.ID
		}
		if position.Valid {
			batch := &row.Ledger[len(row.Ledger)-1].Batch
			if position.Int64 != int64(len(batch.Transfers)) || !from.Valid || !to.Valid || !amount.Valid {
				return storage.ErrCorrupt
			}
			batch.Transfers = append(batch.Transfers, api.Transfer{From: from.String, To: to.String, Amount: amount.Int64})
		}
	}
	return rows.Err()
}
func (r *reader) readHands(row *storage.SessionRow) error {
	rows, err := r.rows("SELECT hand_id,hand_number,start_step,end_step,progress_json,result_json,changes_json FROM session_hands WHERE session_id=? ORDER BY hand_number", row.Value.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	row.Hands = []storage.Hand{}
	for rows.Next() {
		var hand storage.Hand
		var end sql.NullInt64
		var progress, changes string
		var result sql.NullString
		if err = rows.Scan(&hand.ID, &hand.Number, &hand.StartStep, &end, &progress, &result, &changes); err != nil {
			return err
		}
		if end.Valid {
			hand.EndStep = uint64(end.Int64)
		}
		if err = decode(progress, &hand.Progress); err != nil {
			return err
		}
		if err = decode(changes, &hand.Changes); err != nil {
			return err
		}
		if result.Valid {
			hand.Result = []byte(result.String)
		}
		row.Hands = append(row.Hands, hand)
	}
	return rows.Err()
}
func (r *reader) readSegments(row *storage.SessionRow) error {
	rows, err := r.rows("SELECT segment_number,hand_id,from_step,hand_start_step,to_step,previous_digest,record_digest,state_digest FROM session_audit_segments WHERE session_id=? ORDER BY segment_number", row.Value.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var segment storage.AuditSegment
		if err = rows.Scan(&segment.Number, &segment.HandID, &segment.FromStep, &segment.HandStartStep, &segment.ToStep, &segment.PreviousDigest, &segment.RecordDigest, &segment.StateDigest); err != nil {
			return err
		}
		row.Segments = append(row.Segments, segment)
	}
	return rows.Err()
}
