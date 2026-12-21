-- Notification escalation (v0.3): after N minutes an open incident can be
-- escalated so it doesn't go unnoticed.

-- +goose Up
ALTER TABLE notification_rules ADD COLUMN escalation_minutes int NOT NULL DEFAULT 0;
ALTER TABLE incidents ADD COLUMN escalated_at timestamptz;

CREATE INDEX incidents_escalation ON incidents (state, started_at, escalated_at) WHERE state = 'open';

-- +goose Down
ALTER TABLE incidents DROP COLUMN escalated_at;
ALTER TABLE notification_rules DROP COLUMN escalation_minutes;
DROP INDEX IF EXISTS incidents_escalation;
