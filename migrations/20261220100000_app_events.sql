-- +goose Up
-- Custom events from any app (the older `events` table is the internal audit log): PostHog, Segment or the native HTTP API.
-- Properties are free-form jsonb; nothing here knows what an app measures.
CREATE TABLE app_events (
    id          bigserial PRIMARY KEY,
    dedupe_id   text,
    dedupe_scope text NOT NULL DEFAULT '',
    ts          timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    name        text NOT NULL,
    source      text NOT NULL CHECK (source IN ('posthog', 'segment', 'http')),
    distinct_id text NOT NULL DEFAULT '',
    key_id      text REFERENCES api_keys(id) ON DELETE SET NULL,
    props       jsonb NOT NULL DEFAULT '{}'::jsonb
);
-- Retries carry the same PostHog uuid, Segment messageId or native id. The
-- dedupe scope keeps identical ids from different apps or users independent.
CREATE UNIQUE INDEX app_events_dedupe ON app_events (dedupe_scope, dedupe_id) WHERE dedupe_id IS NOT NULL;
CREATE INDEX app_events_name_ts ON app_events (name, ts DESC);
CREATE INDEX app_events_ts ON app_events (ts DESC);

-- +goose Down
DROP TABLE app_events;
