-- Opt-in MCP safe writes: persistent retry receipts and their audit metadata.
-- +goose Up
CREATE TABLE mcp_write_receipts (
    id              bigserial PRIMARY KEY,
    actor_type      text NOT NULL CHECK (actor_type IN ('api_key', 'session')),
    actor_id        text NOT NULL,
    user_id         text NOT NULL,
    idempotency_key text NOT NULL,
    tool            text NOT NULL CHECK (tool IN ('pause_monitor', 'resume_monitor', 'resolve_incident', 'add_incident_event')),
    subject_type    text NOT NULL CHECK (subject_type IN ('monitor', 'incident')),
    subject_id      text NOT NULL,
    request_hash    text NOT NULL,
    result          jsonb NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (actor_type, actor_id, user_id, idempotency_key)
);

CREATE INDEX mcp_write_receipts_created ON mcp_write_receipts (created_at);

-- +goose Down
DELETE FROM events WHERE type = 'mcp.write';
DROP TABLE mcp_write_receipts;
