-- kcp-dashboard serve, Cantara/kcp-dashboard at 306388e.
-- usage_events: serve.go:85-94. Eight columns, no id, no session_id, no
-- constraint, no index, no user_version.
-- The trace tables: trace.go:94-151. None of them is in SPEC.md §17; the
-- spec's name for the last one is prohibited_attempt_events.
CREATE TABLE IF NOT EXISTS usage_events (
    event_type            TEXT,
    unit_id               TEXT,
    token_estimate        INTEGER,
    manifest_token_total  INTEGER,
    timestamp             TEXT,
    result_count          INTEGER,
    query                 TEXT,
    project               TEXT
);

CREATE TABLE IF NOT EXISTS decision_traces (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id        TEXT NOT NULL,
    ts                TEXT NOT NULL,
    project           TEXT,
    manifest          TEXT,
    task              TEXT,
    as_of             TEXT,
    selected_count    INTEGER,
    skipped_count     INTEGER,
    gate_summary_json TEXT,
    ingested_at       TEXT NOT NULL,
    UNIQUE (session_id, ts, task)
);

CREATE TABLE IF NOT EXISTS trace_units (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    trace_id    INTEGER NOT NULL,
    unit_id     TEXT NOT NULL,
    path        TEXT,
    outcome     TEXT NOT NULL,
    rejected_by TEXT,
    score       REAL,
    gates_json  TEXT,
    deny_json   TEXT
);

CREATE TABLE IF NOT EXISTS prohibited_attempts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id      TEXT NOT NULL,
    ts              TEXT NOT NULL,
    project         TEXT,
    manifest        TEXT,
    playbook        TEXT,
    step            TEXT,
    token           TEXT NOT NULL,
    dimension       TEXT NOT NULL,
    binding_source  TEXT NOT NULL,
    unit_id         TEXT,
    matched_pattern TEXT,
    acknowledged_by TEXT,
    correlation_id  TEXT,
    ingested_at     TEXT NOT NULL,
    UNIQUE (session_id, ts, playbook, step, token, dimension)
);

-- Rows as writeInject and writeFilter write them (serve.go:109-128): the
-- timestamp is Go's time.RFC3339, whole seconds.
INSERT INTO usage_events (event_type, unit_id, token_estimate, timestamp, project)
VALUES ('inject', 'docker-run', 80, '2026-12-12T07:30:00Z', 'beta');
INSERT INTO usage_events (event_type, unit_id, timestamp, project)
VALUES ('filter', 'docker-run', '2026-12-12T07:30:02Z', 'beta');
