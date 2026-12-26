package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func alertHeaders(cookies []*http.Cookie, project string) map[string]string {
	h := tenancyCSRF(cookies)
	if project != "" {
		h["X-Crowsnest-Project"] = project
	}
	return h
}

func TestAlertRulesAPIValidationPreviewIsolationAndAlerts(t *testing.T) {
	pool, st, ts, ownerCookies := newTenancyIsolationServer(t)
	viewerCookies := createTenancyUser(t, pool, st, ts, "viewer-alerts@example.com", "viewer")
	ctxA := store.WithProject(store.WithWorkspace(context.Background(), store.DefaultWorkspaceID), "proj_default")
	ctxB := store.WithProject(store.WithWorkspace(context.Background(), "ws_b"), "proj_b")

	channelA, err := st.CreateNotificationChannel(ctxA, store.NotificationChannel{
		Name: "Ops", Kind: "webhook", Target: "https://ops.example.test/hook",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	channelB, err := st.ForWorkspace("ws_b").CreateNotificationChannel(ctxB, store.NotificationChannel{
		Name: "Ops B", Kind: "webhook", Target: "https://ops-b.example.test/hook",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Viewer cannot mutate, but can read rules and preview.
	w, _ := ts.do(http.MethodPost, "/api/v1/alert-rules",
		`{"name":"Viewer rule","kind":"errors"}`,
		alertHeaders(viewerCookies, "proj_default"), viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer create alert rule = %d, want 403", w.Code)
	}
	w, body := ts.do(http.MethodPost, "/api/v1/alert-rules/preview",
		`{"name":"Viewer preview","kind":"errors","threshold":0}`,
		alertHeaders(viewerCookies, "proj_default"), viewerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer preview = %d %s, want 200", w.Code, w.Body.String())
	}
	if body["kind"] != "errors" || body["windowsChecked"].(float64) < 48 || len(body["points"].([]any)) < 48 {
		t.Fatalf("preview shape = %+v", body)
	}

	// Validation failures return 400 and never persist a rule.
	invalid := []string{
		`{"name":"","kind":"errors"}`,
		`{"name":"Bad kind","kind":"bogus"}`,
		`{"name":"Bad promql","kind":"promql","expr":"foo("}`,
		`{"name":"Bad window","kind":"errors","windowSeconds":10}`,
		`{"name":"Bad for","kind":"errors","forSeconds":-1}`,
		`{"name":"Bad severity","kind":"errors","severity":"page"}`,
		`{"name":"Bad threshold","kind":"errors","threshold":-2}`,
		`{"name":"Bad condition","kind":"errors","condition":"explode"}`,
		`{"name":"Unknown channel","kind":"errors","channelId":"chn_missing"}`,
	}
	for _, payload := range invalid {
		w, _ := ts.do(http.MethodPost, "/api/v1/alert-rules", payload, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid payload %s = %d %s, want 400", payload, w.Code, w.Body.String())
		}
	}
	w, body = ts.do(http.MethodGet, "/api/v1/alert-rules", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK || len(body["rules"].([]any)) != 0 {
		t.Fatalf("invalid rules persisted: %d %+v", w.Code, body)
	}

	// Create with legacy severity warning normalized to warn, defaults applied.
	createBody := `{"name":"Error spike","kind":"errors","condition":"count_above","threshold":5,"forSeconds":60,"severity":"warning","labels":{"team":"ops"},"annotations":{"summary":"Error volume"}}`
	w, body = ts.do(http.MethodPost, "/api/v1/alert-rules", createBody, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create alert rule = %d %s", w.Code, w.Body.String())
	}
	ruleID := body["id"].(string)
	if body["severity"] != "warn" || body["windowSeconds"].(float64) != 300 || body["enabled"] != true || body["state"] != "inactive" {
		t.Fatalf("created rule = %+v", body)
	}
	if labels := body["labels"].(map[string]any); labels["team"] != "ops" {
		t.Fatalf("labels = %+v", body["labels"])
	}

	// Duplicate name in the same project is a conflict; another project may reuse it.
	w, _ = ts.do(http.MethodPost, "/api/v1/alert-rules", createBody, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate rule name = %d %s, want 409", w.Code, w.Body.String())
	}

	// Cross-project channel ownership is rejected.
	foreign := `{"name":"Foreign channel","kind":"uptime","channelId":"` + channelA.ID + `"}`
	w, _ = ts.do(http.MethodPost, "/api/v1/alert-rules", foreign, alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("cross-workspace channel = %d %s, want 400", w.Code, w.Body.String())
	}
	ownB := `{"name":"Uptime B","kind":"uptime","channelId":"` + channelB.ID + `"}`
	w, body = ts.do(http.MethodPost, "/api/v1/alert-rules", ownB, alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create project B rule = %d %s", w.Code, w.Body.String())
	}
	ruleBID := body["id"].(string)
	if body["channelId"] != channelB.ID {
		t.Fatalf("project B channel = %v", body["channelId"])
	}

	// Project list isolation.
	w, body = ts.do(http.MethodGet, "/api/v1/alert-rules", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK || len(body["rules"].([]any)) != 1 {
		t.Fatalf("list project A rules = %d %+v", w.Code, body)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/alert-rules", "", alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["rules"].([]any)) != 1 {
		t.Fatalf("list project B rules = %d %+v", w.Code, body)
	}

	// PATCH preserves omitted fields, runtime state and clears nullable channel.
	if _, err := pool.Exec(ctxA, `UPDATE alert_rules SET state = 'pending', last_value = 3 WHERE id = $1`, ruleID); err != nil {
		t.Fatal(err)
	}
	setChannel := `{"channelId":"` + channelA.ID + `"}`
	w, _ = ts.do(http.MethodPatch, "/api/v1/alert-rules/"+ruleID, setChannel, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch channel = %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPatch, "/api/v1/alert-rules/"+ruleID, `{"threshold":10,"labels":{"team":"sre"}}`, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch rule = %d %s", w.Code, w.Body.String())
	}
	if body["name"] != "Error spike" || body["kind"] != "errors" || body["condition"] != "count_above" ||
		body["threshold"].(float64) != 10 || body["forSeconds"].(float64) != 60 ||
		body["windowSeconds"].(float64) != 300 || body["severity"] != "warn" ||
		body["state"] != "pending" || body["lastValue"].(float64) != 3 {
		t.Fatalf("patched rule lost fields: %+v", body)
	}
	if labels := body["labels"].(map[string]any); labels["team"] != "sre" {
		t.Fatalf("patched labels = %+v", body["labels"])
	}
	w, body = ts.do(http.MethodPatch, "/api/v1/alert-rules/"+ruleID, `{"channelId":null}`, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("clear channel = %d %s", w.Code, w.Body.String())
	}
	if body["channelId"] != nil {
		t.Fatalf("channel not cleared: %+v", body["channelId"])
	}
	// Cross-project PATCH and DELETE are 404.
	w, _ = ts.do(http.MethodPatch, "/api/v1/alert-rules/"+ruleID, `{"threshold":1}`, alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project patch = %d, want 404", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/alert-rules/"+ruleID, "", alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project delete = %d, want 404", w.Code)
	}

	// Preview every kind gracefully without ClickHouse or metrics, and never mutate state.
	previewPayloads := map[string]string{
		"promql":  `{"name":"P","kind":"promql","expr":"up","threshold":0}`,
		"query":   `{"name":"Q","kind":"query","expr":"level:error","labels":{"signal":"logs"},"threshold":0}`,
		"errors":  `{"name":"E","kind":"errors","threshold":0}`,
		"uptime":  `{"name":"U","kind":"uptime","threshold":0}`,
		"domain":  `{"name":"D","kind":"domain","threshold":14}`,
		"product": `{"name":"Pr","kind":"product","threshold":50}`,
	}
	for kind, payload := range previewPayloads {
		w, body := ts.do(http.MethodPost, "/api/v1/alert-rules/preview", payload, alertHeaders(ownerCookies, "proj_default"), ownerCookies)
		if w.Code != http.StatusOK {
			t.Fatalf("preview %s = %d %s", kind, w.Code, w.Body.String())
		}
		if body["kind"] != kind || body["windowsChecked"].(float64) < 48 || len(body["points"].([]any)) < 48 {
			t.Fatalf("preview %s shape = %+v", kind, body)
		}
		if body["wouldFireCount"].(float64) != 0 || body["firstAt"] != nil {
			t.Fatalf("empty project preview %s fired: %+v", kind, body)
		}
	}
	w, body = ts.do(http.MethodGet, "/api/v1/alert-rules", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK || len(body["rules"].([]any)) != 1 {
		t.Fatalf("preview mutated rules: %d %+v", w.Code, body)
	}
	ruleAfterPreview := body["rules"].([]any)[0].(map[string]any)
	if ruleAfterPreview["state"] != "pending" {
		t.Fatalf("preview mutated rule state: %+v", ruleAfterPreview)
	}

	// Scope enforcement: notifications:read allows preview and list, not writes.
	token := createScopedKey(t, ts, ownerCookies, "alert-reader", "notifications:read")
	w, _ = ts.do(http.MethodGet, "/api/v1/alert-rules", "", bearer(token), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("read key list = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/alert-rules/preview",
		`{"name":"Scoped preview","kind":"errors"}`,
		mergeHeaders(bearer(token), tenancyProjectHeader("proj_default")), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("read key preview = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/alert-rules",
		`{"name":"Scoped write","kind":"errors"}`,
		mergeHeaders(bearer(token), tenancyProjectHeader("proj_default")), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read key write = %d %s, want 403", w.Code, w.Body.String())
	}

	// Evaluate endpoint updates lastEvalAt and returns the rule.
	w, body = ts.do(http.MethodPost, "/api/v1/alert-rules/"+ruleID+"/evaluate", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("evaluate rule = %d %s", w.Code, w.Body.String())
	}
	if body["lastEvalAt"] == nil || body["state"] != "inactive" {
		t.Fatalf("evaluated rule = %+v", body)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/alert-rules/alr_missing/evaluate", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("evaluate missing = %d, want 404", w.Code)
	}

	// Log a firing alert and list it through the contract, isolated by project.
	value := 12.5
	scopedA := st.ForProject("proj_default").ForWorkspace(store.DefaultWorkspaceID)
	if _, err := scopedA.UpsertFiringAlert(ctxA, store.Alert{
		RuleID: ruleID, Fingerprint: "default", Severity: "warn", Title: "Error spike",
		Summary: "Value 12.5", Value: &value, Labels: map[string]any{"team": "sre"},
	}); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/alerts?state=firing&limit=10", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusOK || len(body["alerts"].([]any)) != 1 {
		t.Fatalf("list alerts = %d %+v", w.Code, body)
	}
	alert := body["alerts"].([]any)[0].(map[string]any)
	if alert["ruleId"] != ruleID || alert["state"] != "firing" || alert["severity"] != "warn" || alert["ruleName"] != "Error spike" {
		t.Fatalf("alert shape = %+v", alert)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/alerts", "", alertHeaders(ownerCookies, "proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["alerts"].([]any)) != 0 {
		t.Fatalf("cross-project alerts = %d %+v", w.Code, body)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/alerts?state=bogus", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid alert state filter = %d, want 400", w.Code)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/alerts?limit=500", "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid alert limit = %d, want 400", w.Code)
	}

	// Delete own rule succeeds; cross-project deletion above did not remove it.
	w, _ = ts.do(http.MethodDelete, "/api/v1/alert-rules/"+ruleID, "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete rule = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/alert-rules/"+ruleID, "", alertHeaders(ownerCookies, "proj_default"), ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", w.Code)
	}
	_ = ruleBID
}

func mergeHeaders(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
