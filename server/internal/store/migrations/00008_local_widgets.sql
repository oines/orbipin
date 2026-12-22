-- +goose Up
-- Standalone widgets use the existing surface identity, quotas and delivery queue.
-- A program can be a data writer, never the owner of a local script or its state.
ALTER TABLE surfaces ADD COLUMN local_widget text NOT NULL DEFAULT '';
