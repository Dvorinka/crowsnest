-- +goose NO TRANSACTION
-- +goose Up
CREATE TABLE IF NOT EXISTS workspace_job_heartbeats (
    workspace_id text NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('notify.drain', 'escalation.check', 'alerting.evaluate')),
    created_at timestamptz NOT NULL DEFAULT now(),
    last_success_at timestamptz,
    PRIMARY KEY (workspace_id, kind)
);

INSERT INTO workspace_job_heartbeats (workspace_id, kind)
SELECT id, 'alerting.evaluate' FROM workspace
ON CONFLICT DO NOTHING;

-- A failed concurrent build can leave an invalid index. Rebuild on retry.
DROP INDEX CONCURRENTLY IF EXISTS jobs_completed_at_idx;
CREATE INDEX CONCURRENTLY jobs_completed_at_idx ON jobs (completed_at) WHERE completed_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS jobs_completed_at_idx;
DROP TABLE IF EXISTS workspace_job_heartbeats;
