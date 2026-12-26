-- +goose Up
-- v2.4 cross-store privacy deletion requests. Append-only.
-- One row tracks one distinct ID deletion across Postgres, ClickHouse, TSDB
-- and local blobs, with per-store progress in JSON and a retryable status.

CREATE TABLE deletion_requests (
    id           text PRIMARY KEY,
    project_id   text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    workspace_id text NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    distinct_id  text NOT NULL,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'partial', 'completed', 'failed')),
    requested_by text NOT NULL DEFAULT '',
    stores       jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);

CREATE INDEX deletion_requests_project_created_idx ON deletion_requests (project_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS deletion_requests;
