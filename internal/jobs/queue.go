// Package jobs implements crowsnest's Postgres-backed job queue and scheduler.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNoJob = errors.New("no job available")

type Job struct {
	ID          int64
	Kind        string
	Payload     json.RawMessage
	WorkspaceID string
	Attempts    int
	MaxAttempts int
}

type Queue struct {
	db *pgxpool.Pool
}

func NewQueue(db *pgxpool.Pool) *Queue { return &Queue{db: db} }

func (q *Queue) ConnString() string {
	if q == nil || q.db == nil || q.db.Config() == nil || q.db.Config().ConnConfig == nil {
		return ""
	}
	return q.db.Config().ConnConfig.ConnString()
}

// Enqueue adds legacy-default work. New project-aware producers should use
// EnqueueForWorkspace so the job cannot be deduplicated or scoped to another
// workspace accidentally.
func (q *Queue) Enqueue(ctx context.Context, kind string, payload any, runAt time.Time, maxAttempts int) error {
	return q.EnqueueForWorkspace(ctx, "", kind, payload, runAt, maxAttempts)
}

// EnqueueForWorkspace adds work to one workspace. Identical unconsumed work in
// that workspace is not duplicated; payload comparison remains exact jsonb.
func (q *Queue) EnqueueForWorkspace(ctx context.Context, workspaceID, kind string, payload any, runAt time.Time, maxAttempts int) error {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	var workspaceValue any
	if workspaceID != "" {
		workspaceValue = workspaceID
	}
	tx, err := q.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin enqueue %s: %w", kind, err)
	}
	defer tx.Rollback(ctx)
	// The advisory lock closes the check-then-insert race without making job
	// payload uniqueness part of the durable schema. Collisions only serialize
	// unrelated enqueue calls; correctness comes from the exact jsonb predicate.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, workspaceID+":"+kind+":"+string(raw)); err != nil {
		return fmt.Errorf("lock enqueue %s: %w", kind, err)
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO jobs (kind, payload, run_at, max_attempts, workspace_id)
		SELECT $1, $2::jsonb, $3, $4, COALESCE($5::text, 'ws_default')
		WHERE NOT EXISTS (
			SELECT 1 FROM jobs
			WHERE kind = $1 AND payload = $2::jsonb AND completed_at IS NULL
			  AND workspace_id = COALESCE($5::text, 'ws_default')
		)`, kind, string(raw), runAt, maxAttempts, workspaceValue); err != nil {
		return fmt.Errorf("enqueue %s: %w", kind, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit enqueue %s: %w", kind, err)
	}
	_, _ = q.db.Exec(ctx, `SELECT pg_notify('crowsnest_jobs', $1)`, kind)
	return nil
}

// Claim atomically takes one due job. Stale locks are recovered after five
// minutes so a crashed worker does not strand the queue.
func (q *Queue) Claim(ctx context.Context, workerID string) (Job, error) {
	tx, err := q.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	var j Job
	err = tx.QueryRow(ctx, `
		SELECT id, kind, payload, workspace_id, attempts, max_attempts
		FROM jobs
		WHERE completed_at IS NULL
		  AND run_at <= now()
		  AND (locked_at IS NULL OR locked_at < now() - interval '5 minutes')
		ORDER BY run_at, id
		LIMIT 1
		FOR UPDATE SKIP LOCKED`).Scan(&j.ID, &j.Kind, &j.Payload, &j.WorkspaceID, &j.Attempts, &j.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE jobs SET locked_at = now(), locked_by = $2, attempts = attempts + 1 WHERE id = $1`, j.ID, workerID)
	if err != nil {
		return Job{}, err
	}
	j.Attempts++
	return j, tx.Commit(ctx)
}

func (q *Queue) Complete(ctx context.Context, id int64) error {
	_, err := q.db.Exec(ctx, `
		WITH completed AS (
			UPDATE jobs SET completed_at = now(), locked_at = NULL, locked_by = NULL, last_error = NULL
			WHERE id = $1 RETURNING workspace_id, kind
		)
		INSERT INTO workspace_job_heartbeats (workspace_id, kind, last_success_at)
		SELECT workspace_id, kind, now() FROM completed
		WHERE kind IN ('notify.drain', 'escalation.check', 'alerting.evaluate')
		ON CONFLICT (workspace_id, kind) DO UPDATE SET last_success_at = now()`, id)
	return err
}

// Fail records the error and either schedules a backoff retry or terminally
// completes the job after its final attempt. Terminal failures keep
// last_error for operators instead of disappearing silently.
func (q *Queue) Fail(ctx context.Context, j Job, cause error) error {
	msg := cause.Error()
	if j.Attempts >= j.MaxAttempts {
		_, err := q.db.Exec(ctx, `UPDATE jobs SET completed_at = now(), locked_at = NULL, locked_by = NULL, last_error = $2 WHERE id = $1`, j.ID, msg)
		return err
	}
	backoff := time.Duration(1<<min(j.Attempts, 6)) * time.Second
	_, err := q.db.Exec(ctx, `UPDATE jobs SET run_at = now() + $2::interval, locked_at = NULL, locked_by = NULL, last_error = $3 WHERE id = $1`, j.ID, backoff.String(), msg)
	return err
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
