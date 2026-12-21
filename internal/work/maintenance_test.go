package work

import (
	"context"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestMaintenanceSuppressesNotificationsWithoutSuppressingState(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	monitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5, Status: "up"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "Ops", Kind: "webhook", Target: "https://notifications.example.com/hook", Events: []string{"down"}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	window, err := st.UpsertImportedMaintenanceWindow(ctx, store.MaintenanceWindow{
		Title: "Imported maintenance", MonitorID: &monitor.ID,
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour),
		Source: "uptime-kuma", SourceID: "1", Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertMaintenanceWindowMonitorLink(ctx, store.MaintenanceWindowMonitorLink{
		WindowID: window.ID, MonitorID: monitor.ID, Source: "uptime-kuma", SourceID: "1:monitor:1",
	}); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	if err := deps.recordMonitorOutcome(ctx, monitor, check.Outcome{Status: "down", Error: "boom"}); err != nil {
		t.Fatal(err)
	}
	updated, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "down" {
		t.Fatalf("maintenance changed check state handling: status = %s, want down", updated.Status)
	}
	var incidents, notifications int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1`, monitor.ID).Scan(&incidents); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if incidents != 1 || notifications != 0 {
		t.Fatalf("during maintenance incidents/notifications = %d/%d, want 1/0", incidents, notifications)
	}

	if err := st.DeleteMaintenanceWindow(ctx, window.ID); err != nil {
		t.Fatal(err)
	}
	if err := deps.transitionIncident(ctx, updated, check.Outcome{Status: "up"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if notifications != 1 {
		t.Fatalf("recovery notification count after maintenance = %d, want 1", notifications)
	}
}
