package work

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
	"github.com/Dvorinka/crowsnest/internal/track"
)

func TestAlertingGoldenRulesAndSilenceSuppression(t *testing.T) {
	ctx := store.WithProject(store.WithWorkspace(context.Background(), store.DefaultWorkspaceID), store.DefaultProjectID)
	pool := testdb.New(t)
	st := store.New(pool).ForProject(store.DefaultProjectID)
	d := Deps{Store: st}

	// 1. Domain two-observation confirmation rule.
	dom, err := st.CreateDomain(ctx, "golden.example.test", "golden.example.test", "example.test", "tok_golden", []string{"edge"})
	if err != nil {
		t.Fatal(err)
	}
	v1 := json.RawMessage(`{"records":["1.1.1.1"]}`)
	v2 := json.RawMessage(`{"records":["2.2.2.2"]}`)
	if _, changed, err := track.ConfirmSnapshot(ctx, st, dom.ID, "dns", v1); err != nil || changed {
		t.Fatalf("first observation must establish baseline without change: changed=%v err=%v", changed, err)
	}
	if _, changed, err := track.ConfirmSnapshot(ctx, st, dom.ID, "dns", v2); err != nil || changed {
		t.Fatalf("single new observation must NOT confirm change: changed=%v err=%v", changed, err)
	}
	if _, changed, err := track.ConfirmSnapshot(ctx, st, dom.ID, "dns", v2); err != nil || !changed {
		t.Fatalf("two matching observations must confirm change: changed=%v err=%v", changed, err)
	}

	// 2. Notification routing + active silence suppression (delivery suppressed, state untouched).
	ch, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name:    "Golden Webhook",
		Kind:    "webhook",
		Target:  "https://hooks.example.test/golden",
		Events:  []string{"down", "change"},
		Enabled: true,
		Config:  json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{
		Name:              "All down",
		Event:             "down",
		MatchType:         "all",
		MatchValue:        "",
		ChannelID:         ch.ID,
		Enabled:           true,
		EscalationMinutes: 10,
	}); err != nil {
		t.Fatal(err)
	}
	target := notificationTarget{MonitorID: "mon_golden", DomainID: dom.ID, Tags: []string{"edge"}}

	// Unsilenced: queues one notification.
	if err := d.queueEventNotifications(ctx, "down", "Test down", "body", json.RawMessage(`{}`), target); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 unsilenced notification, got %d", count)
	}

	// Active silence matching monitor: suppresses delivery without error.
	sil, err := st.CreateAlertSilence(ctx, store.AlertSilence{
		Name:     "Deploy window silence",
		Matchers: map[string]string{"monitor": "mon_golden"},
		StartsAt: time.Now().UTC().Add(-time.Minute),
		EndsAt:   time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.queueEventNotifications(ctx, "down", "Suppressed down", "body", json.RawMessage(`{}`), target); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("silenced alert must NOT queue notification, got count=%d", count)
	}

	// Non-matching monitor still delivers during the same silence.
	other := notificationTarget{MonitorID: "mon_other"}
	if err := d.queueEventNotifications(ctx, "down", "Other down", "body", json.RawMessage(`{}`), other); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("non-matching target must still deliver, got count=%d", count)
	}

	// Expiring the silence restores delivery immediately.
	if err := st.ExpireAlertSilence(ctx, sil.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.queueEventNotifications(ctx, "down", "After expire", "body", json.RawMessage(`{}`), target); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("expired silence must resume delivery, got count=%d", count)
	}

	// 3. Escalation rule matching contract.
	rules, err := st.ListNotificationRules(ctx)
	if err != nil || len(rules) != 1 || !escalationRuleMatches(rules[0], target) {
		t.Fatalf("expected escalation rule to match target: rules=%+v err=%v", rules, err)
	}
}
