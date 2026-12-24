package work

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestDefaultHostRulesFireAndDeliverToLocalReceiver(t *testing.T) {
	ctx, _, st, ms, queue := metricRuleFixture(t)
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "local", Kind: "webhook", Target: srv.URL, Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	defs := DefaultHostAlertRules()
	if len(defs) != 4 {
		t.Fatalf("default rules = %d, want 4", len(defs))
	}
	rules := make([]store.MetricAlertRule, 0, len(defs))
	for _, def := range defs {
		rule, err := st.CreateMetricAlertRule(ctx, def)
		if err != nil {
			t.Fatalf("create %s: %v", def.Name, err)
		}
		rule.WorkspaceID = store.DefaultWorkspaceID
		rules = append(rules, rule)
	}
	now := time.Now().UTC().Truncate(time.Second)
	later := now.Add(31 * time.Minute)
	labels := map[string]string{"host": "node-1", "host_id": "host-1"}
	write := func(at time.Time, diskAvail float64) {
		writeRuleSample(t, ctx, ms, "node_cpu_usage_percent", labels, 95, at)
		writeRuleSample(t, ctx, ms, "node_memory_MemTotal_bytes", labels, 1000, at)
		writeRuleSample(t, ctx, ms, "node_memory_MemAvailable_bytes", labels, 50, at)
		writeRuleSample(t, ctx, ms, "node_filesystem_avail_bytes", labels, diskAvail, at)
		writeRuleSample(t, ctx, ms, "crowsnest_host_up", labels, 0, at)
	}
	writeRuleSample(t, ctx, ms, "node_filesystem_avail_bytes", labels, 5000, now.Add(-2*time.Hour))
	writeRuleSample(t, ctx, ms, "node_filesystem_avail_bytes", labels, 3000, now.Add(-time.Hour))
	write(now, 1000)
	for i, rule := range rules {
		updated, err := EvaluateMetricRule(ctx, st, queue, ms, "", rule, now)
		if err != nil {
			t.Fatalf("first evaluate %s: %v", rule.Name, err)
		}
		if updated.State != "pending" {
			t.Fatalf("%s state at first eval = %q, want pending", rule.Name, updated.State)
		}
		rules[i] = updated
		rules[i].WorkspaceID = store.DefaultWorkspaceID
	}
	write(later, 0)
	for i, rule := range rules {
		updated, err := EvaluateMetricRule(ctx, st, queue, ms, "", rule, later)
		if err != nil {
			t.Fatalf("second evaluate %s: %v", rule.Name, err)
		}
		if updated.State != "firing" {
			t.Fatalf("%s state after for duration = %q, want firing", rule.Name, updated.State)
		}
		rules[i] = updated
	}
	// Drain queued notifications through the webhook sender to the local receiver.
	deps := Deps{Store: st, AllowPrivate: true, SecretKey: "test-secret-key-at-least-32-chars-long!!"}
	if err := deps.notifyDrain(ctx, jobs.Job{WorkspaceID: store.DefaultWorkspaceID}); err != nil {
		t.Fatalf("notify drain: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 4 {
		t.Fatalf("local receiver hits = %d, want 4: %v", len(bodies), bodies)
	}
	joined := strings.Join(bodies, "\n")
	for _, kind := range []string{"host_cpu", "host_memory", "host_disk", "host_silent"} {
		if !strings.Contains(joined, kind) && !strings.Contains(joined, strings.TrimPrefix(kind, "host_")) {
			t.Fatalf("receiver bodies missing %s rule: %s", kind, joined)
		}
	}
	_ = channel
}
