-- +goose Up
-- No new caller-controlled IDs or permissions. Existing rows remain inert.
ALTER TABLE notification_outbox
    ADD COLUMN tap_trigger text NOT NULL DEFAULT '',
    ADD COLUMN tap_params text NOT NULL DEFAULT '',
    ADD COLUMN tap_state text NOT NULL DEFAULT '' CHECK (tap_state IN ('','pending','sent','used'));

-- A push route can transfer to another account without an explicit sign-out.
-- Clear the old installation's references even on cross-workspace transfers.
-- +goose StatementBegin
CREATE FUNCTION orbipin_drop_notification_actions() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',route_hash='',
        tap_state='',tap_params='',tap_trigger=''
        WHERE workspace_id=NEW.workspace_id AND device_id=NEW.id AND tap_state<>'';
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER drop_notification_actions AFTER UPDATE OF app_push_token,revoked_at ON devices
    FOR EACH ROW WHEN (lower(OLD.app_push_token) IS DISTINCT FROM lower(NEW.app_push_token)
        OR NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION orbipin_drop_notification_actions();
