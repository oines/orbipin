CREATE TABLE IF NOT EXISTS notification_outbox (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL,
    program_id TEXT REFERENCES programs(id) ON DELETE SET NULL,
    version_id TEXT NOT NULL,
    key_hash TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    device_id TEXT REFERENCES devices(id) ON DELETE SET NULL,
    route_hash TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    tap_url TEXT NOT NULL DEFAULT '',
    tap_trigger TEXT NOT NULL DEFAULT '',
    tap_params TEXT NOT NULL DEFAULT '',
    tap_state TEXT NOT NULL DEFAULT '',
    attempts INTEGER NOT NULL DEFAULT 0,
    due INTEGER
);
CREATE INDEX IF NOT EXISTS notification_due ON notification_outbox(due) WHERE due IS NOT NULL;
CREATE INDEX IF NOT EXISTS notification_history ON notification_outbox(created_at);
CREATE INDEX IF NOT EXISTS notification_identity ON notification_outbox(program_id,key_hash);
