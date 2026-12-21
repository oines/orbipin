-- +goose Up
-- A sign-in or an APNs route alone never opts a device in to requests.
CREATE TABLE request_devices (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    device_id text NOT NULL,
    protocol integer NOT NULL,
    kind text NOT NULL,
    registered_at bigint NOT NULL,
    PRIMARY KEY(workspace_id,device_id,kind),
    FOREIGN KEY(workspace_id,device_id) REFERENCES devices ON DELETE CASCADE
);

-- Only opaque references and deadlines are visible to the global scanner.
-- Deleting an agent or a program must not reset the rolling submission quota.
CREATE TABLE request_work (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    id text NOT NULL,
    created_at bigint NOT NULL,
    due bigint,
    attempts integer NOT NULL DEFAULT 0,
    PRIMARY KEY(workspace_id,id)
);
CREATE INDEX request_due ON request_work(due,workspace_id) WHERE due IS NOT NULL;
CREATE INDEX request_history ON request_work(workspace_id,created_at);

CREATE TABLE apple_requests (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    id text NOT NULL,
    agent_id text,
    program_id text,
    version_id text NOT NULL,
    device_id text NOT NULL,
    kind text NOT NULL,
    key_hash text NOT NULL,
    route_hash text NOT NULL,
    input text NOT NULL,
    result text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending',
    claim_hash text NOT NULL DEFAULT '',
    expires_at bigint NOT NULL,
    PRIMARY KEY(workspace_id,id),
    UNIQUE(workspace_id,key_hash),
    CHECK ((agent_id IS NULL) <> (program_id IS NULL)),
    FOREIGN KEY(workspace_id,id) REFERENCES request_work ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,agent_id) REFERENCES tokens ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,program_id) REFERENCES programs ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,device_id) REFERENCES devices ON DELETE CASCADE
);
CREATE INDEX request_inbox ON apple_requests(workspace_id,device_id,status);
CREATE INDEX request_program ON apple_requests(workspace_id,program_id);
CREATE INDEX request_agent ON apple_requests(workspace_id,agent_id);

ALTER TABLE request_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_devices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON request_devices USING (workspace_id=current_setting('orbipin.workspace',true));
ALTER TABLE apple_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE apple_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON apple_requests USING (workspace_id=current_setting('orbipin.workspace',true));
ALTER TABLE request_work ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_work FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON request_work USING (workspace_id=current_setting('orbipin.workspace',true));
CREATE POLICY due ON request_work FOR SELECT USING (current_setting('orbipin.scheduling',true)='on');
