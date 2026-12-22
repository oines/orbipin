-- +goose Up
-- The inbox is a snapshot. Adding another device later cannot authorize a
-- previously issued request. All attempts share one request_work deadline.
CREATE TABLE request_targets (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    request_id text NOT NULL,
    device_id text NOT NULL,
    route_hash text NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    due bigint,
    PRIMARY KEY (workspace_id,request_id,device_id),
    FOREIGN KEY (workspace_id,request_id) REFERENCES apple_requests ON DELETE CASCADE,
    FOREIGN KEY (workspace_id,device_id) REFERENCES devices ON DELETE CASCADE
);
CREATE INDEX request_target_device ON request_targets(workspace_id,device_id,request_id);
ALTER TABLE request_targets ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_targets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON request_targets USING (workspace_id=current_setting('orbipin.workspace',true));

-- Only registered operations the user explicitly enabled for this device.
CREATE TABLE request_quick (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    device_id text NOT NULL,
    kind text NOT NULL,
    PRIMARY KEY (workspace_id,device_id,kind),
    FOREIGN KEY (workspace_id,device_id,kind) REFERENCES request_devices ON DELETE CASCADE
);
ALTER TABLE request_quick ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_quick FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON request_quick USING (workspace_id=current_setting('orbipin.workspace',true));

-- Correlate device-local IDs without persisting any plaintext identifier.
-- The less-sensitive index expires with the originating request.
CREATE TABLE request_references (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    request_id text NOT NULL,
    ref_hash text NOT NULL,
    PRIMARY KEY (workspace_id,request_id,ref_hash),
    FOREIGN KEY (workspace_id,request_id) REFERENCES apple_requests ON DELETE CASCADE
);
CREATE INDEX request_ref_lookup ON request_references(workspace_id,ref_hash);
ALTER TABLE request_references ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_references FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON request_references USING (workspace_id=current_setting('orbipin.workspace',true));
