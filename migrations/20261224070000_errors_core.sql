-- +goose Up
-- v1.4 errors foundation: DSN keys, issues, monthly partitioned error events,
-- release health sessions and source-map metadata. Append-only.

CREATE TABLE error_keys (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  dsn_project_id BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE,
  public_key TEXT NOT NULL UNIQUE,
  enabled BOOLEAN NOT NULL DEFAULT true,
  rate_limit_per_min INTEGER NOT NULL DEFAULT 600 CHECK (rate_limit_per_min >= 1 AND rate_limit_per_min <= 1000000),
  last_used_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX error_keys_project_idx ON error_keys (project_id);

CREATE TABLE issues (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  group_key TEXT NOT NULL,
  grouping_version INTEGER NOT NULL DEFAULT 1,
  title TEXT NOT NULL,
  culprit TEXT NOT NULL DEFAULT '',
  level TEXT NOT NULL DEFAULT 'error',
  status TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored', 'regressed')),
  resolved_in_release TEXT NOT NULL DEFAULT '',
  resolved_in_next_release BOOLEAN NOT NULL DEFAULT false,
  ignore_until TIMESTAMPTZ,
  assigned_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
  first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  resolved_at TIMESTAMPTZ,
  regressed_at TIMESTAMPTZ,
  event_count BIGINT NOT NULL DEFAULT 0,
  user_count INTEGER NOT NULL DEFAULT 0,
  release TEXT NOT NULL DEFAULT '',
  environment TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT '',
  last_event_id TEXT NOT NULL DEFAULT '',
  tags JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, group_key)
);
CREATE INDEX issues_project_last_seen_idx ON issues (project_id, last_seen_at DESC);
CREATE INDEX issues_project_status_idx ON issues (project_id, status, last_seen_at DESC);
CREATE INDEX issues_project_assigned_idx ON issues (project_id, assigned_user_id) WHERE assigned_user_id IS NOT NULL;

CREATE TABLE error_event_ids (
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  event_id TEXT NOT NULL,
  issue_id TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  received_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project_id, event_id)
);

CREATE TABLE issue_users (
  issue_id TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  distinct_id TEXT NOT NULL,
  first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (issue_id, distinct_id)
);

CREATE TABLE error_events (
  id TEXT NOT NULL,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  issue_id TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  event_id TEXT NOT NULL,
  received_at TIMESTAMPTZ NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  release TEXT NOT NULL DEFAULT '',
  environment TEXT NOT NULL DEFAULT '',
  level TEXT NOT NULL DEFAULT 'error',
  platform TEXT NOT NULL DEFAULT '',
  transaction TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  culprit TEXT NOT NULL DEFAULT '',
  exception_type TEXT NOT NULL DEFAULT '',
  exception_value TEXT NOT NULL DEFAULT '',
  stacktrace JSONB NOT NULL DEFAULT '[]'::jsonb,
  breadcrumbs JSONB NOT NULL DEFAULT '[]'::jsonb,
  tags JSONB NOT NULL DEFAULT '{}'::jsonb,
  request JSONB NOT NULL DEFAULT '{}'::jsonb,
  user_context JSONB NOT NULL DEFAULT '{}'::jsonb,
  sdk JSONB NOT NULL DEFAULT '{}'::jsonb,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  grouping_version INTEGER NOT NULL DEFAULT 1,
  source TEXT NOT NULL DEFAULT 'sentry',
  PRIMARY KEY (id, received_at)
) PARTITION BY RANGE (received_at);
CREATE INDEX error_events_issue_idx ON error_events (issue_id, received_at DESC);
CREATE INDEX error_events_project_idx ON error_events (project_id, received_at DESC);

CREATE TABLE error_events_2026_12 PARTITION OF error_events
  FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE error_events_2027_01 PARTITION OF error_events
  FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE error_events_2027_02 PARTITION OF error_events
  FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE error_events_2027_03 PARTITION OF error_events
  FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-04-01 00:00:00+00');

CREATE TABLE releases (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  version TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, version)
);

CREATE TABLE release_sessions (
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  release TEXT NOT NULL,
  session_id TEXT NOT NULL,
  distinct_id TEXT NOT NULL DEFAULT '',
  environment TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'ok',
  errors INTEGER NOT NULL DEFAULT 0,
  started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  duration_ms DOUBLE PRECISION,
  PRIMARY KEY (project_id, session_id)
);
CREATE INDEX release_sessions_project_release_idx ON release_sessions (project_id, release, started_at);
CREATE INDEX release_sessions_project_env_idx ON release_sessions (project_id, environment, started_at);

CREATE TABLE release_artifacts (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  release TEXT NOT NULL DEFAULT '',
  debug_id TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'artifact_bundle',
  path TEXT NOT NULL,
  size_bytes BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (project_id, debug_id, kind)
);
CREATE INDEX release_artifacts_project_release_idx ON release_artifacts (project_id, release);

-- +goose Down
DROP INDEX IF EXISTS release_artifacts_project_release_idx;
DROP TABLE IF EXISTS release_artifacts;
DROP INDEX IF EXISTS release_sessions_project_env_idx;
DROP INDEX IF EXISTS release_sessions_project_release_idx;
DROP TABLE IF EXISTS release_sessions;
DROP TABLE IF EXISTS releases;
DROP TABLE IF EXISTS error_events_2027_03;
DROP TABLE IF EXISTS error_events_2027_02;
DROP TABLE IF EXISTS error_events_2027_01;
DROP TABLE IF EXISTS error_events_2026_12;
DROP INDEX IF EXISTS error_events_project_idx;
DROP INDEX IF EXISTS error_events_issue_idx;
DROP TABLE IF EXISTS error_events;
DROP TABLE IF EXISTS issue_users;
DROP TABLE IF EXISTS error_event_ids;
DROP INDEX IF EXISTS issues_project_assigned_idx;
DROP INDEX IF EXISTS issues_project_status_idx;
DROP INDEX IF EXISTS issues_project_last_seen_idx;
DROP TABLE IF EXISTS issues;
DROP INDEX IF EXISTS error_keys_project_idx;
DROP TABLE IF EXISTS error_keys;
