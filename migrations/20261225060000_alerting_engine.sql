-- +goose Up
-- v2.1 unified alerting engine, incident entity grouping, escalation policy
-- progress and acknowledgement state. Append-only.

CREATE TABLE alert_rules (
  id              TEXT PRIMARY KEY,
  project_id      TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  workspace_id    TEXT NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  name            TEXT NOT NULL,
  kind            TEXT NOT NULL CHECK (kind IN ('promql', 'query', 'errors', 'uptime', 'domain', 'product')),
  expr            TEXT NOT NULL DEFAULT '',
  condition       TEXT NOT NULL DEFAULT '',
  threshold       DOUBLE PRECISION NOT NULL DEFAULT 0,
  for_seconds     INTEGER NOT NULL DEFAULT 0 CHECK (for_seconds >= 0 AND for_seconds <= 86400),
  window_seconds  INTEGER NOT NULL DEFAULT 300 CHECK (window_seconds >= 60 AND window_seconds <= 604800),
  severity        TEXT NOT NULL DEFAULT 'warn' CHECK (severity IN ('info', 'warn', 'critical')),
  enabled         BOOLEAN NOT NULL DEFAULT true,
  channel_id      TEXT REFERENCES notification_channels(id) ON DELETE SET NULL,
  labels          JSONB NOT NULL DEFAULT '{}'::jsonb,
  annotations     JSONB NOT NULL DEFAULT '{}'::jsonb,
  state           TEXT NOT NULL DEFAULT 'inactive' CHECK (state IN ('inactive', 'pending', 'firing')),
  pending_since   TIMESTAMPTZ,
  firing_since    TIMESTAMPTZ,
  last_eval_at    TIMESTAMPTZ,
  last_value      DOUBLE PRECISION,
  last_error      TEXT NOT NULL DEFAULT '',
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);
CREATE INDEX alert_rules_project_enabled_idx ON alert_rules (project_id, enabled);
CREATE INDEX alert_rules_project_kind_idx ON alert_rules (project_id, kind);

CREATE TABLE alerts (
  id              TEXT PRIMARY KEY,
  project_id      TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  rule_id         TEXT NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
  fingerprint     TEXT NOT NULL DEFAULT '',
  state           TEXT NOT NULL CHECK (state IN ('firing', 'resolved')),
  severity        TEXT NOT NULL DEFAULT 'warn',
  title           TEXT NOT NULL,
  summary         TEXT NOT NULL DEFAULT '',
  value           DOUBLE PRECISION,
  labels          JSONB NOT NULL DEFAULT '{}'::jsonb,
  incident_id     TEXT REFERENCES incidents(id) ON DELETE SET NULL,
  fired_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  resolved_at     TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX alerts_project_state_idx ON alerts (project_id, state, fired_at DESC);
CREATE INDEX alerts_rule_fingerprint_idx ON alerts (rule_id, fingerprint, state);
CREATE INDEX alerts_incident_idx ON alerts (incident_id) WHERE incident_id IS NOT NULL;

ALTER TABLE incidents ADD COLUMN acknowledged_at TIMESTAMPTZ;

CREATE TABLE incident_entities (
  incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  project_id  TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  entity_id   TEXT NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (incident_id, entity_id)
);
CREATE INDEX incident_entities_project_entity_idx ON incident_entities (project_id, entity_id, incident_id);

CREATE TABLE incident_escalations (
  id           TEXT PRIMARY KEY,
  project_id   TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  incident_id  TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  policy_id    TEXT NOT NULL REFERENCES escalation_policies(id) ON DELETE CASCADE,
  step_id      TEXT NOT NULL REFERENCES escalation_steps(id) ON DELETE CASCADE,
  step_order   INTEGER NOT NULL,
  repeat_index INTEGER NOT NULL DEFAULT 0,
  recipient    TEXT NOT NULL DEFAULT '',
  token_id     TEXT REFERENCES ack_tokens(id) ON DELETE SET NULL,
  fired_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (incident_id, policy_id, step_order, repeat_index)
);
CREATE INDEX incident_escalations_incident_idx ON incident_escalations (incident_id, fired_at);
CREATE INDEX incident_escalations_project_idx ON incident_escalations (project_id, fired_at DESC);

-- Backfill existing open incidents with their primary monitor entity.
INSERT INTO incident_entities (incident_id, project_id, entity_id)
SELECT i.id, i.project_id, e.id
FROM incidents i
JOIN entities e ON e.project_id = i.project_id AND e.kind = 'monitor' AND e.key = i.monitor_id
ON CONFLICT (incident_id, entity_id) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS incident_escalations;
DROP TABLE IF EXISTS incident_entities;
ALTER TABLE incidents DROP COLUMN IF EXISTS acknowledged_at;
DROP TABLE IF EXISTS alerts;
DROP TABLE IF EXISTS alert_rules;
