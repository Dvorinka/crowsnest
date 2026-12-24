-- +goose Up
-- v1.4-5 error alert rules: new issue, regression, frequency and crash-free
-- rate rules evaluated by the error drainer and routed through the existing
-- notification routing. Append-only.

CREATE TABLE error_rules (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('new_issue', 'regression', 'frequency', 'crash_free')),
  enabled BOOLEAN NOT NULL DEFAULT true,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info', 'warning', 'critical')),
  threshold DOUBLE PRECISION NOT NULL DEFAULT 0,
  window_minutes INTEGER NOT NULL DEFAULT 60 CHECK (window_minutes BETWEEN 1 AND 1440),
  channel_id TEXT REFERENCES notification_channels(id) ON DELETE SET NULL,
  state TEXT NOT NULL DEFAULT 'inactive' CHECK (state IN ('inactive', 'pending', 'firing')),
  last_fired_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);
CREATE INDEX error_rules_project_kind_enabled_idx ON error_rules (project_id, kind, enabled);

-- +goose Down
DROP INDEX IF EXISTS error_rules_project_kind_enabled_idx;
DROP TABLE IF EXISTS error_rules;
