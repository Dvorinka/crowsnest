package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestImportAlertmanagerYAMLIdempotentAndMetricScoped(t *testing.T) {
	ts, _ := soundingsTestServer(t, false)
	cookies := setupOwner(t, ts)
	if _, err := ts.pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'metrics'`); err != nil {
		t.Fatal(err)
	}
	// Existing uptime routing stays untouched by the import.
	if _, err := ts.pool.Exec(t.Context(), `
		INSERT INTO notification_channels (id, name, kind, target, events, enabled, config, workspace_id)
		VALUES ('chn_existing', 'Existing uptime', 'webhook', 'https://existing.example/hook', ARRAY['down'], true, '{}'::jsonb, 'ws_default');
		INSERT INTO notification_rules (id, name, event, match_type, match_value, channel_id, enabled, workspace_id)
		VALUES ('nrl_existing', 'Existing down route', 'down', 'all', '', 'chn_existing', true, 'ws_default')`); err != nil {
		t.Fatal(err)
	}
	amYAML := `route:
  receiver: ops
  match:
    severity: critical
  routes:
    - receiver: db
      match:
        team: db
    - receiver: missing
      match:
        team: ghost
receivers:
  - name: ops
    webhook_configs:
      - url: https://hooks.example.com/ops
  - name: db
    email_configs:
      - to: db@example.com
`
	call := func(dryRun bool) (map[string]any, int) {
		t.Helper()
		payload, err := json.Marshal(map[string]any{"kind": "alertmanager", "yaml": amYAML, "dryRun": dryRun})
		if err != nil {
			t.Fatal(err)
		}
		rec := ts.doRaw(http.MethodPost, "/api/v1/import/prometheus", payload, map[string]string{
			"Content-Type":     "application/json",
			"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value,
		}, cookies)
		var decoded map[string]any
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
				t.Fatalf("decode import response: %v", err)
			}
		}
		return decoded, rec.Code
	}

	dry, code := call(true)
	if code != http.StatusOK {
		t.Fatalf("dry run status = %d", code)
	}
	if dry["receiversCreated"] != float64(2) || dry["rulesCreated"] != float64(2) || dry["failed"] != float64(1) || dry["imported"] != float64(4) {
		t.Fatalf("dry run counts = %#v", dry)
	}
	var channels, rules int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels WHERE id <> 'chn_existing'`).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE id <> 'nrl_existing'`).Scan(&rules); err != nil {
		t.Fatal(err)
	}
	if channels != 0 || rules != 0 {
		t.Fatalf("dry run wrote %d channels and %d rules", channels, rules)
	}

	actual, code := call(false)
	if code != http.StatusOK {
		t.Fatalf("import status = %d", code)
	}
	if actual["receiversCreated"] != float64(2) || actual["rulesCreated"] != float64(2) || actual["failed"] != float64(1) || actual["imported"] != float64(4) {
		t.Fatalf("import counts = %#v", actual)
	}
	failures, _ := actual["failures"].([]any)
	if len(failures) != 1 || !strings.Contains(failures[0].(string), "missing") {
		t.Fatalf("failures = %#v, want missing receiver", actual["failures"])
	}
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels WHERE id <> 'chn_existing'`).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE id <> 'nrl_existing'`).Scan(&rules); err != nil {
		t.Fatal(err)
	}
	if channels != 2 || rules != 2 {
		t.Fatalf("import wrote %d channels and %d rules, want 2 and 2", channels, rules)
	}
	var metricChannels, metricRules int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels WHERE 'metric' = ANY(events) AND NOT ('down' = ANY(events))`).Scan(&metricChannels); err != nil {
		t.Fatal(err)
	}
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE match_type = 'metric' AND event = 'down'`).Scan(&metricRules); err != nil {
		t.Fatal(err)
	}
	if metricChannels != 2 || metricRules != 2 {
		t.Fatalf("imported metric channels/rules = %d/%d, want 2/2", metricChannels, metricRules)
	}
	var existingName, existingMatchType, existingMatchValue string
	if err := ts.pool.QueryRow(t.Context(), `SELECT name, match_type, match_value FROM notification_rules WHERE id = 'nrl_existing'`).Scan(&existingName, &existingMatchType, &existingMatchValue); err != nil {
		t.Fatal(err)
	}
	if existingName != "Existing down route" || existingMatchType != "all" || existingMatchValue != "" {
		t.Fatalf("existing uptime route changed: %q/%q/%q", existingName, existingMatchType, existingMatchValue)
	}

	repeat, code := call(false)
	if code != http.StatusOK {
		t.Fatalf("repeat status = %d", code)
	}
	if repeat["receiversCreated"] != float64(0) || repeat["rulesCreated"] != float64(0) ||
		repeat["receiversExisting"] != float64(2) || repeat["rulesExisting"] != float64(2) || repeat["failed"] != float64(1) {
		t.Fatalf("repeat counts = %#v", repeat)
	}
	var channelsAfter, rulesAfter int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels WHERE id <> 'chn_existing'`).Scan(&channelsAfter); err != nil {
		t.Fatal(err)
	}
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE id <> 'nrl_existing'`).Scan(&rulesAfter); err != nil {
		t.Fatal(err)
	}
	if channelsAfter != channels || rulesAfter != rules {
		t.Fatalf("repeat changed counts: channels %d->%d rules %d->%d", channels, channelsAfter, rules, rulesAfter)
	}
}
