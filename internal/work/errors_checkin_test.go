package work

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestSentryCheckInMissedHeartbeatOpensIncidentThroughMonitorCheck(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	queue := jobs.NewQueue(pool)
	d := Deps{Store: st, Queue: queue, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	now := time.Now().UTC()

	// A Sentry check-in maps to a push monitor whose last heartbeat is old.
	scoped := st.ForProject(store.DefaultProjectID)
	outcome, err := scoped.RecordSentryCheckIn(ctx, store.SentryCheckInInput{
		MonitorSlug: "nightly-backup", CheckInID: "ci-old", Status: "up", OccurredAt: now.Add(-10 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	mon := outcome.Monitor
	if mon.Type != "push" || mon.IntervalSeconds != 300 || mon.LastCheckAt == nil {
		t.Fatalf("monitor = %+v", mon)
	}

	// The existing monitor.check path (check.Run) treats the late heartbeat as down.
	checked, err := check.RunWithRetries(ctx, mon, check.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if checked.Status != "down" || !strings.Contains(checked.Error, "heartbeat is late") {
		t.Fatalf("push check = %+v", checked)
	}
	if err := d.recordMonitorOutcome(ctx, mon, checked); err != nil {
		t.Fatal(err)
	}
	var open int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1 AND state = 'open'`, mon.ID).Scan(&open); err != nil || open != 1 {
		t.Fatalf("open incidents after missed check-in = %d (%v)", open, err)
	}

	// A fresh check-in recovers the monitor and resolves the incident.
	if _, err := scoped.RecordSentryCheckIn(ctx, store.SentryCheckInInput{
		MonitorSlug: "nightly-backup", CheckInID: "ci-fresh", Status: "up", OccurredAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1 AND state = 'open'`, mon.ID).Scan(&open); err != nil || open != 0 {
		t.Fatalf("open incidents after recovery = %d (%v)", open, err)
	}
	var resolved int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1 AND state = 'resolved'`, mon.ID).Scan(&resolved); err != nil || resolved != 1 {
		t.Fatalf("resolved incidents after recovery = %d (%v)", resolved, err)
	}
}
