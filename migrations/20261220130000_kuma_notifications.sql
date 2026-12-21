-- +goose Up
ALTER TABLE notification_channels ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE notification_channels ADD COLUMN source_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX notification_channels_source_id_unique ON notification_channels (source, source_id)
WHERE source <> '' AND source_id <> '';

CREATE TABLE monitor_notification_links (
    id          bigserial PRIMARY KEY,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    channel_id  text NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (monitor_id, channel_id)
);
CREATE UNIQUE INDEX monitor_notification_links_source_id_unique ON monitor_notification_links (source, source_id)
WHERE source <> '' AND source_id <> '';
CREATE INDEX monitor_notification_links_monitor ON monitor_notification_links (monitor_id);

-- A completed SQLite notification import activates the Kuma-only association
-- override. Other monitors and user-managed routing rules keep their behavior.
CREATE TABLE notification_routing_imports (
    source       text PRIMARY KEY,
    imported_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE notification_routing_imports;
DROP TABLE monitor_notification_links;
DROP INDEX IF EXISTS notification_channels_source_id_unique;
ALTER TABLE notification_channels DROP COLUMN source_id;
ALTER TABLE notification_channels DROP COLUMN source;
