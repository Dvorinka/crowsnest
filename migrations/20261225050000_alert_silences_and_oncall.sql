-- +goose Up
CREATE TABLE alert_silences (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  workspace_id TEXT NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  matchers JSONB NOT NULL DEFAULT '{}'::jsonb,
  comment TEXT NOT NULL DEFAULT '',
  starts_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  ends_at TIMESTAMPTZ NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expired_at TIMESTAMPTZ
);
CREATE INDEX alert_silences_project_active_idx ON alert_silences (project_id, ends_at) WHERE expired_at IS NULL;

CREATE TABLE oncall_schedules (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  workspace_id TEXT NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  description TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX oncall_schedules_project_idx ON oncall_schedules (project_id);

CREATE TABLE oncall_layers (
  id TEXT PRIMARY KEY,
  schedule_id TEXT NOT NULL REFERENCES oncall_schedules(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  rotation_type TEXT NOT NULL DEFAULT 'weekly' CHECK (rotation_type IN ('daily', 'weekly', 'custom')),
  handoff_time TEXT NOT NULL DEFAULT '09:00',
  handoff_day INTEGER NOT NULL DEFAULT 1,
  shift_hours INTEGER NOT NULL DEFAULT 0,
  members JSONB NOT NULL DEFAULT '[]'::jsonb,
  starts_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX oncall_layers_schedule_idx ON oncall_layers (schedule_id, position);

CREATE TABLE oncall_overrides (
  id TEXT PRIMARY KEY,
  schedule_id TEXT NOT NULL REFERENCES oncall_schedules(id) ON DELETE CASCADE,
  user_name TEXT NOT NULL,
  user_email TEXT NOT NULL DEFAULT '',
  starts_at TIMESTAMPTZ NOT NULL,
  ends_at TIMESTAMPTZ NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX oncall_overrides_schedule_idx ON oncall_overrides (schedule_id, starts_at, ends_at);

CREATE TABLE escalation_policies (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  workspace_id TEXT NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  repeat_count INTEGER NOT NULL DEFAULT 1 CHECK (repeat_count >= 0 AND repeat_count <= 20),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX escalation_policies_project_idx ON escalation_policies (project_id);

CREATE TABLE escalation_steps (
  id TEXT PRIMARY KEY,
  policy_id TEXT NOT NULL REFERENCES escalation_policies(id) ON DELETE CASCADE,
  step_order INTEGER NOT NULL,
  delay_minutes INTEGER NOT NULL DEFAULT 0 CHECK (delay_minutes >= 0 AND delay_minutes <= 1440),
  target_type TEXT NOT NULL CHECK (target_type IN ('schedule', 'channel', 'email')),
  target_id TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX escalation_steps_policy_idx ON escalation_steps (policy_id, step_order);

CREATE TABLE ack_tokens (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  token_hash BYTEA NOT NULL UNIQUE,
  recipient TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ NOT NULL,
  used_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ack_tokens_incident_idx ON ack_tokens (incident_id);

ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_tool_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_tool_check
  CHECK (tool IN ('pause_monitor', 'resume_monitor', 'resolve_incident', 'acknowledge_incident', 'add_incident_event'));

-- +goose Down
ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_tool_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_tool_check
  CHECK (tool IN ('pause_monitor', 'resume_monitor', 'resolve_incident', 'add_incident_event'));
DROP TABLE IF EXISTS ack_tokens;
DROP TABLE IF EXISTS escalation_steps;
DROP TABLE IF EXISTS escalation_policies;
DROP TABLE IF EXISTS oncall_overrides;
DROP TABLE IF EXISTS oncall_layers;
DROP TABLE IF EXISTS oncall_schedules;
DROP TABLE IF EXISTS alert_silences;
