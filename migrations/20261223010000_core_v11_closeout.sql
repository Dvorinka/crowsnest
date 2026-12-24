-- +goose Up
ALTER TABLE notification_channels DROP CONSTRAINT notification_channels_kind_check;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_check
    CHECK (kind IN ('email', 'webhook', 'matrix', 'herald', 'webpush'));

ALTER TABLE settings ADD COLUMN vapid_public_key text NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN vapid_private_key text NOT NULL DEFAULT '';

CREATE TABLE web_push_subscriptions (
    id           text PRIMARY KEY,
    workspace_id text NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    endpoint     text NOT NULL,
    p256dh       text NOT NULL,
    auth         text NOT NULL,
    user_agent   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz,
    UNIQUE (workspace_id, user_id, endpoint)
);
CREATE INDEX web_push_subscriptions_workspace_active
    ON web_push_subscriptions (workspace_id, user_id) WHERE revoked_at IS NULL;

ALTER TABLE notification_routing_imports
    ADD COLUMN project_id text NOT NULL DEFAULT 'proj_default' REFERENCES project (id) ON DELETE CASCADE;
ALTER TABLE notification_routing_imports DROP CONSTRAINT notification_routing_imports_pkey;
ALTER TABLE notification_routing_imports ADD PRIMARY KEY (project_id, source);

-- +goose Down
DELETE FROM notification_routing_imports a
USING notification_routing_imports b
WHERE a.source = b.source AND a.project_id > b.project_id;
ALTER TABLE notification_routing_imports DROP CONSTRAINT notification_routing_imports_pkey;
ALTER TABLE notification_routing_imports ADD PRIMARY KEY (source);
ALTER TABLE notification_routing_imports DROP COLUMN project_id;

DROP TABLE web_push_subscriptions;

ALTER TABLE settings DROP COLUMN vapid_private_key;
ALTER TABLE settings DROP COLUMN vapid_public_key;

DELETE FROM notification_channels WHERE kind IN ('herald', 'webpush');
ALTER TABLE notification_channels DROP CONSTRAINT notification_channels_kind_check;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_check
    CHECK (kind IN ('email', 'webhook', 'matrix'));
