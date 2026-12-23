-- The Java bridge (kcp-mcp), Cantara/knowledge-context-protocol v0.34.0.
-- usage_events: bridge/java/src/main/java/no/cantara/kcp/mcp/UsageLogger.java:76-96
-- grant_request_events: .../GrantRequestLogger.java:101-124
-- Ten columns: no correlation_id, although RFC-0017's DDL has it.
PRAGMA user_version = 1;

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
    session_id           TEXT
);
CREATE INDEX IF NOT EXISTS idx_usage_timestamp ON usage_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_usage_project ON usage_events(project);
CREATE INDEX IF NOT EXISTS idx_usage_unit_id ON usage_events(unit_id);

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
CREATE INDEX IF NOT EXISTS idx_grant_id ON grant_request_events(id);
CREATE INDEX IF NOT EXISTS idx_grant_timestamp ON grant_request_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_grant_correlation ON grant_request_events(correlation_id);

-- Rows as UsageLogger.insert writes them (UsageLogger.java:110-123): the
-- timestamp is java.time.Instant.toString(), which prints 0, 3, 6 or 9
-- fractional digits.
INSERT INTO usage_events (timestamp, event_type, project, query, unit_id, result_count, token_estimate, manifest_token_total)
VALUES ('2026-12-10T09:15:30.123456Z', 'search', 'alpha', 'how do I deploy?', NULL, 3, NULL, 9000),
       ('2026-12-10T09:15:31Z', 'get_unit', 'alpha', NULL, 'deploy-guide', NULL, 1500, 9000),
       ('2026-12-10T09:16:02.5Z', 'get_unit', 'alpha', NULL, 'overview', NULL, NULL, 9000);

-- Rows as GrantRequestLogger.insert writes them (GrantRequestLogger.java:140-158).
INSERT INTO grant_request_events (id, timestamp, event_type, trigger, task_type_ref, agent_ref, binding_source_refs,
                                  current_effective_level, requested_level, grantor_role, resolved_by, correlation_id)
VALUES ('gr-1', '2026-12-10T10:00:00.000001Z', 'created', 'requires_approval', 'deploy', 'agent-a', NULL,
        'advise', 'act', 'release-manager', NULL, NULL),
       ('gr-1', '2026-12-10T10:05:00.000002Z', 'granted', NULL, 'deploy', 'agent-a', NULL,
        'advise', 'act', 'release-manager', 'ove', NULL),
       ('gr-2', '2026-12-10T11:00:00.000003Z', 'created', 'insufficient_authority_level', 'delete', 'agent-a',
        '["units.cleanup"]', 'advise', 'act', 'owner', NULL, NULL);
