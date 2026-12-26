-- +goose Up
-- v1.5-5 revocable read-only and TV dashboard share links. Tokens are stored
-- as SHA-256 hashes; the plaintext token is returned once on creation.

CREATE TABLE dashboard_shares (
  id           text PRIMARY KEY,
  project_id   text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  dashboard_id text NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
  label        text NOT NULL DEFAULT '',
  token_hash   bytea NOT NULL UNIQUE,
  token_prefix text NOT NULL,
  variables    jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_by   text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  revoked_at   timestamptz,
  last_used_at timestamptz
);
CREATE INDEX dashboard_shares_project_dashboard_idx ON dashboard_shares (project_id, dashboard_id, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS dashboard_shares_project_dashboard_idx;
DROP TABLE IF EXISTS dashboard_shares;
