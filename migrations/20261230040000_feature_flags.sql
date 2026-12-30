-- v2.3 Pennants: feature flags, exposures and experiments plus the flags module.
-- +goose Up
ALTER TABLE project_module DROP CONSTRAINT IF EXISTS project_module_module_check;
ALTER TABLE project_module
  ADD CONSTRAINT project_module_module_check
  CHECK (module IN ('uptime', 'domains', 'status_pages', 'hosts', 'metrics', 'logs', 'traces', 'issues', 'sessions', 'analytics', 'inbox', 'flags'));

INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
SELECT p.id, 'flags', false, '{}'::jsonb, COALESCE((SELECT retention_days FROM settings WHERE id = 1), 90)
FROM project p
ON CONFLICT (project_id, module) DO NOTHING;

CREATE TABLE feature_flags (
    id               text PRIMARY KEY,
    project_id       text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    key              text NOT NULL,
    name             text NOT NULL DEFAULT '',
    description      text NOT NULL DEFAULT '',
    flag_type        text NOT NULL DEFAULT 'boolean' CHECK (flag_type IN ('boolean', 'multivariate')),
    enabled          boolean NOT NULL DEFAULT false,
    rollout_percent  double precision NOT NULL DEFAULT 0 CHECK (rollout_percent >= 0 AND rollout_percent <= 100),
    variants         jsonb NOT NULL DEFAULT '[]'::jsonb,
    default_variant  text NOT NULL DEFAULT 'false',
    conditions       jsonb NOT NULL DEFAULT '[]'::jsonb,
    environments     jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, key)
);

CREATE INDEX feature_flags_project_idx ON feature_flags (project_id, key);

CREATE TABLE flag_exposures (
    id          bigserial PRIMARY KEY,
    project_id  text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    flag_key    text NOT NULL,
    variant     text NOT NULL,
    distinct_id text NOT NULL,
    ts          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, flag_key, distinct_id)
);

CREATE INDEX flag_exposures_project_flag_idx ON flag_exposures (project_id, flag_key, variant);

CREATE TABLE experiments (
    id          text PRIMARY KEY,
    project_id  text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name        text NOT NULL,
    flag_key    text NOT NULL,
    goal_event  text NOT NULL,
    min_sample  integer NOT NULL DEFAULT 30 CHECK (min_sample >= 1 AND min_sample <= 100000),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX experiments_project_idx ON experiments (project_id, created_at DESC);

-- +goose Down
DROP TABLE experiments;
DROP TABLE flag_exposures;
DROP TABLE feature_flags;
DELETE FROM project_module WHERE module = 'flags';
ALTER TABLE project_module DROP CONSTRAINT IF EXISTS project_module_module_check;
ALTER TABLE project_module
  ADD CONSTRAINT project_module_module_check
  CHECK (module IN ('uptime', 'domains', 'status_pages', 'hosts', 'metrics', 'logs', 'traces', 'issues', 'sessions', 'analytics', 'inbox'));
