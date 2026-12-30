package jobs

import (
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestWorkspaceTimers(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	q := NewQueue(db)
	s := NewScheduler(slog.Default(), db, q)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, want int) {
		t.Helper()
		var got int
		if err := db.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d (%v), want %d", sql, got, err, want)
		}
	}
	scan := func() {
		t.Helper()
		if err := s.enqueueWorkspaceJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'B', 'b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'B', 'b');
		INSERT INTO alert_rules (id, project_id, workspace_id, name, kind, enabled)
		VALUES ('r', 'proj_b', 'ws_b', 'Alert', 'uptime', false);
		INSERT INTO notifications (subject, body, next_attempt_at) VALUES ('Later', 'Body', now() + interval '1 hour');
		INSERT INTO project_module (project_id, module, enabled) VALUES ('proj_b','inbox',true)
		ON CONFLICT (project_id,module) DO UPDATE SET enabled = true`)
	for range 10 {
		scan()
		s.enqueueInboxJobs(ctx)
	}
	count("SELECT count(*) FROM jobs", 0)
	count("SELECT count(*) FROM workspace_job_heartbeats WHERE last_success_at IS NOT NULL", 6)

	exec(`UPDATE alert_rules SET enabled = true;
		UPDATE workspace_job_heartbeats SET last_success_at = now() - interval '3 minutes'
		WHERE workspace_id = 'ws_b' AND kind = 'alerting.evaluate'`)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.enqueueWorkspaceJobs(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	count("SELECT count(*) FROM jobs", 1)
	j, err := q.Claim(ctx, "test")
	if err != nil || j.Kind != "alerting.evaluate" || j.WorkspaceID != "ws_b" {
		t.Fatalf("wrong job %+v, %v", j, err)
	}
	if err := q.Fail(ctx, j, errors.New("temporary failure")); err != nil {
		t.Fatal(err)
	}
	scan()
	count("SELECT count(*) FROM jobs WHERE run_at > created_at AND attempts = 1", 1)
	if n, err := staleEvaluators(ctx, db); err != nil || n != 1 {
		t.Fatalf("retry masked stalled evaluator: %d (%v)", n, err)
	}
	exec("UPDATE jobs SET run_at = now()")
	retry, err := q.Claim(ctx, "test")
	if err != nil || retry.ID != j.ID || retry.Attempts != 2 {
		t.Fatalf("wrong retry %+v, %v", retry, err)
	}
	if err := q.Complete(ctx, retry.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := staleEvaluators(ctx, db); err != nil || n != 0 {
		t.Fatalf("stale after success: %d (%v)", n, err)
	}
	exec(`UPDATE alert_rules SET enabled = false;
		UPDATE notifications SET next_attempt_at = now();
		INSERT INTO monitors (id, project_id, name, type, target, interval_seconds)
		VALUES ('mon_b', 'proj_b', 'Site', 'http', 'https://example.test', 60);
		INSERT INTO incidents (id, project_id, monitor_id, title, state)
		VALUES ('inc_b', 'proj_b', 'mon_b', 'Incident', 'open');
		INSERT INTO escalation_policies (id, project_id, workspace_id, name)
		VALUES ('ep_b', 'proj_b', 'ws_b', 'Escalate');
		INSERT INTO escalation_steps (id, policy_id, step_order, target_type, target_id)
		VALUES ('step_b', 'ep_b', 0, 'email', 'oncall@example.test')`)
	scan()
	count("SELECT count(*) FROM jobs WHERE completed_at IS NULL", 2)
	count("SELECT count(*) FROM jobs WHERE kind = 'notify.drain' AND workspace_id = 'ws_default'", 1)
	count("SELECT count(*) FROM jobs WHERE kind = 'escalation.check' AND workspace_id = 'ws_b'", 1)
	exec(`UPDATE jobs SET completed_at = now();
		UPDATE notifications SET status = 'sent';
		INSERT INTO incident_escalations (id, project_id, incident_id, policy_id, step_id, step_order)
		VALUES ('fired', 'proj_b', 'inc_b', 'ep_b', 'step_b', 0)`)
	scan()
	count("SELECT count(*) FROM jobs WHERE completed_at IS NULL", 0)
	exec(`UPDATE escalation_policies SET repeat_count = 2;
		UPDATE incident_escalations SET repeat_index = 1`)
	scan()
	count("SELECT count(*) FROM jobs WHERE completed_at IS NULL AND kind = 'escalation.check'", 1)
}

func TestPruneCompletedJobsInBatches(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	if _, err := db.Exec(ctx, `
		INSERT INTO jobs (kind, completed_at)
		SELECT 'old', now() - interval '8 days' FROM generate_series(1, 2001);
		INSERT INTO jobs (kind, completed_at, last_error) VALUES
		('old failed', now() - interval '31 days', 'failed'),
		('recent failed', now() - interval '29 days', 'failed'),
		('recent', now() - interval '6 days', NULL), ('retry', NULL, 'failed'), ('pending', NULL, NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := store.New(db).PruneCompletedJobs(ctx); err != nil {
		t.Fatal(err)
	}
	var total, old int
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE kind LIKE 'old%') FROM jobs`).Scan(&total, &old); err != nil || total != 4 || old != 0 {
		t.Fatalf("remaining %d, old %d (%v)", total, old, err)
	}
}
