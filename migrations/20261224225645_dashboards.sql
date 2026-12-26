-- +goose Up
-- v1.5 dashboards: project-scoped boards of panels on a 12-column grid.
-- Options and variables are versioned JSON; panel queries are PromQL. Append-only.

CREATE TABLE dashboards (
  id          text PRIMARY KEY,
  project_id  text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name        text NOT NULL,
  description text NOT NULL DEFAULT '',
  tags        jsonb NOT NULL DEFAULT '[]'::jsonb,
  variables   jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);
CREATE INDEX dashboards_project_name_idx ON dashboards (project_id, name);

CREATE TABLE panels (
  id           text PRIMARY KEY,
  project_id   text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  dashboard_id text NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
  title        text NOT NULL,
  kind         text NOT NULL CHECK (kind IN ('line', 'area', 'bars', 'stat', 'gauge', 'table', 'heatmap', 'text', 'note', 'section')),
  query        text NOT NULL DEFAULT '',
  unit         text NOT NULL DEFAULT '',
  description  text NOT NULL DEFAULT '',
  x            integer NOT NULL DEFAULT 0 CHECK (x >= 0 AND x < 12),
  y            integer NOT NULL DEFAULT 0 CHECK (y >= 0),
  w            integer NOT NULL DEFAULT 4 CHECK (w >= 1 AND w <= 12),
  h            integer NOT NULL DEFAULT 4 CHECK (h >= 1 AND h <= 48),
  options      jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (x + w <= 12)
);
CREATE INDEX panels_project_dashboard_idx ON panels (project_id, dashboard_id);

-- +goose Down
DROP INDEX IF EXISTS panels_project_dashboard_idx;
DROP TABLE IF EXISTS panels;
DROP INDEX IF EXISTS dashboards_project_name_idx;
DROP TABLE IF EXISTS dashboards;
