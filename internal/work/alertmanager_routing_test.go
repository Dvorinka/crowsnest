package work

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestImportedMetricRouteDoesNotMatchUptimeEvents(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	ordinary, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "Uptime", Kind: "webhook", Target: "https://uptime.example/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	metric, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "Imported metric", Kind: "webhook", Target: "https://metrics.example/hook", Events: []string{"metric"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{
		Name: "Imported Alertmanager: ops", Event: "down", MatchType: "metric",
		MatchValue: `{"severity":"critical"}`, ChannelID: metric.ID, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	payload := json.RawMessage(`{}`)

	if err := deps.queueEventNotifications(ctx, "down", "monitor down", "body", payload, notificationTarget{MonitorID: "mon_1", Tags: []string{"critical"}}); err != nil {
		t.Fatal(err)
	}
	var ordinaryCount, metricCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ordinary.ID).Scan(&ordinaryCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, metric.ID).Scan(&metricCount); err != nil {
		t.Fatal(err)
	}
	if ordinaryCount != 1 || metricCount != 0 {
		t.Fatalf("uptime down routed to ordinary/imported = %d/%d, want 1/0", ordinaryCount, metricCount)
	}

	if _, err := db.Exec(ctx, `DELETE FROM notifications`); err != nil {
		t.Fatal(err)
	}
	target := notificationTarget{IsMetricRule: true, MetricLabels: map[string]string{"severity": "critical", "alertname": "HighQueue"}}
	if err := deps.queueMetricRuleNotification(ctx, nil, "metric firing", "body", payload, target); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, ordinary.ID).Scan(&ordinaryCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE channel_id = $1`, metric.ID).Scan(&metricCount); err != nil {
		t.Fatal(err)
	}
	if ordinaryCount != 0 || metricCount != 1 {
		t.Fatalf("metric alert routed to ordinary/imported = %d/%d, want 0/1", ordinaryCount, metricCount)
	}
}
