package errors

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

// countNotifications returns the number of queued notification rows for a channel.
func countNotifications(t *testing.T, ctx context.Context, pool *pgxpool.Pool, channelID string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, channelID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// notificationSubjects returns the subjects of queued notifications for a channel.
func notificationSubjects(t *testing.T, ctx context.Context, pool *pgxpool.Pool, channelID string) []string {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT subject FROM notifications WHERE channel_id = $1 ORDER BY id`, channelID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func setupErrorRuleTest(t *testing.T) (context.Context, *pgxpool.Pool, *store.Store, *SentrySpool) {
	t.Helper()
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	return ctx, pool, st, sp
}

func appendEvent(t *testing.T, sp *SentrySpool, projectID, workspaceID, eventID, groupKey, title string, at time.Time, release string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{
		"event_id": eventID, "timestamp": at.Unix(), "level": "error",
		"message": title, "platform": "javascript", "release": release,
		"exception":   map[string]any{"values": []map[string]any{{"type": "TypeError", "value": title}}},
		"fingerprint": []string{groupKey},
	})
	if err := sp.Append(SentryRecord{
		ProjectID: projectID, WorkspaceID: workspaceID, Kind: "event",
		EventID: eventID, ReceivedAt: at, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
}

func appendSession(t *testing.T, sp *SentrySpool, projectID, workspaceID, sid, release, status string, at time.Time) {
	t.Helper()
	payload := fmt.Sprintf(`{"sid":%q,"did":"user-1","status":%q,"started":%q,"attrs":{"release":%q,"environment":"prod"}}`,
		sid, status, at.Format(time.RFC3339), release)
	if err := sp.Append(SentryRecord{
		ProjectID: projectID, WorkspaceID: workspaceID, Kind: "session",
		ReceivedAt: at, Payload: json.RawMessage(payload),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDrainerNewIssueRuleNotifiesOncePerNewIssue(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	// Create a webhook channel subscribed to down events.
	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)
	ch, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "err-hook", Kind: "webhook", Target: "https://hooks.example.test/err",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create a new_issue error rule.
	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	rule, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "New Issue Alert", Kind: "new_issue", Enabled: true, Severity: "critical",
	})
	if err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// First event for issue A: should notify.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:a", "Issue A", now, "1.0.0")
	// Duplicate replay of the same event: must not notify again.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:a", "Issue A", now, "1.0.0")
	// Second event for the same issue A (different event ID): must not notify (not a new issue).
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "exc:a", "Issue A", now.Add(time.Minute), "1.0.0")
	// First event for issue B: should notify.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "cccccccccccccccccccccccccccccccc", "exc:b", "Issue B", now.Add(2*time.Minute), "1.0.0")

	if n, err := d.DrainAll(ctx, sp); err != nil || n != 4 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}

	count := countNotifications(t, ctx, pool, ch.ID)
	if count != 2 {
		t.Fatalf("notifications = %d, want 2 (one per new issue)", count)
	}
	subjects := notificationSubjects(t, ctx, pool, ch.ID)
	for _, s := range subjects {
		if !strings.Contains(s, "[critical]") || !strings.Contains(s, "New Issue Alert") || !strings.Contains(s, "firing") {
			t.Errorf("unexpected subject: %q", s)
		}
	}

	// Rule last_fired_at should be set.
	got, err := st.GetErrorRule(projCtx, rule.ID)
	if err != nil || got.LastFiredAt == nil {
		t.Fatalf("rule last_fired_at = %+v (%v)", got, err)
	}
}

func TestDrainerRegressionRuleNotifiesOncePerTransition(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)
	ch, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "reg-hook", Kind: "webhook", Target: "https://hooks.example.test/reg",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "Regression Alert", Kind: "regression", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// Create issue, then resolve it, then regress it.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "11111111111111111111111111111111", "exc:reg", "RegIssue", now, "1.0.0")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 1 n=%d err=%v", n, err)
	}

	// Resolve the issue via the store.
	issues, _, err := st.ListIssues(projCtx, store.IssueFilter{})
	if err != nil || len(issues) != 1 {
		t.Fatalf("issues = %+v (%v)", issues, err)
	}
	resolved := "resolved"
	if _, err := st.UpdateIssue(projCtx, issues[0].ID, store.IssueUpdate{Status: &resolved}); err != nil {
		t.Fatal(err)
	}

	// New event after resolve: transitions to regressed, should notify once.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "22222222222222222222222222222222", "exc:reg", "RegIssue", now.Add(time.Minute), "1.0.0")
	// Another event while already regressed: must not re-notify.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "33333333333333333333333333333333", "exc:reg", "RegIssue", now.Add(2*time.Minute), "1.0.0")
	// Duplicate replay of the regression event: must not re-notify.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "22222222222222222222222222222222", "exc:reg", "RegIssue", now.Add(time.Minute), "1.0.0")

	if n, err := d.DrainAll(ctx, sp); err != nil || n != 3 {
		t.Fatalf("drain 2 n=%d err=%v", n, err)
	}

	count := countNotifications(t, ctx, pool, ch.ID)
	if count != 1 {
		t.Fatalf("notifications = %d, want 1 (one per regression transition)", count)
	}
	subjects := notificationSubjects(t, ctx, pool, ch.ID)
	if !strings.Contains(subjects[0], "Regression Alert") || !strings.Contains(subjects[0], "firing") {
		t.Errorf("unexpected subject: %q", subjects[0])
	}
}

func TestDrainerFrequencyRuleTransitions(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)
	ch, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "freq-hook", Kind: "webhook", Target: "https://hooks.example.test/freq",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	rule, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "Freq Alert", Kind: "frequency", Threshold: 3, WindowMinutes: 60, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// Send 2 events: below threshold, no notification.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:f1", "F1", now, "")
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "exc:f2", "F2", now.Add(time.Second), "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 2 {
		t.Fatalf("drain 1 n=%d err=%v", n, err)
	}
	if count := countNotifications(t, ctx, pool, ch.ID); count != 0 {
		t.Fatalf("notifications after 2 events = %d, want 0", count)
	}

	// Third event: reaches threshold, fires.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "cccccccccccccccccccccccccccccccc", "exc:f3", "F3", now.Add(2*time.Second), "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 2 n=%d err=%v", n, err)
	}
	if count := countNotifications(t, ctx, pool, ch.ID); count != 1 {
		t.Fatalf("notifications after 3 events = %d, want 1 (firing)", count)
	}
	got, _ := st.GetErrorRule(projCtx, rule.ID)
	if got.State != "firing" {
		t.Fatalf("rule state = %q, want firing", got.State)
	}

	// Fourth event: still firing, no new notification.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "dddddddddddddddddddddddddddddddd", "exc:f4", "F4", now.Add(3*time.Second), "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 3 n=%d err=%v", n, err)
	}
	if count := countNotifications(t, ctx, pool, ch.ID); count != 1 {
		t.Fatalf("notifications after 4 events = %d, want 1 (still firing, no dup)", count)
	}

	// Now send events with old timestamps outside the window to drop the count.
	// We need the count within [receivedAt - window, receivedAt] to drop below 3.
	// Send an event far in the future so the window slides past the old events.
	future := now.Add(2 * time.Hour)
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "exc:f5", "F5", future, "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 4 n=%d err=%v", n, err)
	}
	// Window is [future-60min, future] = [now+60min, now+120min]. Only 1 event in window.
	// Count (1) < threshold (3), so rule resolves.
	if count := countNotifications(t, ctx, pool, ch.ID); count != 2 {
		t.Fatalf("notifications after window slide = %d, want 2 (firing + resolved)", count)
	}
	got2, _ := st.GetErrorRule(projCtx, rule.ID)
	if got2.State != "inactive" {
		t.Fatalf("rule state after resolve = %q, want inactive", got2.State)
	}
	subjects := notificationSubjects(t, ctx, pool, ch.ID)
	if !strings.Contains(subjects[0], "firing") || !strings.Contains(subjects[1], "resolved") {
		t.Errorf("subjects = %v, want [firing, resolved]", subjects)
	}
}

func TestDrainerCrashFreeRuleTransitions(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)
	ch, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "cf-hook", Kind: "webhook", Target: "https://hooks.example.test/cf",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	rule, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "CrashFree Alert", Kind: "crash_free", Threshold: 90, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// Send 9 ok sessions and 1 crashed session: crash-free = 90%, not strictly below 90.
	for i := 0; i < 9; i++ {
		appendSession(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, fmt.Sprintf("ok-%d", i), "2.0.0", "ok", now)
	}
	appendSession(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "crash-1", "2.0.0", "crashed", now)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 10 {
		t.Fatalf("drain 1 n=%d err=%v", n, err)
	}
	// 90% is not < 90%, so no firing.
	if count := countNotifications(t, ctx, pool, ch.ID); count != 0 {
		t.Fatalf("notifications at 90%% = %d, want 0", count)
	}

	// Add another crashed session: crash-free = 8/11 = 72.7% < 90%, fires.
	appendSession(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "crash-2", "2.0.0", "crashed", now.Add(time.Second))
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 2 n=%d err=%v", n, err)
	}
	if count := countNotifications(t, ctx, pool, ch.ID); count != 1 {
		t.Fatalf("notifications after drop = %d, want 1 (firing)", count)
	}
	got, _ := st.GetErrorRule(projCtx, rule.ID)
	if got.State != "firing" {
		t.Fatalf("rule state = %q, want firing", got.State)
	}

	// Another crashed session: still firing, no new notification.
	appendSession(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "crash-3", "2.0.0", "crashed", now.Add(2*time.Second))
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain 3 n=%d err=%v", n, err)
	}
	if count := countNotifications(t, ctx, pool, ch.ID); count != 1 {
		t.Fatalf("notifications after extra crash = %d, want 1 (still firing)", count)
	}

	// Add many ok sessions to push crash-free back above 90%: resolves.
	for i := 0; i < 30; i++ {
		appendSession(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, fmt.Sprintf("ok-back-%d", i), "2.0.0", "ok", now.Add(3*time.Second))
	}
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 30 {
		t.Fatalf("drain 4 n=%d err=%v", n, err)
	}
	// Total: 39 ok + 3 crashed = 42 sessions. Crash-free = 39/42 = 92.8% >= 90%, resolves.
	if count := countNotifications(t, ctx, pool, ch.ID); count != 2 {
		t.Fatalf("notifications after recovery = %d, want 2 (firing + resolved)", count)
	}
	got2, _ := st.GetErrorRule(projCtx, rule.ID)
	if got2.State != "inactive" {
		t.Fatalf("rule state after recovery = %q, want inactive", got2.State)
	}
}

func TestDrainerErrorRuleRoutingFilter(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)

	// Channel A: subscribed to down, will be matched by the "all" routing rule.
	chAll, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "all-hook", Kind: "webhook", Target: "https://hooks.example.test/all",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Channel B: subscribed to metric, matched by the metric routing rule for error_frequency.
	chMetric, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "metric-hook", Kind: "webhook", Target: "https://hooks.example.test/metric",
		Events: []string{"metric"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Channel C: subscribed to down but NOT matched by any routing rule.
	chOther, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "other-hook", Kind: "webhook", Target: "https://hooks.example.test/other",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Routing rule 1: match all down events -> chAll.
	if _, err := st.CreateNotificationRule(wsCtx, store.NotificationRule{
		Name: "all-down", Event: "down", MatchType: "all", ChannelID: chAll.ID, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Routing rule 2: match metric label kind=error_frequency -> chMetric.
	if _, err := st.CreateNotificationRule(wsCtx, store.NotificationRule{
		Name: "freq-metric", Event: "down", MatchType: "metric",
		MatchValue: `{"kind":"error_frequency"}`, ChannelID: chMetric.ID, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	// Frequency rule with no explicit channel: routing rules decide delivery.
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "FreqRouted", Kind: "frequency", Threshold: 1, WindowMinutes: 60, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	// New issue rule with explicit channel C: routing rules still take precedence.
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "NewIssueRouted", Kind: "new_issue", Enabled: true, ChannelID: &chOther.ID,
	}); err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// One event: triggers both the frequency rule (threshold 1) and the new_issue rule.
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:route", "Routed", now, "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}

	// The "all" routing rule matches everything, so both chAll and chMetric get
	// notifications (chMetric via the metric match for error_frequency, and also
	// via the "all" rule since it matches all down events).
	// chOther should NOT get notified because routing rules matched (matched=true
	// means only routed channels receive).
	allCount := countNotifications(t, ctx, pool, chAll.ID)
	metricCount := countNotifications(t, ctx, pool, chMetric.ID)
	otherCount := countNotifications(t, ctx, pool, chOther.ID)

	// chAll matches via the "all" rule for both error rules -> 2 notifications.
	if allCount != 2 {
		t.Errorf("chAll notifications = %d, want 2", allCount)
	}
	// chMetric matches via the metric rule only for the frequency rule
	// (kind=error_frequency). The new_issue rule has kind=error_new_issue which
	// does not match the metric routing rule. The "all" rule also routes to chAll
	// only. So chMetric gets 1 notification.
	if metricCount != 1 {
		t.Errorf("chMetric notifications = %d, want 1", metricCount)
	}
	// chOther is not routed by any rule, and since matched=true, it gets nothing.
	if otherCount != 0 {
		t.Errorf("chOther notifications = %d, want 0 (routing rules matched)", otherCount)
	}
}

func TestDrainerErrorRuleExplicitChannelFallback(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)

	// Two channels, no routing rules at all.
	chA, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "channel-a", Kind: "webhook", Target: "https://hooks.example.test/a",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	chB, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "channel-b", Kind: "webhook", Target: "https://hooks.example.test/b",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	// Rule with explicit channel A.
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "ExplicitA", Kind: "new_issue", Enabled: true, ChannelID: &chA.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// Rule with no channel: delivers to all subscribed channels.
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "NoChannel", Kind: "regression", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}

	// One new issue event: triggers the new_issue rule (explicit channel A).
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:explicit", "Explicit", now, "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}

	// No routing rules matched, so the explicit channel rule delivers only to chA.
	aCount := countNotifications(t, ctx, pool, chA.ID)
	bCount := countNotifications(t, ctx, pool, chB.ID)
	if aCount != 1 {
		t.Errorf("chA notifications = %d, want 1 (explicit channel)", aCount)
	}
	if bCount != 0 {
		t.Errorf("chB notifications = %d, want 0 (explicit channel set)", bCount)
	}
}

func TestDrainerErrorRuleNoChannelNoRoutingDeliversToAll(t *testing.T) {
	ctx, pool, st, sp := setupErrorRuleTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)

	chA, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "broadcast-a", Kind: "webhook", Target: "https://hooks.example.test/ba",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	chB, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "broadcast-b", Kind: "webhook", Target: "https://hooks.example.test/bb",
		Events: []string{"metric"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Channel subscribed only to expiry: should NOT receive error rule notifications.
	chExpiry, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "expiry-only", Kind: "webhook", Target: "https://hooks.example.test/exp",
		Events: []string{"expiry"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	projCtx := store.WithProject(ctx, store.DefaultProjectID)
	if _, err := st.CreateErrorRule(projCtx, store.ErrorRule{
		Name: "Broadcast", Kind: "new_issue", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	d := &Drainer{Store: st}
	appendEvent(t, sp, store.DefaultProjectID, store.DefaultWorkspaceID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "exc:bcast", "Bcast", now, "")
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}

	// No routing rules, no explicit channel: deliver to all enabled channels
	// subscribed to down or metric.
	if count := countNotifications(t, ctx, pool, chA.ID); count != 1 {
		t.Errorf("chA (down) = %d, want 1", count)
	}
	if count := countNotifications(t, ctx, pool, chB.ID); count != 1 {
		t.Errorf("chB (metric) = %d, want 1", count)
	}
	if count := countNotifications(t, ctx, pool, chExpiry.ID); count != 0 {
		t.Errorf("chExpiry (expiry only) = %d, want 0", count)
	}
}
