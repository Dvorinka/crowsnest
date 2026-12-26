-- +goose Up
-- v1.4 attachment blobs: metadata rows for Sentry attachment items stored on
-- the local data directory. Append-only.

CREATE TABLE error_attachments (
  id               text PRIMARY KEY,
  project_id       text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  issue_id         text REFERENCES issues(id) ON DELETE SET NULL,
  event_id         text NOT NULL,
  filename         text NOT NULL,
  content_type     text NOT NULL DEFAULT 'application/octet-stream',
  attachment_type  text NOT NULL DEFAULT '',
  size_bytes       bigint NOT NULL CHECK (size_bytes >= 0),
  sha256           text NOT NULL,
  blob_path        text NOT NULL,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, event_id, filename, sha256)
);
CREATE INDEX error_attachments_project_issue_idx ON error_attachments (project_id, issue_id, created_at);

-- +goose Down
DROP INDEX IF EXISTS error_attachments_project_issue_idx;
DROP TABLE IF EXISTS error_attachments;
