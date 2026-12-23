-- KCP usage database (SPEC.md §17), schema version 2.
--
-- The file is SQLite 3 in WAL journal mode: a writer runs
--     PRAGMA journal_mode = WAL;
-- on its connection before it applies this file (the journal mode cannot be
-- changed inside a transaction, so it is not a statement below).
--
-- Every statement below is safe to run on an existing database. A writer runs
-- the whole file in one transaction; the last statement sets the version, so a
-- reader never sees the version without the tables.
--
-- What version 2 promises a reader: every table, column and index named here
-- exists. Versions 0 and 1 promise nothing (see README.md).
--
-- Text values are UTF-8. Every "timestamp" is UTC in the fixed 24-character
-- form YYYY-MM-DDTHH:MM:SS.sssZ, so that string order is time order.

-- One row per served request or lifecycle step.
CREATE TABLE IF NOT EXISTS usage_events (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp            TEXT    NOT NULL,
    event_type           TEXT    NOT NULL,
    project              TEXT    NOT NULL,
    query                TEXT,
    unit_id              TEXT,
    result_count         INTEGER,
    token_estimate       INTEGER,
    manifest_token_total INTEGER,
    correlation_id       TEXT,
    session_id           TEXT
);

CREATE INDEX IF NOT EXISTS idx_usage_timestamp      ON usage_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_usage_project        ON usage_events(project);
CREATE INDEX IF NOT EXISTS idx_usage_unit_id        ON usage_events(unit_id);
CREATE INDEX IF NOT EXISTS idx_usage_correlation_id ON usage_events(correlation_id);

-- One row per render (§16).
CREATE TABLE IF NOT EXISTS render_events (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp          TEXT    NOT NULL,
    source_path        TEXT    NOT NULL,
    source_sha256      TEXT    NOT NULL,
    origin             TEXT,
    tier               TEXT    NOT NULL,
    pinned             INTEGER NOT NULL DEFAULT 0,
    renderer_version   TEXT    NOT NULL,
    lint_rules         TEXT    NOT NULL,
    fields_in          INTEGER NOT NULL,
    fields_rendered    INTEGER NOT NULL,
    fields_dropped     INTEGER NOT NULL,
    fields_quarantined INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_render_source ON render_events(source_sha256);
CREATE INDEX IF NOT EXISTS idx_render_origin ON render_events(origin);

-- One row per quarantined field of a render.
CREATE TABLE IF NOT EXISTS quarantine_events (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    render_event_id INTEGER NOT NULL REFERENCES render_events(id),
    field_path      TEXT    NOT NULL,
    reason          TEXT    NOT NULL,
    original_sha256 TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_quarantine_render ON quarantine_events(render_event_id);

-- One row per state transition of a grant request (§3.14). "id" is the
-- request's id and repeats; "row_id" is the row's key.
CREATE TABLE IF NOT EXISTS grant_request_events (
    row_id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    id                      TEXT    NOT NULL,
    timestamp               TEXT    NOT NULL,
    event_type              TEXT    NOT NULL,
    trigger                 TEXT,
    task_type_ref           TEXT,
    agent_ref               TEXT,
    binding_source_refs     TEXT,
    current_effective_level TEXT,
    requested_level         TEXT,
    grantor_role            TEXT,
    resolved_by             TEXT,
    correlation_id          TEXT
);

CREATE INDEX IF NOT EXISTS idx_grant_id          ON grant_request_events(id);
CREATE INDEX IF NOT EXISTS idx_grant_timestamp   ON grant_request_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_grant_correlation ON grant_request_events(correlation_id);

-- One row per refused attempt (§4.3a, §4.3b).
CREATE TABLE IF NOT EXISTS prohibited_attempt_events (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp       TEXT    NOT NULL,
    unit_id         TEXT    NOT NULL,
    playbook_id     TEXT,
    step_id         TEXT,
    dimension       TEXT    NOT NULL,
    token           TEXT    NOT NULL,
    matched_pattern TEXT    NOT NULL,
    binding_source  TEXT    NOT NULL,
    acknowledged_by TEXT,
    correlation_id  TEXT
);

CREATE INDEX IF NOT EXISTS idx_prohibited_timestamp   ON prohibited_attempt_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_prohibited_signal      ON prohibited_attempt_events(unit_id, dimension, token);
CREATE INDEX IF NOT EXISTS idx_prohibited_correlation ON prohibited_attempt_events(correlation_id);

PRAGMA user_version = 2;
