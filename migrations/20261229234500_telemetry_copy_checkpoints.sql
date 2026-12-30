-- Resumable PostgreSQL -> ClickHouse telemetry copy checkpoints (D2).
-- One row per target, project scope and signal. Append-only migration.

-- +goose Up
CREATE TABLE telemetry_copy_checkpoints (
    target      text NOT NULL,
    project_id  text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    signal      text NOT NULL,
    cursor_ts   timestamptz NOT NULL DEFAULT '1970-01-01T00:00:00Z',
    cursor_a    text NOT NULL DEFAULT '',
    cursor_b    text NOT NULL DEFAULT '',
    rows_copied bigint NOT NULL DEFAULT 0,
    batches     integer NOT NULL DEFAULT 0,
    last_error  text NOT NULL DEFAULT '',
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (target, project_id, signal)
);

CREATE INDEX telemetry_copy_checkpoints_project_idx ON telemetry_copy_checkpoints (project_id);

-- +goose Down
DROP TABLE IF EXISTS telemetry_copy_checkpoints;
