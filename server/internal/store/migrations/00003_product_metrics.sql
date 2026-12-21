-- +goose Up
-- A bounded number of counters per workspace and UTC day. No event stream,
-- program IDs, customer text, request bodies, IP addresses or attribution IDs.
CREATE TABLE product_days (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    day_no integer NOT NULL,
    kind text NOT NULL,
    n bigint NOT NULL,
    PRIMARY KEY(workspace_id,day_no,kind)
);
CREATE TABLE product_first (
    workspace_id text NOT NULL DEFAULT current_setting('orbipin.workspace') REFERENCES accounts ON DELETE CASCADE,
    kind text NOT NULL,
    first_ms bigint NOT NULL,
    PRIMARY KEY(workspace_id,kind)
);
-- Global UTC totals, including account deletions after the tenant is gone.
CREATE TABLE product_totals(day_no integer PRIMARY KEY, deleted bigint NOT NULL DEFAULT 0);
CREATE TABLE product_epoch (started_ms bigint NOT NULL);
INSERT INTO product_epoch VALUES (floor(extract(epoch FROM clock_timestamp())*1000));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['product_days','product_first'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
        EXECUTE format('CREATE POLICY tenant ON %I USING (workspace_id=current_setting(''orbipin.workspace'',true))',t);
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE programs ADD COLUMN creation_path text NOT NULL DEFAULT 'unknown'
    CHECK(creation_path IN ('unknown','agent','example','manual'));

-- +goose StatementBegin
CREATE FUNCTION orbipin_measure(k text, ms bigint, amount bigint DEFAULT 1) RETURNS void
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO product_days(day_no,kind,n) VALUES(ms/86400000,k,amount)
      ON CONFLICT(workspace_id,day_no,kind) DO UPDATE SET n=product_days.n+excluded.n;
    IF k IN ('card','agent_issued','agent_used','create_agent','create_manual','create_example',
             'first_run','output','agent_run','agent_output','example_output','limit_hit') THEN
        INSERT INTO product_first(kind,first_ms) VALUES(k,ms)
          ON CONFLICT(workspace_id,kind) DO UPDATE SET first_ms=excluded.first_ms
          WHERE product_first.first_ms>excluded.first_ms;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION orbipin_product_change() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    ms bigint := floor(extract(epoch FROM clock_timestamp())*1000);
    origin text;
BEGIN
    -- Foreign-key cascades from account deletion must never recreate a tenant.
    IF pg_trigger_depth()>1 THEN RETURN NULL; END IF;
    CASE TG_TABLE_NAME
    WHEN 'accounts' THEN
        INSERT INTO product_totals(day_no,deleted) VALUES(ms/86400000,1)
            ON CONFLICT(day_no) DO UPDATE SET deleted=product_totals.deleted+1;
        DELETE FROM product_totals WHERE day_no < ms/86400000-62;
    WHEN 'programs' THEN
        IF TG_OP='INSERT' THEN
            PERFORM orbipin_measure('create_'||NEW.creation_path,NEW.created_at);
        ELSIF TG_OP='DELETE' THEN
            IF NOT EXISTS(SELECT FROM accounts WHERE workspace_id=OLD.workspace_id) THEN RETURN NULL; END IF;
            PERFORM orbipin_measure('program_deleted',ms);
            PERFORM orbipin_measure('program_life_ms',ms,greatest(0,ms-OLD.created_at));
        ELSIF NEW.enabled IS DISTINCT FROM OLD.enabled THEN
            PERFORM orbipin_measure(CASE WHEN NEW.enabled=0 THEN 'disabled' ELSE 'enabled' END,ms);
        END IF;
    WHEN 'tokens' THEN
        IF TG_OP='INSERT' THEN
            PERFORM orbipin_measure('agent_issued',NEW.created_at);
        ELSIF OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL THEN
            PERFORM orbipin_measure('agent_revoked',NEW.revoked_at);
        ELSIF OLD.last_used_at IS NULL AND NEW.last_used_at IS NOT NULL THEN
            PERFORM orbipin_measure('agent_used',NEW.last_used_at);
        END IF;
    WHEN 'surfaces' THEN
        IF TG_OP='INSERT' THEN
            PERFORM orbipin_measure('card',NEW.created_at);
        ELSIF OLD.card_id<>'' AND NEW.status='retiring' THEN
            -- A card may have multiple layouts. Count only the last removed one.
            IF NOT EXISTS (SELECT FROM surfaces WHERE card_id=OLD.card_id) THEN
                PERFORM orbipin_measure('card_deleted',ms);
            END IF;
            -- Also preserve the earliest pre-migration card when it disappears.
            INSERT INTO product_first(kind,first_ms) VALUES('card',OLD.created_at)
              ON CONFLICT(workspace_id,kind) DO UPDATE SET first_ms=least(product_first.first_ms,excluded.first_ms);
        END IF;
    WHEN 'events' THEN
        IF NEW.type='action.received' THEN
            PERFORM orbipin_measure('action',NEW.created_at);
        ELSIF NEW.type='program.failed' AND NEW.data IS JSON OBJECT AND NEW.data::json->>'code'='widget_limit' THEN
            PERFORM orbipin_measure('limit_hit',NEW.created_at);
        END IF;
    WHEN 'jobs' THEN
        IF NEW.status='done' THEN
            SELECT creation_path INTO origin FROM programs WHERE id=NEW.program_id;
            PERFORM orbipin_measure('first_run',NEW.updated_at);
            IF origin='agent' THEN PERFORM orbipin_measure('agent_run',NEW.updated_at); END IF;
            PERFORM orbipin_measure(CASE NEW.kind WHEN 'action' THEN 'job_action'
                WHEN 'webhook' THEN 'job_webhook' WHEN 'trigger' THEN 'job_timer' ELSE 'job_manual' END, NEW.updated_at);
        ELSIF NEW.status='failed' THEN
            PERFORM orbipin_measure('job_failed',NEW.updated_at);
            IF NEW.kind='action' THEN PERFORM orbipin_measure('action_failed',NEW.updated_at); END IF;
        END IF;
    WHEN 'live_activities' THEN
        IF TG_OP='INSERT' THEN PERFORM orbipin_measure('live_start',NEW.created_at);
        ELSIF NEW.ended_at IS NOT NULL AND OLD.ended_at IS NULL THEN
            PERFORM orbipin_measure('live_end',NEW.ended_at);
            PERFORM orbipin_measure('live_duration',NEW.ended_at,greatest(0,NEW.ended_at-NEW.created_at));
        END IF;
    WHEN 'delivery_logs' THEN
        IF NEW.status='failed' THEN PERFORM orbipin_measure('delivery_failed',NEW.created_at); END IF;
        IF NEW.kind='notification' AND NEW.status='sent' THEN
            PERFORM orbipin_measure('notification_sent',NEW.created_at);
        END IF;
    END CASE;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER product_deleted AFTER DELETE ON accounts FOR EACH ROW EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_program AFTER INSERT OR UPDATE OF enabled OR DELETE ON programs FOR EACH ROW EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_agent AFTER INSERT OR UPDATE OF revoked_at,last_used_at ON tokens FOR EACH ROW WHEN (NEW.kind='agent') EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_card AFTER INSERT OR UPDATE OF status ON surfaces FOR EACH ROW EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_action AFTER INSERT ON events FOR EACH ROW WHEN (NEW.type IN ('action.received','program.failed')) EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_job AFTER UPDATE OF status ON jobs FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status AND NEW.status IN ('done','failed')) EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_live AFTER INSERT OR UPDATE OF ended_at ON live_activities FOR EACH ROW EXECUTE FUNCTION orbipin_product_change();
CREATE TRIGGER product_push AFTER INSERT ON delivery_logs FOR EACH ROW WHEN (NEW.status='failed' OR NEW.kind='notification') EXECUTE FUNCTION orbipin_product_change();
