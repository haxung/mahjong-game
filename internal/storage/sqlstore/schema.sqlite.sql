-- Foreign key enforcement must also be enabled on every runtime connection.
PRAGMA foreign_keys = ON;

CREATE TABLE schema_meta (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    version TEXT NOT NULL CHECK (length(version) > 0)
);

CREATE TABLE rooms (
    id TEXT PRIMARY KEY,
    revision BIGINT NOT NULL CHECK (revision > 0),
    host_user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('friend', 'match')),
    status TEXT NOT NULL CHECK (status IN ('waiting', 'running', 'closed')),
    current_session_id TEXT,
    binding_json TEXT NOT NULL,
    verification_policy TEXT NOT NULL CHECK (verification_policy IN ('participants', 'public', 'never')),
    control_json TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    continuation_deadline BIGINT,
    updated_at BIGINT NOT NULL,
    FOREIGN KEY (current_session_id) REFERENCES sessions(id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX rooms_status ON rooms(status, id);
CREATE INDEX rooms_continuation ON rooms(continuation_deadline, id);

CREATE TABLE room_members (
    room_id TEXT NOT NULL REFERENCES rooms(id),
    user_id TEXT NOT NULL,
    position BIGINT NOT NULL CHECK (position >= 0),
    seat_id TEXT NOT NULL,
    display_name TEXT,
    bot_strategy TEXT,
    ready SMALLINT NOT NULL CHECK (ready IN (0, 1)),
    PRIMARY KEY (room_id, user_id),
    UNIQUE (room_id, seat_id),
    UNIQUE (room_id, position)
);
CREATE INDEX room_members_user ON room_members(user_id, room_id);

CREATE TABLE user_claims (
    user_id TEXT PRIMARY KEY,
    revision BIGINT NOT NULL CHECK (revision > 0),
    room_id TEXT REFERENCES rooms(id),
    ticket_id TEXT REFERENCES match_tickets(id),
    CHECK (room_id IS NULL OR ticket_id IS NULL)
);

CREATE TABLE room_codes (
    code TEXT PRIMARY KEY,
    revision BIGINT NOT NULL CHECK (revision > 0),
    room_id TEXT UNIQUE REFERENCES rooms(id),
    released_at BIGINT,
    reusable_at BIGINT,
    CHECK (length(code) BETWEEN 5 AND 8),
    CHECK ((room_id IS NOT NULL AND released_at IS NULL AND reusable_at IS NULL)
        OR (room_id IS NULL AND released_at IS NOT NULL AND reusable_at IS NOT NULL AND reusable_at >= released_at))
);
CREATE INDEX room_codes_reuse ON room_codes(reusable_at, code);

CREATE TABLE room_code_pools (
    code_length SMALLINT PRIMARY KEY CHECK (code_length BETWEEN 5 AND 8),
    revision BIGINT NOT NULL CHECK (revision > 0),
    next_index BIGINT NOT NULL CHECK (next_index >= 0),
    permutation_offset BIGINT NOT NULL CHECK (permutation_offset >= 0),
    permutation_step BIGINT NOT NULL CHECK (permutation_step > 0)
);

CREATE TABLE match_pools (
    id TEXT PRIMARY KEY,
    seat_count SMALLINT NOT NULL CHECK(seat_count BETWEEN 1 AND 16),
    revision BIGINT NOT NULL CHECK (revision > 0),
    binding_json TEXT NOT NULL
);

CREATE TABLE match_reservations (
    id TEXT PRIMARY KEY,
    pool_id TEXT NOT NULL REFERENCES match_pools(id),
    revision BIGINT NOT NULL CHECK (revision > 0),
    deadline BIGINT NOT NULL
);
CREATE INDEX match_reservations_due ON match_reservations(deadline, id);

CREATE TABLE match_tickets (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL UNIQUE,
    pool_id TEXT NOT NULL REFERENCES match_pools(id),
    revision BIGINT NOT NULL CHECK (revision > 0),
    entered_at BIGINT NOT NULL,
    reservation_id TEXT REFERENCES match_reservations(id),
    reservation_position BIGINT,
    confirmed SMALLINT NOT NULL CHECK (confirmed IN (0, 1)),
    UNIQUE (reservation_id, reservation_position),
    CHECK ((reservation_id IS NULL AND reservation_position IS NULL AND confirmed = 0)
        OR (reservation_id IS NOT NULL AND reservation_position IS NOT NULL AND reservation_position >= 0))
);
CREATE INDEX match_tickets_queue ON match_tickets(pool_id, entered_at, user_id);
CREATE INDEX match_tickets_reservation ON match_tickets(reservation_id, id);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    room_id TEXT NOT NULL REFERENCES rooms(id),
    revision BIGINT NOT NULL CHECK (revision > 0),
    binding_json TEXT NOT NULL,
    start_json TEXT NOT NULL,
    verification_policy TEXT NOT NULL CHECK (verification_policy IN ('participants', 'public', 'never')),
    status TEXT NOT NULL CHECK (status IN ('preparing', 'running', 'paused', 'ended', 'cancelled')),
    head_step BIGINT NOT NULL CHECK (head_step >= 0),
    service_seq BIGINT NOT NULL CHECK (service_seq >= 0),
    audit_record_digest TEXT,
    result_json TEXT,
    created_at BIGINT NOT NULL,
    ended_at BIGINT
);
CREATE INDEX sessions_room ON sessions(room_id, created_at, id);
CREATE INDEX sessions_status ON sessions(status, id);
CREATE INDEX sessions_created ON sessions(created_at, id);

CREATE TABLE session_members (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    user_id TEXT NOT NULL,
    position BIGINT NOT NULL CHECK (position >= 0),
    seat_id TEXT NOT NULL,
    display_name TEXT,
    bot_strategy TEXT,
    ready SMALLINT NOT NULL CHECK(ready IN (0,1)),
    PRIMARY KEY (session_id, user_id),
    UNIQUE (session_id, seat_id),
    UNIQUE (session_id, position)
);
CREATE INDEX session_members_user ON session_members(user_id, session_id);

CREATE TABLE session_states (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id),
    head_step BIGINT NOT NULL CHECK (head_step >= 0),
    state_version TEXT,
    state_data BLOB,
    state_digest TEXT,
    runtime_json TEXT NOT NULL,
    timers_json TEXT NOT NULL,
    progress_json TEXT,
    pending_hand_id TEXT,
    next_wakeup_at BIGINT,
    entropy_pending SMALLINT NOT NULL CHECK(entropy_pending IN (0,1)),
    checkpoint_json TEXT,
    CHECK ((state_version IS NULL AND state_data IS NULL AND state_digest IS NULL AND head_step = 0)
        OR (state_version IS NOT NULL AND state_data IS NOT NULL AND state_digest IS NOT NULL))
);
CREATE INDEX session_states_due ON session_states(next_wakeup_at, session_id);
CREATE INDEX session_states_entropy ON session_states(entropy_pending, session_id);

CREATE TABLE session_commits (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    step BIGINT NOT NULL CHECK (step > 0),
    input_id TEXT,
    commit_data BLOB NOT NULL,
    state_digest TEXT NOT NULL,
    PRIMARY KEY (session_id, step),
    UNIQUE (session_id, input_id)
);

CREATE TABLE session_service_events (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    seq BIGINT NOT NULL CHECK (seq > 0),
    at_step BIGINT NOT NULL CHECK (at_step >= 0),
    kind TEXT NOT NULL,
    event_data BLOB NOT NULL,
    PRIMARY KEY (session_id, seq)
);

CREATE TABLE deal_materials (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    hand_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    previous_step BIGINT NOT NULL CHECK (previous_step >= 0),
    material_data BLOB NOT NULL,
    PRIMARY KEY (session_id, hand_id),
    UNIQUE (session_id, request_id)
);

CREATE TABLE session_accounts (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    account_id TEXT NOT NULL,
    unit TEXT NOT NULL,
    initial_balance BIGINT NOT NULL,
    balance BIGINT NOT NULL,
    PRIMARY KEY (session_id, account_id)
);

CREATE TABLE ledger_batches (
    session_id TEXT NOT NULL,
    batch_id TEXT NOT NULL,
    step BIGINT NOT NULL,
    batch_position BIGINT NOT NULL CHECK (batch_position >= 0),
    reason_code TEXT NOT NULL,
    unit TEXT NOT NULL,
    details_json TEXT,
    PRIMARY KEY (session_id, batch_id),
    UNIQUE (session_id, step, batch_position),
    FOREIGN KEY (session_id, step) REFERENCES session_commits(session_id, step)
);

CREATE TABLE ledger_transfers (
    session_id TEXT NOT NULL,
    batch_id TEXT NOT NULL,
    position BIGINT NOT NULL CHECK (position >= 0),
    from_account_id TEXT NOT NULL,
    to_account_id TEXT NOT NULL,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (session_id, batch_id, position),
    FOREIGN KEY (session_id, batch_id) REFERENCES ledger_batches(session_id, batch_id),
    FOREIGN KEY (session_id, from_account_id) REFERENCES session_accounts(session_id, account_id),
    FOREIGN KEY (session_id, to_account_id) REFERENCES session_accounts(session_id, account_id),
    CHECK (from_account_id <> to_account_id)
);

CREATE TABLE command_receipts (
    user_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_json TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (user_id, request_id)
);

CREATE TABLE session_hands (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    hand_id TEXT NOT NULL,
    hand_number BIGINT NOT NULL CHECK (hand_number > 0),
    start_step BIGINT NOT NULL CHECK (start_step > 0),
    end_step BIGINT,
    progress_json TEXT NOT NULL,
    result_json TEXT,
    changes_json TEXT NOT NULL,
    PRIMARY KEY (session_id, hand_id),
    UNIQUE (session_id, hand_number),
    FOREIGN KEY (session_id, start_step) REFERENCES session_commits(session_id, step),
    FOREIGN KEY (session_id, end_step) REFERENCES session_commits(session_id, step),
    CHECK (end_step IS NULL OR end_step >= start_step)
);

CREATE TABLE session_audit_segments (
    session_id TEXT NOT NULL REFERENCES sessions(id),
    segment_number BIGINT NOT NULL CHECK (segment_number > 0),
    hand_id TEXT NOT NULL,
    from_step BIGINT NOT NULL CHECK (from_step > 0),
    hand_start_step BIGINT NOT NULL,
    to_step BIGINT NOT NULL,
    previous_digest TEXT NOT NULL,
    record_digest TEXT NOT NULL,
    state_digest TEXT NOT NULL,
    PRIMARY KEY (session_id, segment_number),
    UNIQUE (session_id, hand_id),
    FOREIGN KEY (session_id, from_step) REFERENCES session_commits(session_id, step),
    FOREIGN KEY (session_id, hand_start_step) REFERENCES session_commits(session_id, step),
    FOREIGN KEY (session_id, to_step) REFERENCES session_commits(session_id, step),
    CHECK (hand_start_step >= from_step AND to_step >= hand_start_step)
);
