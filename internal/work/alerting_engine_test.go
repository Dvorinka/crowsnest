package work

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func alertingTestChannel(t *testing.T, st *store.Store, name string) store.NotificationChannel {
	t.Helper()
	ch, err := st.CreateNotificationChannel(context.Background(), store.NotificationChannel{
		Name: name, Kind: "webhook", Target: "https://" + strings.ToLower(name) + ".example.test/hook",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func alertNotificationCount(t *testing.T, ctx context.Context, st *store.Store, channelID string) int {
	t.Helper()
	var count int
	if err := st.DB().QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, channelID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func alertRowCounts(t *testing.T, ctx context.Context, st *store.Store, ruleID string) (firing, resolved int) {
	t.Helper()
	if err := st.DB().QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state = 'firing'), count(*) FILTER (WHERE state = 'resolved')
		FROM alerts WHERE rule_id = $1`, ruleID).Scan(&firing, &resolved); err != nil {
		t.Fatal(err)
	}
	return firing, resolved
}

func seedErrorEvent(t *testing.T, ctx context.Context, st *store.Store, issueID, eventID string, at time.Time) {
	t.Helper()
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO issues (id, project_id, group_key, title, level, status)
		VALUES ($1, 'proj_default', $2, 'Boom', 'error', 'unresolved')`, issueID, issueID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO error_events (id, project_id, issue_id, event_id, received_at, occurred_at)
		VALUES ($1, 'proj_default', $2, $1, $3, $3)`, eventID, issueID, at.UTC()); err != nil {
		t.Fatal(err)
	}
}

func TestAlertingEngineStateAlertsAndNotificationRouting(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	queue := jobs.NewQueue(db)
	deps := Deps{Store: st, Queue: queue, PublicURL: "https://watch.example.test"}

	chA := alertingTestChannel(t, st, "Routing A")
	chB := alertingTestChannel(t, st, "Explicit B")
	chC := alertingTestChannel(t, st, "Silenced C")
	if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{
		Name: "All to A", Event: "down", MatchType: "all", ChannelID: chA.ID, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	monitor, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Down check", Type: "http", Target: "https://down.example.test",
		IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().UTC().Truncate(time.Second)
	if _, err := db.Exec(ctx, `
		INSERT INTO check_results (monitor_id, status, created_at, project_id)
		VALUES ($1, 'down', $2, 'proj_default')`, monitor.ID, t0); err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Down check storm", Kind: "uptime", Threshold: 0, ForSeconds: 120, WindowSeconds: 300,
		Severity: "warning", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rule.Severity != "warn" || rule.State != "inactive" {
		t.Fatalf("created rule = %+v", rule)
	}

	// First match enters pending without alert rows or notifications.
	rule, err = EvaluateAlertRule(ctx, deps, rule, t0)
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "pending" || rule.PendingSince == nil || !rule.PendingSince.Equal(t0) {
		t.Fatalf("first eval state = %+v", rule)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 0 || r != 0 {
		t.Fatalf("pending alerts = %d firing %d resolved", f, r)
	}
	if n := alertNotificationCount(t, ctx, st, chA.ID); n != 0 {
		t.Fatalf("pending notifications = %d", n)
	}

	// Still pending before for_seconds.
	rule, err = EvaluateAlertRule(ctx, deps, rule, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "pending" {
		t.Fatalf("state before for = %+v", rule)
	}

	// Fires after for_seconds, creates one active alert row and one routed notification.
	rule, err = EvaluateAlertRule(ctx, deps, rule, t0.Add(120*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "firing" || rule.FiringSince == nil {
		t.Fatalf("firing state = %+v", rule)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 1 || r != 0 {
		t.Fatalf("firing alerts = %d firing %d resolved", f, r)
	}
	subjectsA := notificationSubjects(t, ctx, db, chA.ID)
	if len(subjectsA) != 1 || !strings.Contains(subjectsA[0], "[warn] Down check storm firing") {
		t.Fatalf("channel A firing subjects = %v", subjectsA)
	}
	if n := alertNotificationCount(t, ctx, st, chB.ID); n != 0 {
		t.Fatalf("routing rule leaked to channel B: %d", n)
	}
	var body string
	if err := db.QueryRow(ctx, `SELECT body FROM notifications WHERE channel_id = $1 ORDER BY id DESC LIMIT 1`, chA.ID).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "firing") || strings.Contains(body, "\u2014") {
		t.Fatalf("notification body = %q", body)
	}

	// Re-evaluating while firing keeps one alert row and does not re-notify.
	rule, err = EvaluateAlertRule(ctx, deps, rule, t0.Add(180*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 1 || r != 0 {
		t.Fatalf("steady firing alerts = %d firing %d resolved", f, r)
	}
	if got := alertNotificationCount(t, ctx, st, chA.ID); got != 1 {
		t.Fatalf("steady firing notifications = %d", got)
	}

	// Clearing the condition resolves the alert row and sends one resolved notification.
	rule, err = EvaluateAlertRule(ctx, deps, rule, t0.Add(1000*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "inactive" || rule.PendingSince != nil || rule.FiringSince != nil {
		t.Fatalf("resolved state = %+v", rule)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 0 || r != 1 {
		t.Fatalf("resolved alerts = %d firing %d resolved", f, r)
	}
	var resolvedAt *time.Time
	if err := db.QueryRow(ctx, `SELECT resolved_at FROM alerts WHERE rule_id = $1`, rule.ID).Scan(&resolvedAt); err != nil || resolvedAt == nil {
		t.Fatalf("resolved_at = %v err=%v", resolvedAt, err)
	}
	subjectsA = notificationSubjects(t, ctx, db, chA.ID)
	if len(subjectsA) != 2 || !strings.Contains(subjectsA[1], "[warn] Down check storm resolved") {
		t.Fatalf("channel A subjects after resolve = %v", subjectsA)
	}

	// Explicit rule.ChannelID overrides routing rules.
	seedErrorEvent(t, ctx, st, "iss_explicit", "evt_explicit", t0)
	explicitRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Explicit channel", Kind: "errors", Threshold: 0, WindowSeconds: 300,
		Severity: "critical", Enabled: true, ChannelID: &chB.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	beforeA := alertNotificationCount(t, ctx, st, chA.ID)
	explicitRule, err = EvaluateAlertRule(ctx, deps, explicitRule, t0)
	if err != nil {
		t.Fatal(err)
	}
	if explicitRule.State != "firing" {
		t.Fatalf("explicit rule state = %+v", explicitRule)
	}
	if got := alertNotificationCount(t, ctx, st, chB.ID); got != 1 {
		t.Fatalf("explicit channel got %d notifications, want 1", got)
	}
	if got := alertNotificationCount(t, ctx, st, chA.ID); got != beforeA {
		t.Fatalf("explicit channel leaked through routing rule: A %d -> %d", beforeA, got)
	}
	if subjects := notificationSubjects(t, ctx, db, chB.ID); len(subjects) != 1 || !strings.Contains(subjects[0], "[critical] Explicit channel firing") {
		t.Fatalf("explicit subjects = %v", subjects)
	}

	// Active maintenance suppresses delivery of both firing and resolved while
	// state and alert rows still change.
	seedErrorEvent(t, ctx, st, "iss_maint", "evt_maint", t0)
	maintWindow, err := st.CreateMaintenanceWindow(ctx, store.MaintenanceWindow{
		Title: "Deploy freeze", StartsAt: t0.Add(-time.Minute), EndsAt: t0.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	maintRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Maintenance rule", Kind: "errors", Threshold: 0, WindowSeconds: 300,
		Severity: "warn", Enabled: true, ChannelID: &chB.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	beforeB := alertNotificationCount(t, ctx, st, chB.ID)
	maintRule, err = EvaluateAlertRule(ctx, deps, maintRule, t0)
	if err != nil {
		t.Fatal(err)
	}
	if maintRule.State != "firing" {
		t.Fatalf("maintenance suppressed state: %+v", maintRule)
	}
	if f, _ := alertRowCounts(t, ctx, st, maintRule.ID); f != 1 {
		t.Fatalf("maintenance suppressed alert row: firing=%d", f)
	}
	maintRule, err = EvaluateAlertRule(ctx, deps, maintRule, t0.Add(1000*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if maintRule.State != "inactive" {
		t.Fatalf("maintenance resolve state = %+v", maintRule)
	}
	if f, r := alertRowCounts(t, ctx, st, maintRule.ID); f != 0 || r != 1 {
		t.Fatalf("maintenance resolved rows = %d firing %d resolved", f, r)
	}
	if got := alertNotificationCount(t, ctx, st, chB.ID); got != beforeB {
		t.Fatalf("maintenance delivered notifications: %d -> %d", beforeB, got)
	}
	if err := st.DeleteMaintenanceWindow(ctx, maintWindow.ID); err != nil {
		t.Fatal(err)
	}

	// Active silence suppresses firing delivery but never state, and expiry
	// restores delivery for the later resolve transition.
	seedErrorEvent(t, ctx, st, "iss_silence", "evt_silence", t0)
	silenceRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Silenced rule", Kind: "errors", Threshold: 0, WindowSeconds: 300,
		Severity: "warn", Enabled: true, ChannelID: &chC.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	sil, err := st.CreateAlertSilence(ctx, store.AlertSilence{
		Name: "Mute silenced rule", Matchers: map[string]string{"rule": silenceRule.ID},
		StartsAt: t0.Add(-time.Minute), EndsAt: t0.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	silenceRule, err = EvaluateAlertRule(ctx, deps, silenceRule, t0)
	if err != nil {
		t.Fatal(err)
	}
	if silenceRule.State != "firing" {
		t.Fatalf("silence suppressed state: %+v", silenceRule)
	}
	if f, _ := alertRowCounts(t, ctx, st, silenceRule.ID); f != 1 {
		t.Fatalf("silence suppressed alert row: firing=%d", f)
	}
	if got := alertNotificationCount(t, ctx, st, chC.ID); got != 0 {
		t.Fatalf("silenced firing notifications = %d, want 0", got)
	}
	if err := st.ExpireAlertSilence(ctx, sil.ID); err != nil {
		t.Fatal(err)
	}
	silenceRule, err = EvaluateAlertRule(ctx, deps, silenceRule, t0.Add(1000*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if silenceRule.State != "inactive" {
		t.Fatalf("silence resolve state = %+v", silenceRule)
	}
	subjectsC := notificationSubjects(t, ctx, db, chC.ID)
	if len(subjectsC) != 1 || !strings.Contains(subjectsC[0], "Silenced rule resolved") {
		t.Fatalf("resolved after silence expiry subjects = %v", subjectsC)
	}

	// Worker handler evaluates enabled rules for its workspace.
	workerRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Worker evaluated", Kind: "errors", Threshold: 0, WindowSeconds: 300,
		Severity: "info", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	handlers := Handlers(Deps{Store: st, Queue: queue, PublicURL: "https://watch.example.test"})
	if err := handlers["alerting.evaluate"](ctx, jobs.Job{
		WorkspaceID: store.DefaultWorkspaceID,
		Payload:     []byte(`{"workspace_id":"ws_default"}`),
	}); err != nil {
		t.Fatalf("alerting.evaluate handler: %v", err)
	}
	updated, err := st.AlertRuleByID(ctx, workerRule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.State != "firing" {
		t.Fatalf("worker evaluated rule state = %q, want firing", updated.State)
	}
}

func TestAlertingEnginePromQLFiresAndResolves(t *testing.T) {
	ctx, _, st, ms, queue := metricRuleFixture(t)
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "PromQL channel", Kind: "webhook", Target: "https://promql.example.test/hook",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Queue high", Kind: "promql", Expr: "queue_depth > 50", Threshold: 0,
		ForSeconds: 0, WindowSeconds: 300, Severity: "critical", Enabled: true, ChannelID: &channel.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rule.Condition != ">" {
		t.Fatalf("default promql condition = %q", rule.Condition)
	}

	now := time.Now().UTC().Truncate(time.Second)
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 100, now)

	preview, err := PreviewAlertRule(ctx, Deps{Store: st, Metrics: ms}, rule.ProjectID, rule)
	if err != nil {
		t.Fatalf("preview promql: %v", err)
	}
	if len(preview.Points) < 48 || preview.WindowsChecked != len(preview.Points) {
		t.Fatalf("preview shape points=%d checked=%d", len(preview.Points), preview.WindowsChecked)
	}
	still, err := st.AlertRuleByID(ctx, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if still.State != "inactive" {
		t.Fatalf("preview mutated rule state to %q", still.State)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 0 || r != 0 {
		t.Fatalf("preview mutated alerts: firing=%d resolved=%d", f, r)
	}

	deps := Deps{Store: st, Queue: queue, Metrics: ms, PublicURL: "https://watch.example.test"}
	rule, err = EvaluateAlertRule(ctx, deps, rule, now)
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "firing" || rule.LastValue == nil || *rule.LastValue != 100 {
		t.Fatalf("promql firing rule = %+v", rule)
	}
	if f, _ := alertRowCounts(t, ctx, st, rule.ID); f != 1 {
		t.Fatalf("promql firing alert rows = %d", f)
	}
	subjects := notificationSubjects(t, ctx, st.DB(), channel.ID)
	if len(subjects) != 1 || !strings.Contains(subjects[0], "[critical] Queue high firing") {
		t.Fatalf("promql firing subjects = %v", subjects)
	}

	later := now.Add(time.Minute)
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 10, later)
	rule, err = EvaluateAlertRule(ctx, deps, rule, later)
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "inactive" {
		t.Fatalf("promql resolved state = %+v", rule)
	}
	if f, r := alertRowCounts(t, ctx, st, rule.ID); f != 0 || r != 1 {
		t.Fatalf("promql resolved alerts = firing %d resolved %d", f, r)
	}
	subjects = notificationSubjects(t, ctx, st.DB(), channel.ID)
	if len(subjects) != 2 || !strings.Contains(subjects[1], "[critical] Queue high resolved") {
		t.Fatalf("promql subjects after resolve = %v", subjects)
	}
}

func seedProductEventForRule(t *testing.T, ctx context.Context, st *store.Store, name string, at time.Time, props string) {
	t.Helper()
	if props == "" {
		props = "{}"
	}
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO app_events (dedupe_scope, ts, name, distinct_id, props, source, project_id)
		VALUES ('rule-test', $1, $2, 'user-1', $3::jsonb, 'posthog', $4)`,
		at.UTC(), name, props, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
}

func TestAlertingEngineProductConversionAndVitalsRules(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	deps := Deps{Store: st}
	now := time.Now().UTC().Truncate(time.Second)
	prevAt := now.Add(-9 * time.Minute)
	curAt := now.Add(-2 * time.Minute)

	for i := 0; i < 20; i++ {
		seedProductEventForRule(t, ctx, st, "checkout_completed", prevAt, `{"step":"prev"}`)
		seedProductEventForRule(t, ctx, st, "$web_vitals", prevAt, `{"metric":"lcp","value":1000}`)
	}
	for i := 0; i < 2; i++ {
		seedProductEventForRule(t, ctx, st, "checkout_completed", curAt, `{"step":"cur"}`)
	}
	for i := 0; i < 20; i++ {
		seedProductEventForRule(t, ctx, st, "$web_vitals", curAt, `{"metric":"lcp","value":1500}`)
	}

	conversionRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Conversion drops", Kind: "product", Condition: "conversion_drop",
		Expr: "checkout_completed", Threshold: 50, WindowSeconds: 300, Severity: "warn", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	conversionRule, err = EvaluateAlertRule(ctx, deps, conversionRule, now)
	if err != nil {
		t.Fatal(err)
	}
	if conversionRule.State != "firing" || conversionRule.LastValue == nil || *conversionRule.LastValue < 89 {
		t.Fatalf("conversion rule = %+v", conversionRule)
	}
	if f, _ := alertRowCounts(t, ctx, st, conversionRule.ID); f != 1 {
		t.Fatalf("conversion alert rows firing=%d", f)
	}

	vitalsRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "LCP regression", Kind: "product", Condition: "vitals_regression",
		Threshold: 20, WindowSeconds: 300, Severity: "critical", Enabled: true,
		Labels: map[string]any{"metric": "lcp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	vitalsRule, err = EvaluateAlertRule(ctx, deps, vitalsRule, now)
	if err != nil {
		t.Fatal(err)
	}
	if vitalsRule.State != "firing" || vitalsRule.LastValue == nil || *vitalsRule.LastValue < 49 || *vitalsRule.LastValue > 51 {
		t.Fatalf("vitals rule = %+v", vitalsRule)
	}

	// A previous window below min_samples must stay quiet even with a 100% drop.
	lowRule, err := st.CreateAlertRule(ctx, store.AlertRule{
		Name: "Low traffic conversion", Kind: "product", Condition: "conversion_drop",
		Expr: "signup_completed", Threshold: 10, WindowSeconds: 300, Severity: "warn", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		seedProductEventForRule(t, ctx, st, "signup_completed", prevAt, `{}`)
	}
	lowRule, err = EvaluateAlertRule(ctx, deps, lowRule, now)
	if err != nil {
		t.Fatal(err)
	}
	if lowRule.State == "firing" || (lowRule.LastValue != nil && *lowRule.LastValue != 0) {
		t.Fatalf("low-sample conversion rule fired: %+v", lowRule)
	}
}
