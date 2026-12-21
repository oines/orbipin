-- +goose Up
-- Existing rows and older writers keep the original no-action behavior.
ALTER TABLE notification_outbox ADD COLUMN tap_url text NOT NULL DEFAULT '';
