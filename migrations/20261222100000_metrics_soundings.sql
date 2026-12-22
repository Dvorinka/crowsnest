-- +goose Up
-- Soundings (v1.2): project-scoped scrape targets and PromQL alert rules.

CREATE TABLE scrape_targets (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  job TEXT NOT NULL,
  url TEXT NOT NULL,
  interval_seconds INTEGER NOT NULL DEFAULT 30 CHECK (interval_seconds >= 5 AND interval_seconds <= 3600),
  timeout_seconds INTEGER NOT NULL DEFAULT 10 CHECK (timeout_seconds >= 1 AND timeout_seconds <= 120),
  labels JSONB NOT NULL DEFAULT '{}'::jsonb,
  bearer_token TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT true,
  last_scrape_at TIMESTAMPTZ,
  last_status TEXT NOT NULL DEFAULT 'pending' CHECK (last_status IN ('pending', 'up', 'down')),
  last_error TEXT NOT NULL DEFAULT '',
  last_duration_ms INTEGER NOT NULL DEFAULT 0,
  last_samples INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX scrape_targets_project_name_idx ON scrape_targets (project_id, name);

CREATE TABLE metric_alert_rules (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  expr TEXT NOT NULL,
  for_seconds INTEGER NOT NULL DEFAULT 60 CHECK (for_seconds >= 0 AND for_seconds <= 86400),
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info', 'warning', 'critical')),
  labels JSONB NOT NULL DEFAULT '{}'::jsonb,
  annotations JSONB NOT NULL DEFAULT '{}'::jsonb,
  channel_id TEXT REFERENCES notification_channels(id) ON DELETE SET NULL,
  enabled BOOLEAN NOT NULL DEFAULT true,
  state TEXT NOT NULL DEFAULT 'inactive' CHECK (state IN ('inactive', 'pending', 'firing')),
  pending_since TIMESTAMPTZ,
  firing_since TIMESTAMPTZ,
  last_eval_at TIMESTAMPTZ,
  last_value DOUBLE PRECISION,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX metric_alert_rules_project_enabled_idx ON metric_alert_rules (project_id, enabled);

-- +goose Down
DROP TABLE IF EXISTS metric_alert_rules;
DROP TABLE IF EXISTS scrape_targets;
