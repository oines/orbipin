-- +goose Up
-- Process-wide minute counters only. No arbitrary labels, account keys or logs.
CREATE TABLE ops_samples (
    started_at timestamptz PRIMARY KEY,
    sample json NOT NULL CHECK (octet_length(sample::text) <= 8192)
);

-- Daily resource use does belong to an account. Keep it subject to the
-- same forced tenant isolation and immediate deletion as other account data.
CREATE TABLE ops_usage (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    day_ms bigint NOT NULL CHECK (day_ms % 86400000 = 0),
    script_attempts bigint NOT NULL CHECK (script_attempts >= 0),
    script_total_ms bigint NOT NULL CHECK (script_total_ms >= 0),
    fetch_attempts bigint NOT NULL CHECK (fetch_attempts >= 0),
    fetch_response_bytes bigint NOT NULL CHECK (fetch_response_bytes >= 0),
    PRIMARY KEY (workspace_id,day_ms)
);
ALTER TABLE ops_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE ops_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON ops_usage USING (workspace_id=current_setting('orbipin.workspace',true));
