package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type HandlerFunc func(context.Context, Job) error

type Worker struct {
	id       string
	log      *slog.Logger
	queue    *Queue
	handlers map[string]HandlerFunc
	interval time.Duration
}

func NewWorker(id string, log *slog.Logger, queue *Queue, handlers map[string]HandlerFunc) *Worker {
	return &Worker{id: id, log: log, queue: queue, handlers: handlers, interval: 500 * time.Millisecond}
}

func (w *Worker) Run(ctx context.Context) {
	w.log.Info("worker started", "worker_id", w.id)
	wake := make(chan struct{}, 1)
	go w.listen(ctx, wake)
	for {
		select {
		case <-ctx.Done():
			w.log.Info("worker stopped", "worker_id", w.id)
			return
		default:
		}
		j, err := w.queue.Claim(ctx, w.id)
		if errors.Is(err, ErrNoJob) {
			if !waitForWork(ctx, w.interval, wake) {
				return
			}
			continue
		}
		if err != nil {
			w.log.Error("claim job", "error", err)
			if !sleep(ctx, 2*time.Second) {
				return
			}
			continue
		}
		h, ok := w.handlers[j.Kind]
		if !ok {
			err = fmt.Errorf("no handler for job kind %q", j.Kind)
		} else {
			err = h(ctx, j)
		}
		if err == nil {
			if err := w.queue.Complete(ctx, j.ID); err != nil {
				w.log.Error("complete job", "job", j.ID, "error", err)
			}
			continue
		}
		w.log.Warn("job failed", "job", j.ID, "kind", j.Kind, "attempt", j.Attempts, "error", err)
		if ferr := w.queue.Fail(ctx, j, err); ferr != nil {
			w.log.Error("mark job failed", "job", j.ID, "error", ferr)
		}
	}
}

// listen uses LISTEN/NOTIFY as a wake-up hint. Polling remains as the
// correctness fallback, so a dropped listener never strands queued work.
func (w *Worker) listen(ctx context.Context, wake chan<- struct{}) {
	connString := w.queue.ConnString()
	if connString == "" {
		return
	}
	for {
		conn, err := pgx.Connect(ctx, connString)
		if err != nil {
			if !sleep(ctx, 2*time.Second) {
				return
			}
			continue
		}
		if _, err := conn.Exec(ctx, `LISTEN crowsnest_jobs`); err != nil {
			_ = conn.Close(ctx)
			if !sleep(ctx, 2*time.Second) {
				return
			}
			continue
		}
		for {
			_, err := conn.WaitForNotification(ctx)
			if err != nil {
				_ = conn.Close(context.Background())
				break
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func waitForWork(ctx context.Context, d time.Duration, wake <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return true
	case <-t.C:
		return true
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Counts are surfaced by the health endpoint.
type Counts struct {
	Queued    int `json:"queued"`
	Running   int `json:"running"`
	Failed    int `json:"failed"`
	Completed int `json:"completed"`
}

func QueueCounts(ctx context.Context, db *pgxpool.Pool) (Counts, error) {
	var c Counts
	err := db.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE completed_at IS NULL AND locked_at IS NULL),
			count(*) FILTER (WHERE completed_at IS NULL AND locked_at IS NOT NULL),
			count(*) FILTER (WHERE completed_at IS NOT NULL AND last_error IS NOT NULL),
			count(*) FILTER (WHERE completed_at IS NOT NULL AND last_error IS NULL)
		FROM jobs`).Scan(&c.Queued, &c.Running, &c.Failed, &c.Completed)
	return c, err
}

// WatchEvaluator runs in the serving process so a stalled or missing worker
// cannot suppress its own warning. Report transitions, not every missed tick.
func WatchEvaluator(ctx context.Context, log *slog.Logger, db *pgxpool.Pool) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	stalled := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			count, err := staleEvaluators(ctx, db)
			if err != nil {
				if ctx.Err() == nil {
					log.Warn("read evaluator heartbeat", "error", err)
				}
				continue
			}
			if count > 0 && !stalled {
				log.Error("Crowsnest itself is not checking", "workspaces", count)
			} else if count == 0 && stalled {
				log.Info("Crowsnest checks resumed")
			}
			stalled = count > 0
		}
	}
}

func staleEvaluators(ctx context.Context, db *pgxpool.Pool) (int, error) {
	var count int
	err := db.QueryRow(ctx, `
		SELECT count(*) FROM workspace_job_heartbeats
		WHERE kind = 'alerting.evaluate'
		AND coalesce(last_success_at, created_at) < now() - interval '2 minutes'`).Scan(&count)
	return count, err
}
