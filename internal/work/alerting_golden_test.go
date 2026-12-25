package work

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/oncall"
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

	// 2b. Silence also suppresses PromQL / query rule notifications.
	metricTarget := notificationTarget{IsMetricRule: true, MetricLabels: map[string]string{"service": "api"}}
	msil, err := st.CreateAlertSilence(ctx, store.AlertSilence{
		Name:     "API metric silence",
		Matchers: map[string]string{"service": "api"},
		StartsAt: time.Now().UTC().Add(-time.Minute),
		EndsAt:   time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.queueMetricRuleNotification(ctx, &ch.ID, "Suppressed metric", "body", json.RawMessage(`{}`), metricTarget); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("silenced metric rule must NOT queue notification, got count=%d", count)
	}
	if err := st.ExpireAlertSilence(ctx, msil.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.queueMetricRuleNotification(ctx, &ch.ID, "Metric resumed", "body", json.RawMessage(`{}`), metricTarget); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("metric rule must deliver after silence expires, got count=%d", count)
	}

	// 3. Escalation rule matching contract and acknowledgement halts escalation.
	rules, err := st.ListNotificationRules(ctx)
	if err != nil || len(rules) != 1 || !escalationRuleMatches(rules[0], target) {
		t.Fatalf("expected escalation rule to match target: rules=%+v err=%v", rules, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO monitors (id, name, type, target, interval_seconds, timeout_seconds, project_id) VALUES ('mon_ack', 'Ack Check', 'http', 'https://ack.example.test', 60, 5, 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO incidents (id, monitor_id, title, state, started_at, project_id) VALUES ('inc_ack', 'mon_ack', 'Ack Check down', 'open', now() - interval '30 minutes', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	cands, err := st.OpenIncidentsNeedingEscalation(ctx)
	if err != nil || len(cands) != 1 {
		t.Fatalf("expected 1 incident needing escalation before ack, got %d err=%v", len(cands), err)
	}
	if err := st.AcknowledgeIncident(ctx, "inc_ack", "operator"); err != nil {
		t.Fatal(err)
	}
	cands, err = st.OpenIncidentsNeedingEscalation(ctx)
	if err != nil || len(cands) != 0 {
		t.Fatalf("acknowledged incident must NOT remain escalation candidate, got %+v err=%v", cands, err)
	}

	// 4. Dependency suppression: down parent host hides downstream monitor alerts.
	if _, err := pool.Exec(ctx, `
		INSERT INTO hosts (id, project_id, entity_id, name, status)
		VALUES ('host_dep', 'proj_default', 'ent_host_host_dep', 'db-node-1', 'down');
		INSERT INTO entities (id, project_id, kind, key, name)
		VALUES
			('ent_host_host_dep', 'proj_default', 'host', 'db-node-1', 'db-node-1'),
			('ent_mon_mon_ack', 'proj_default', 'monitor', 'mon_ack', 'Ack Check');
		INSERT INTO entity_links (project_id, from_id, to_id, kind, source)
		VALUES ('proj_default', 'ent_mon_mon_ack', 'ent_host_host_dep', 'runs_on', 'manual');`); err != nil {
		t.Fatal(err)
	}
	depTarget := notificationTarget{MonitorID: "mon_ack"}
	if err := d.queueEventNotifications(ctx, "down", "Suppressed by host", "body", json.RawMessage(`{}`), depTarget); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("monitor on down host must be suppressed, got count=%d", count)
	}
	if _, err := pool.Exec(ctx, `UPDATE hosts SET status = 'up' WHERE id = 'host_dep'`); err != nil {
		t.Fatal(err)
	}
	if err := d.queueEventNotifications(ctx, "down", "Host recovered", "body", json.RawMessage(`{}`), depTarget); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 5 {
		t.Fatalf("monitor alert must resume once parent host is up, got count=%d", count)
	}

	// 5. Quiet hours deferral golden check.
	qh := json.RawMessage(`{"enabled":true,"start":"22:00","end":"07:00","timezone":"UTC"}`)
	if delay := notify.QuietDelay(qh, time.Date(2026, 6, 1, 23, 30, 0, 0, time.UTC)); delay != 7*time.Hour+30*time.Minute {
		t.Fatalf("quiet hours delay inside window = %v, want 7h30m", delay)
	}
	if delay := notify.QuietDelay(qh, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)); delay != 0 {
		t.Fatalf("quiet hours delay outside window = %v, want 0", delay)
	}

	// 6. Inbox assign_oncall routes to resolved primary on-call member instead of owner fallback.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES
			('usr_owner_oc', 'owner-oc@example.test', 'Owner', 'x', 'owner', '2026-01-01T00:00:00Z'),
			('usr_pri_oc', 'primary-oc@example.test', 'Primary OnCall', 'x', 'admin', '2026-01-02T00:00:00Z');
		INSERT INTO workspace_member (workspace_id, user_id, role)
		VALUES
			('ws_default', 'usr_owner_oc', 'owner'),
			('ws_default', 'usr_pri_oc', 'admin');`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateOnCallSchedule(ctx, "Inbox OnCall", "UTC", "", []oncall.Layer{{
		Name: "Primary", Position: 0, RotationType: "weekly",
		StartsAt: time.Now().UTC().Add(-time.Hour),
		Members:  []oncall.Member{{Name: "Primary OnCall", Email: "primary-oc@example.test"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateRoutingRule(ctx, "Route to on-call", 1, json.RawMessage(`{"channel":"api"}`), json.RawMessage(`{"type":"assign_oncall"}`), true); err != nil {
		t.Fatal(err)
	}
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", ChannelMessageID: "msg-oc-1", Subject: "Need on-call", Body: "Checkout broken",
		Email: "cust@example.test", ExternalID: "cust-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RouteInboxConversation(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	routed, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if routed.AssigneeUserID == nil || *routed.AssigneeUserID != "usr_pri_oc" {
		t.Fatalf("assign_oncall expected usr_pri_oc, got %v", routed.AssigneeUserID)
	}
}
