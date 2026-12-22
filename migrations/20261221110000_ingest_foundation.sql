-- Ingest foundation: project-scoped ingest keys, source counters, saved
-- event measures, per-project field roles, and generic webhook mappings.

-- +goose Up
CREATE TABLE ingest_keys (
    id                 text PRIMARY KEY,
    project_id         text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name               text NOT NULL,
    prefix             text NOT NULL,
    key_hash           bytea NOT NULL UNIQUE,
    protocols          text[] NOT NULL DEFAULT ARRAY['events']::text[],
    rate_limit_per_min integer NOT NULL DEFAULT 120000 CHECK (rate_limit_per_min >= 1 AND rate_limit_per_min <= 10000000),
    last_used_at       timestamptz,
    rotated_at         timestamptz,
    revoked_at         timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ingest_keys_project_id_idx ON ingest_keys (project_id, created_at DESC);

CREATE TABLE ingest_source_stats (
    project_id       text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    source           text NOT NULL,
    accepted_count   bigint NOT NULL DEFAULT 0,
    dropped_count    bigint NOT NULL DEFAULT 0,
    last_seen_at     timestamptz,
    last_drop_reason text NOT NULL DEFAULT '',
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, source)
);

CREATE TABLE saved_measures (
    id         text PRIMARY KEY,
    project_id text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name       text NOT NULL,
    event_name text NOT NULL,
    measure    text NOT NULL,
    field      text NOT NULL DEFAULT '',
    group_by   text NOT NULL DEFAULT '',
    filters    jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX saved_measures_project_id_idx ON saved_measures (project_id, created_at DESC);

CREATE TABLE event_field_roles (
    project_id text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    field_key  text NOT NULL,
    role       text NOT NULL CHECK (role IN ('default', 'personal', 'money', 'duration')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, field_key)
);

CREATE TABLE webhook_mappings (
    id             text PRIMARY KEY,
    project_id     text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name           text NOT NULL,
    slug           text NOT NULL UNIQUE,
    event_field    text NOT NULL DEFAULT 'event',
    event_default  text NOT NULL DEFAULT 'webhook event',
    distinct_field text NOT NULL DEFAULT 'distinct_id',
    time_field     text NOT NULL DEFAULT 'timestamp',
    enabled        boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX webhook_mappings_project_id_idx ON webhook_mappings (project_id, created_at DESC);

ALTER TABLE app_events ADD COLUMN ingest_key_id text REFERENCES ingest_keys (id) ON DELETE SET NULL;
ALTER TABLE app_events DROP CONSTRAINT IF EXISTS app_events_source_check;
ALTER TABLE app_events ADD CONSTRAINT app_events_source_check CHECK (source IN ('posthog', 'segment', 'http', 'webhook'));

-- +goose Down
DELETE FROM app_events WHERE source = 'webhook';
ALTER TABLE app_events DROP CONSTRAINT IF EXISTS app_events_source_check;
ALTER TABLE app_events ADD CONSTRAINT app_events_source_check CHECK (source IN ('posthog', 'segment', 'http'));
ALTER TABLE app_events DROP COLUMN IF EXISTS ingest_key_id;
DROP TABLE IF EXISTS webhook_mappings;
DROP TABLE IF EXISTS event_field_roles;
DROP TABLE IF EXISTS saved_measures;
DROP TABLE IF EXISTS ingest_source_stats;
DROP TABLE IF EXISTS ingest_keys;
