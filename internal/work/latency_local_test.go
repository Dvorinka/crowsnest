package work

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

// TestLocalAlertToNotificationQueueLatency measures the local latency from the
// alert notification routing call (queueEventNotifications) through the job
// queue and notify.drain worker to a loopback webhook receiver. It logs p50/p95
// instead of asserting a timing threshold. Alert evaluation cadence is outside
// this measurement, and provider network time is not included.
func TestLocalAlertToNotificationQueueLatency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := testdb.New(t)
	st := store.New(db)
	queue := jobs.NewQueue(db)

	hit := make(chan time.Time, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit <- time.Now()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	if _, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "d16 local", Kind: "webhook", Target: srv.URL, Events: []string{"down"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Store: st, Queue: queue, AllowPrivate: true,
		SecretKey: "d16-latency-secret-key-0123456789abcdef", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	worker := jobs.NewWorker("d16-latency", slog.New(slog.NewTextHandler(io.Discard, nil)), queue, Handlers(deps))
	go worker.Run(ctx)

	waitIdle := func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			var open int
			_ = db.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE completed_at IS NULL`).Scan(&open)
			if open == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	measure := func() time.Duration {
		waitIdle()
		t0 := time.Now()
		if err := deps.queueEventNotifications(ctx, "down", "Monitor down", "example.com is down", json.RawMessage(`{"test":true}`), notificationTarget{}); err != nil {
			t.Fatalf("queue notification: %v", err)
		}
		select {
		case at := <-hit:
			elapsed := at.Sub(t0)
			waitIdle()
			return elapsed
		case <-time.After(10 * time.Second):
			var jobsTotal, jobsDone, notifs, sent int
			_ = db.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE completed_at IS NOT NULL) FROM jobs`).Scan(&jobsTotal, &jobsDone)
			_ = db.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE status = 'sent') FROM notifications`).Scan(&notifs, &sent)
			var lastErr string
			_ = db.QueryRow(context.Background(), `SELECT coalesce(max(last_error), '') FROM notifications`).Scan(&lastErr)
			t.Fatalf("notification was not delivered within 10s (jobs=%d done=%d notifications=%d sent=%d lastError=%q)", jobsTotal, jobsDone, notifs, sent, lastErr)
			return 0
		}
	}
	// Warm up worker LISTEN/poll and notification schema caches.
	_ = measure()
	const n = 30
	samples := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		samples = append(samples, float64(measure().Microseconds())/1000.0)
	}
	sort.Float64s(samples)
	pct := func(p float64) float64 { return samples[int(float64(len(samples)-1)*p)] }
	t.Logf("local alert->notification queue latency: n=%d p50=%.3fms p95=%.3fms p99=%.3fms max=%.3fms (loopback webhook; excludes alert evaluation interval and provider network)",
		n, pct(0.50), pct(0.95), pct(0.99), samples[len(samples)-1])
}
