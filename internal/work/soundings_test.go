package work

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func metricRuleFixture(t *testing.T) (context.Context, *pgxpool.Pool, *store.Store, *metrics.Store, *jobs.Queue) {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)
	t.Cleanup(func() { db.Close() })
	st := store.New(db)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatalf("open metrics store: %v", err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	return ctx, db, st, ms, jobs.NewQueue(db)
}

func writeRuleSample(t *testing.T, ctx context.Context, ms *metrics.Store, name string, labels map[string]string, value float64, at time.Time) {
	t.Helper()
	ls := []metrics.Label{{Name: "__name__", Value: name}}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ls = append(ls, metrics.Label{Name: k, Value: labels[k]})
	}
	res, err := ms.WriteSamples(ctx, store.DefaultProjectID, []metrics.Sample{{Labels: ls, TimestampMS: at.UnixMilli(), Value: value}}, nil)
	if err != nil || res.Accepted != 1 {
		t.Fatalf("write sample %s=%v: accepted=%d err=%v", name, value, res.Accepted, err)
	}
}

func notificationSubjects(t *testing.T, ctx context.Context, db *pgxpool.Pool, channelID string) []string {
	t.Helper()
	rows, err := db.Query(ctx, `SELECT subject FROM notifications WHERE channel_id = $1 ORDER BY id`, channelID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var subject string
		if err := rows.Scan(&subject); err != nil {
			t.Fatal(err)
		}
		out = append(out, subject)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMetricAlertRuleRoutesFiresAndResolves(t *testing.T) {
	ctx, db, st, ms, queue := metricRuleFixture(t)
	channelA, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "A", Kind: "webhook", Target: "https://a.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	channelB, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "B", Kind: "webhook", Target: "https://b.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{Name: "route to A", Event: "down", MatchType: "all", ChannelID: channelA.ID, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateMetricAlertRule(ctx, store.MetricAlertRule{Name: "Queue high", Expr: "queue_depth > 50", ForSeconds: 0, Severity: "critical", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule.WorkspaceID = store.DefaultWorkspaceID

	now := time.Now().UTC().Truncate(time.Second)
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 100, now)
	updated, err := EvaluateMetricRule(ctx, st, queue, ms, "https://watch.example.test", rule, now)
	if err != nil {
		t.Fatalf("evaluate firing: %v", err)
	}
	if updated.State != "firing" {
		t.Fatalf("rule state after firing = %q, want firing", updated.State)
	}
	subjectsA := notificationSubjects(t, ctx, db, channelA.ID)
	subjectsB := notificationSubjects(t, ctx, db, channelB.ID)
	if len(subjectsA) != 1 || !strings.Contains(strings.ToLower(subjectsA[0]), "firing") {
		t.Fatalf("channel A notifications = %v, want one firing", subjectsA)
	}
	if len(subjectsB) != 0 {
		t.Fatalf("routing rule leaked firing to channel B: %v", subjectsB)
	}

	later := now.Add(time.Minute)
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 10, later)
	rule = updated
	rule.WorkspaceID = store.DefaultWorkspaceID
	updated, err = EvaluateMetricRule(ctx, st, queue, ms, "https://watch.example.test", rule, later)
	if err != nil {
		t.Fatalf("evaluate resolved: %v", err)
	}
	if updated.State != "inactive" {
		t.Fatalf("rule state after resolving = %q, want inactive", updated.State)
	}
	subjectsA = notificationSubjects(t, ctx, db, channelA.ID)
	if len(subjectsA) != 2 || !strings.Contains(strings.ToLower(subjectsA[1]), "resolved") {
		t.Fatalf("channel A notifications after resolving = %v, want firing then resolved", subjectsA)
	}
	if subjectsB := notificationSubjects(t, ctx, db, channelB.ID); len(subjectsB) != 0 {
		t.Fatalf("routing rule leaked resolved to channel B: %v", subjectsB)
	}
}

func TestMetricAlertRuleTracksEachSeriesSeparately(t *testing.T) {
	ctx, db, st, ms, queue := metricRuleFixture(t)
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "A", Kind: "webhook", Target: "https://a.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateMetricAlertRule(ctx, store.MetricAlertRule{Name: "Disk low", Expr: "disk_ratio > 0.5", ForSeconds: 0, Severity: "warning", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule.WorkspaceID = store.DefaultWorkspaceID

	now := time.Now().UTC().Truncate(time.Second)
	writeRuleSample(t, ctx, ms, "disk_ratio", map[string]string{"mount": "/"}, 0.9, now)
	writeRuleSample(t, ctx, ms, "disk_ratio", map[string]string{"mount": "/data"}, 0.8, now)
	updated, err := EvaluateMetricRule(ctx, st, queue, ms, "", rule, now)
	if err != nil {
		t.Fatalf("evaluate two series: %v", err)
	}
	if updated.State != "firing" {
		t.Fatalf("rule state with two firing series = %q, want firing", updated.State)
	}
	var totalSeries, firingSeries int
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE state = 'firing') FROM metric_alert_series WHERE rule_id = $1`, rule.ID).Scan(&totalSeries, &firingSeries); err != nil {
		t.Fatalf("read series state: %v", err)
	}
	if totalSeries != 2 || firingSeries != 2 {
		t.Fatalf("series state = total %d firing %d, want 2/2", totalSeries, firingSeries)
	}
	if got := notificationSubjects(t, ctx, db, channel.ID); len(got) != 2 {
		t.Fatalf("notifications for two firing series = %d (%v), want 2", len(got), got)
	}

	// Resolve only the first series; the rule must stay firing and notify just that series.
	later := now.Add(time.Minute)
	writeRuleSample(t, ctx, ms, "disk_ratio", map[string]string{"mount": "/"}, 0.1, later)
	rule = updated
	rule.WorkspaceID = store.DefaultWorkspaceID
	updated, err = EvaluateMetricRule(ctx, st, queue, ms, "", rule, later)
	if err != nil {
		t.Fatalf("evaluate one resolved series: %v", err)
	}
	if updated.State != "firing" {
		t.Fatalf("rule state with one firing series left = %q, want firing", updated.State)
	}
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE state = 'firing') FROM metric_alert_series WHERE rule_id = $1`, rule.ID).Scan(&totalSeries, &firingSeries); err != nil {
		t.Fatal(err)
	}
	if totalSeries != 2 || firingSeries != 1 {
		t.Fatalf("series state after one resolve = total %d firing %d, want 2/1", totalSeries, firingSeries)
	}
	subjects := notificationSubjects(t, ctx, db, channel.ID)
	if len(subjects) != 3 || !strings.Contains(strings.ToLower(subjects[2]), "resolved") {
		t.Fatalf("notifications after one series resolved = %v, want third resolved", subjects)
	}

	// Resolve the remaining series; the rule becomes inactive and sends the final resolution.
	final := now.Add(2 * time.Minute)
	writeRuleSample(t, ctx, ms, "disk_ratio", map[string]string{"mount": "/data"}, 0.2, final)
	rule = updated
	rule.WorkspaceID = store.DefaultWorkspaceID
	updated, err = EvaluateMetricRule(ctx, st, queue, ms, "", rule, final)
	if err != nil {
		t.Fatalf("evaluate final resolve: %v", err)
	}
	if updated.State != "inactive" {
		t.Fatalf("rule state after all series resolved = %q, want inactive", updated.State)
	}
	subjects = notificationSubjects(t, ctx, db, channel.ID)
	if len(subjects) != 4 || !strings.Contains(strings.ToLower(subjects[3]), "resolved") {
		t.Fatalf("notifications after final resolve = %v, want fourth resolved", subjects)
	}
}

func TestMetricAlertRuleMaintenanceSuppressesNotifications(t *testing.T) {
	ctx, db, st, ms, queue := metricRuleFixture(t)
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "A", Kind: "webhook", Target: "https://a.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateMetricAlertRule(ctx, store.MetricAlertRule{Name: "Queue high", Expr: "queue_depth > 50", ForSeconds: 0, Severity: "critical", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule.WorkspaceID = store.DefaultWorkspaceID
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := st.CreateMaintenanceWindow(ctx, store.MaintenanceWindow{
		Title: "Project maintenance", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("create project maintenance window: %v", err)
	}
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 100, now)
	updated, err := EvaluateMetricRule(ctx, st, queue, ms, "", rule, now)
	if err != nil {
		t.Fatalf("evaluate during maintenance: %v", err)
	}
	if updated.State != "firing" {
		t.Fatalf("maintenance suppressed rule state: state = %q, want firing", updated.State)
	}
	if got := notificationSubjects(t, ctx, db, channel.ID); len(got) != 0 {
		t.Fatalf("maintenance queued notifications: %v", got)
	}
}

func TestMetricAlertRuleReturnsNotificationQueueError(t *testing.T) {
	ctx, db, st, ms, queue := metricRuleFixture(t)
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "A", Kind: "webhook", Target: "https://a.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateMetricAlertRule(ctx, store.MetricAlertRule{
		Name: "Queue high", Expr: "queue_depth > 50", ForSeconds: 0, Severity: "critical",
		ChannelID: &channel.ID, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rule.WorkspaceID = store.DefaultWorkspaceID
	now := time.Now().UTC().Truncate(time.Second)
	writeRuleSample(t, ctx, ms, "queue_depth", map[string]string{"job": "api"}, 100, now)

	if _, err := db.Exec(ctx, `ALTER TABLE notifications RENAME TO notifications_offline`); err != nil {
		t.Fatalf("simulate notification queue failure: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), `ALTER TABLE notifications_offline RENAME TO notifications`)
	})
	updated, err := EvaluateMetricRule(ctx, st, queue, ms, "", rule, now)
	if err == nil {
		t.Fatal("EvaluateMetricRule discarded the notification queue error")
	}
	if updated.State != "firing" {
		t.Fatalf("state after queue failure = %q, want firing persisted", updated.State)
	}
	if !strings.Contains(err.Error(), "notifications_offline") && !strings.Contains(err.Error(), "notifications") {
		t.Fatalf("unexpected queue error: %v", err)
	}
}
