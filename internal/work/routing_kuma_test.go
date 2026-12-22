package work

import (
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestImportedKumaNotificationRoutingOverride(t *testing.T) {
	db := testdb.New(t)
	st := store.New(db)
	ctx := t.Context()
	kumaMonitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Kuma site", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5, Source: "uptime-kuma", SourceID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	emptyKumaMonitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Kuma empty", Type: "http", Target: "https://empty.example.com", IntervalSeconds: 60, TimeoutSeconds: 5, Source: "uptime-kuma", SourceID: "2"})
	if err != nil {
		t.Fatal(err)
	}
	regularMonitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Regular", Type: "http", Target: "https://regular.example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	importedChannel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "imported", Kind: "webhook", Target: "https://imported.example.com", Events: []string{"down"}, Enabled: true, Source: "uptime-kuma", SourceID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	regularChannel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "regular", Kind: "webhook", Target: "https://regular.example.com/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertMonitorNotificationLink(ctx, store.MonitorNotificationLink{MonitorID: kumaMonitor.ID, ChannelID: importedChannel.ID, Source: "uptime-kuma", SourceID: "1"}); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	payload := json.RawMessage(`{}`)
	queue := func(monitor store.Monitor) {
		t.Helper()
		target, err := deps.monitorNotificationTarget(ctx, monitor)
		if err != nil {
			t.Fatal(err)
		}
		if err := deps.queueEventNotifications(ctx, "down", "down", "body", payload, target); err != nil {
			t.Fatal(err)
		}
	}
	clear := func() {
		t.Helper()
		if _, err := db.Exec(ctx, `DELETE FROM notifications`); err != nil {
			t.Fatal(err)
		}
	}
	counts := func() (int, int) {
		t.Helper()
		var importedCount, regularCount int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, importedChannel.ID).Scan(&importedCount); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, regularChannel.ID).Scan(&regularCount); err != nil {
			t.Fatal(err)
		}
		return importedCount, regularCount
	}

	// Before the import marker, the existing fallback behavior is unchanged.
	queue(kumaMonitor)
	if a, b := counts(); a != 1 || b != 1 {
		t.Fatalf("pre-import routing counts = %d/%d, want fallback 1/1", a, b)
	}
	clear()
	if err := st.MarkNotificationRoutingImported(ctx, "uptime-kuma"); err != nil {
		t.Fatal(err)
	}

	queue(kumaMonitor)
	if a, b := counts(); a != 1 || b != 0 {
		t.Fatalf("imported association routing counts = %d/%d, want 1/0", a, b)
	}
	clear()
	queue(regularMonitor)
	if a, b := counts(); a != 1 || b != 1 {
		t.Fatalf("ordinary monitor routing changed: %d/%d", a, b)
	}
	clear()
	queue(emptyKumaMonitor)
	if a, b := counts(); a != 0 || b != 0 {
		t.Fatalf("empty imported association set routed notifications: %d/%d", a, b)
	}
	var jobs int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'notify.drain'`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 {
		t.Fatalf("routing test queued %d delivery jobs without a queue", jobs)
	}
}

func TestImportedKumaRoutingMarkerIsProjectScoped(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	if _, err := db.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_a', 'ws_default', 'Proj A', 'proj-a'), ('proj_b', 'ws_default', 'Proj B', 'proj-b');
	`); err != nil {
		t.Fatal(err)
	}
	stA := store.New(db).ForProject("proj_a").ForWorkspace(store.DefaultWorkspaceID)
	stB := store.New(db).ForProject("proj_b").ForWorkspace(store.DefaultWorkspaceID)
	ctxA := store.WithProject(store.WithWorkspace(ctx, store.DefaultWorkspaceID), "proj_a")
	ctxB := store.WithProject(store.WithWorkspace(ctx, store.DefaultWorkspaceID), "proj_b")

	monA, err := stA.CreateMonitor(ctxA, store.Monitor{Name: "A Kuma", Type: "http", Target: "https://a.example", IntervalSeconds: 60, TimeoutSeconds: 5, Source: "uptime-kuma", SourceID: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	monB, err := stB.CreateMonitor(ctxB, store.Monitor{Name: "B Kuma", Type: "http", Target: "https://b.example", IntervalSeconds: 60, TimeoutSeconds: 5, Source: "uptime-kuma", SourceID: "b1"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := stA.CreateNotificationChannel(ctxA, store.NotificationChannel{Name: "Shared", Kind: "webhook", Target: "https://hook.example", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := stA.MarkNotificationRoutingImported(ctxA, "uptime-kuma"); err != nil {
		t.Fatal(err)
	}
	// A has the marker with zero links -> suppressed.
	if err := (Deps{Store: stA}).queueEventNotifications(ctxA, "down", "down", "body", json.RawMessage(`{}`), notificationTarget{MonitorID: monA.ID}); err != nil {
		t.Fatal(err)
	}
	// B has no marker -> falls back to workspace channel.
	if err := (Deps{Store: stB}).queueEventNotifications(ctxB, "down", "down", "body", json.RawMessage(`{}`), notificationTarget{MonitorID: monB.ID}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("notifications = %d err=%v, want 1 (only project B fallback)", count, err)
	}
}
