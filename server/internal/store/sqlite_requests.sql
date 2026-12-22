CREATE TABLE IF NOT EXISTS request_devices (
    device_id text NOT NULL REFERENCES devices ON DELETE CASCADE,
    protocol integer NOT NULL,
    kind text NOT NULL,
    registered_at integer NOT NULL,
    PRIMARY KEY(device_id,kind)
);
CREATE TABLE IF NOT EXISTS request_work (
    id text PRIMARY KEY,
    created_at integer NOT NULL,
    due integer,
    attempts integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS request_due ON request_work(due) WHERE due IS NOT NULL;
CREATE INDEX IF NOT EXISTS request_history ON request_work(created_at);
CREATE TABLE IF NOT EXISTS apple_requests (
    id text PRIMARY KEY REFERENCES request_work ON DELETE CASCADE,
    agent_id text REFERENCES tokens ON DELETE CASCADE,
    program_id text REFERENCES programs ON DELETE CASCADE,
    version_id text NOT NULL,
    device_id text NOT NULL REFERENCES devices ON DELETE CASCADE,
    kind text NOT NULL,
    key_hash text NOT NULL UNIQUE,
    route_hash text NOT NULL,
    input text NOT NULL,
    result text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending',
    claim_hash text NOT NULL DEFAULT '',
    expires_at integer NOT NULL,
    CHECK ((agent_id IS NULL) <> (program_id IS NULL))
);
CREATE INDEX IF NOT EXISTS request_inbox ON apple_requests(device_id,status);
CREATE INDEX IF NOT EXISTS request_program ON apple_requests(program_id);
CREATE INDEX IF NOT EXISTS request_agent ON apple_requests(agent_id);

CREATE TABLE IF NOT EXISTS request_targets (
    request_id text NOT NULL REFERENCES apple_requests ON DELETE CASCADE,
    device_id text NOT NULL REFERENCES devices ON DELETE CASCADE,
    route_hash text NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    due integer,
    PRIMARY KEY (request_id,device_id)
);
CREATE INDEX IF NOT EXISTS request_target_device ON request_targets(device_id,request_id);
CREATE TABLE IF NOT EXISTS request_quick (
    device_id text NOT NULL,
    kind text NOT NULL,
    PRIMARY KEY (device_id,kind),
    FOREIGN KEY (device_id,kind) REFERENCES request_devices ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS request_references (
    request_id text NOT NULL REFERENCES apple_requests ON DELETE CASCADE,
    ref_hash text NOT NULL,
    PRIMARY KEY (request_id,ref_hash)
);
CREATE INDEX IF NOT EXISTS request_ref_lookup ON request_references(ref_hash);
