-- +goose Up
-- A3b: project-scoped service discovery configs and generated scrape targets.

CREATE TABLE scrape_discoveries (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('file', 'dns', 'docker')),
  job TEXT NOT NULL,
  config JSONB NOT NULL DEFAULT '{}'::jsonb,
  interval_seconds INTEGER NOT NULL DEFAULT 30 CHECK (interval_seconds >= 5 AND interval_seconds <= 3600),
  timeout_seconds INTEGER NOT NULL DEFAULT 10 CHECK (timeout_seconds >= 1 AND timeout_seconds <= 120),
  labels JSONB NOT NULL DEFAULT '{}'::jsonb,
  relabel JSONB NOT NULL DEFAULT '[]'::jsonb,
  enabled BOOLEAN NOT NULL DEFAULT true,
  last_refresh_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  last_targets INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);

CREATE INDEX scrape_discoveries_project_enabled_idx ON scrape_discoveries (project_id, enabled);

ALTER TABLE scrape_targets ADD COLUMN discovery_id TEXT REFERENCES scrape_discoveries(id) ON DELETE CASCADE;
ALTER TABLE scrape_targets ADD COLUMN discovery_key TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX scrape_targets_discovery_key_idx ON scrape_targets (discovery_id, discovery_key) WHERE discovery_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS scrape_targets_discovery_key_idx;
ALTER TABLE scrape_targets DROP COLUMN IF EXISTS discovery_key;
ALTER TABLE scrape_targets DROP COLUMN IF EXISTS discovery_id;
DROP TABLE IF EXISTS scrape_discoveries;
