-- kcp-commands, Cantara/kcp-commands at 08ae2c7.
-- java/src/main/java/com/cantara/kcp/commands/UsageLogger.java:88-109
-- No user_version. project may be NULL. An index on event_type that no
-- other writer creates. Event type "filter" is not in SPEC.md §17.
CREATE TABLE IF NOT EXISTS usage_events (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp            TEXT    NOT NULL,
    event_type           TEXT    NOT NULL,
    project              TEXT,
    query                TEXT,
    unit_id              TEXT,
    result_count         INTEGER,
    token_estimate       INTEGER,
    manifest_token_total INTEGER,
    session_id           TEXT
);
CREATE INDEX IF NOT EXISTS idx_usage_timestamp ON usage_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_usage_type ON usage_events(event_type);

-- Rows as UsageLogger.insert writes them (UsageLogger.java:123-137).
INSERT INTO usage_events (timestamp, event_type, project, query, unit_id, result_count, token_estimate, manifest_token_total, session_id)
VALUES ('2026-12-11T08:00:00.111222Z', 'inject', 'alpha', NULL, 'git-log', NULL, 120, NULL, 'session-1'),
       ('2026-12-11T08:00:05.333444Z', 'filter', 'alpha', NULL, 'git-log', NULL, NULL, NULL, 'session-1');
