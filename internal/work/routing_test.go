package work

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestNotificationRoutingRules(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	deps := Deps{Store: st}

	domain, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", []string{"prod"})
	if err != nil {
		t.Fatal(err)
	}
	monitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://example.com", DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "first", Kind: "webhook", Target: "https://first.example.com", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "second", Kind: "webhook", Target: "https://second.example.com", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	target, err := deps.monitorNotificationTarget(ctx, monitor)
	if err != nil {
		t.Fatal(err)
	}
	if target.MonitorID != monitor.ID || target.DomainID != domain.ID || len(target.Tags) != 1 || target.Tags[0] != "prod" {
		t.Fatalf("monitor target = %+v", target)
	}
	payload := json.RawMessage(`{}`)
	queue := func() {
		t.Helper()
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
		a, b := 0, 0
		if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, first.ID).Scan(&a); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, second.ID).Scan(&b); err != nil {
			t.Fatal(err)
		}
		return a, b
	}

	queue()
	if a, b := counts(); a != 1 || b != 1 {
		t.Fatalf("without rules counts = %d/%d, want broadcast 1/1", a, b)
	}
	clear()

	if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{Name: "other monitor", Event: "down", MatchType: "monitor", MatchValue: "mon_missing", ChannelID: first.ID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	queue()
	if a, b := counts(); a != 1 || b != 1 {
		t.Fatalf("nonmatching rule counts = %d/%d, want fallback broadcast 1/1", a, b)
	}
	clear()

	rule, err := st.CreateNotificationRule(ctx, store.NotificationRule{Name: "site down", Event: "down", MatchType: "monitor", MatchValue: monitor.ID, ChannelID: first.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	queue()
	if a, b := counts(); a != 1 || b != 0 {
		t.Fatalf("monitor rule counts = %d/%d, want 1/0", a, b)
	}
	clear()

	rule.MatchType = "tag"
	rule.MatchValue = "prod"
	rule.ChannelID = second.ID
	if err := st.UpdateNotificationRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	queue()
	if a, b := counts(); a != 0 || b != 1 {
		t.Fatalf("inherited tag rule counts = %d/%d, want 0/1", a, b)
	}
}
