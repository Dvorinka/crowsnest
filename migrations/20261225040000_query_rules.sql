-- +goose Up
CREATE TABLE telemetry_query_rules (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  workspace_id TEXT NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  signal TEXT NOT NULL CHECK (signal IN ('logs', 'traces')),
  query_text TEXT NOT NULL DEFAULT '',
  condition TEXT NOT NULL CHECK (condition IN ('count_above', 'count_below', 'absence')),
  threshold DOUBLE PRECISION NOT NULL DEFAULT 0,
  window_seconds INTEGER NOT NULL DEFAULT 300 CHECK (window_seconds >= 60 AND window_seconds <= 86400),
  for_seconds INTEGER NOT NULL DEFAULT 0 CHECK (for_seconds >= 0 AND for_seconds <= 86400),
  severity TEXT NOT NULL DEFAULT 'warn' CHECK (severity IN ('info', 'warn', 'critical')),
  enabled BOOLEAN NOT NULL DEFAULT true,
  channel_id TEXT REFERENCES notification_channels(id) ON DELETE SET NULL,
  state TEXT NOT NULL DEFAULT 'inactive' CHECK (state IN ('inactive', 'pending', 'firing')),
  pending_since TIMESTAMPTZ,
  firing_since TIMESTAMPTZ,
  last_eval_at TIMESTAMPTZ,
  last_count BIGINT,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX telemetry_query_rules_project_enabled_idx ON telemetry_query_rules (project_id, enabled);

-- +goose Down
DROP TABLE IF EXISTS telemetry_query_rules;
