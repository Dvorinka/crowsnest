package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestOnCallSilencesEscalationsAndAckToken(t *testing.T) {
	pool, st, ts, ownerCookies := newTenancyIsolationServer(t)
	viewerCookies := createTenancyUser(t, pool, st, ts, "viewer-oc@example.com", "viewer")
	hdrA := hostsMutationHeaders(ownerCookies, "proj_default")
	hdrB := hostsMutationHeaders(ownerCookies, "proj_b")
	hdrViewer := hostsMutationHeaders(viewerCookies, "proj_default")

	// 1. Silences CRUD + project isolation + viewer 403.
	w, body := ts.do(http.MethodPost, "/api/v1/silences", `{"name":"Deploy freeze","matchers":{"monitor":"mon_a"},"comment":"rollout","durationMinutes":60}`, hdrViewer, viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer silence create = %d, want 403", w.Code)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/silences", `{"name":"Deploy freeze","matchers":{"monitor":"mon_a"},"comment":"rollout","durationMinutes":60}`, hdrA, ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create silence = %d %s", w.Code, w.Body.String())
	}
	silID := body["id"].(string)

	w, body = ts.do(http.MethodGet, "/api/v1/silences", "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK || len(body["silences"].([]any)) != 1 {
		t.Fatalf("list silences A = %d %+v", w.Code, body)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/silences", "", tenancyProjectHeader("proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["silences"].([]any)) != 0 {
		t.Fatalf("list silences B = %d %+v, want empty", w.Code, body)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/silences/"+silID, "", hdrB, ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project expire silence = %d, want 404", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/silences/"+silID, "", hdrA, ownerCookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("expire silence = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/silences/"+silID, "", hdrA, ownerCookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("second expire silence = %d, want 404", w.Code)
	}

	// 2. On-call schedule validation, CRUD, override takeover, current, iCal.
	w, _ = ts.do(http.MethodPost, "/api/v1/oncall/schedules", `{"name":"Bad","timezone":"UTC","layers":[{"name":"Primary","rotationType":"yearly","members":[{"name":"A","email":"a@example.com"}]}]}`, hdrA, ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid rotationType = %d, want 400: %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/oncall/schedules", `{"name":"Bad","timezone":"UTC","layers":[]}`, hdrViewer, viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer schedule create = %d, want 403", w.Code)
	}
	schedPayload := `{
		"name":"Platform Primary",
		"timezone":"Europe/Prague",
		"description":"Main responder rota",
		"layers":[
			{"name":"Primary","position":0,"rotationType":"weekly","members":[{"name":"Tomas","email":"tomas@example.com"},{"name":"Eva","email":"eva@example.com"}]},
			{"name":"Secondary","position":1,"rotationType":"weekly","members":[{"name":"Eva","email":"eva@example.com"},{"name":"Marek","email":"marek@example.com"}]}
		]
	}`
	w, body = ts.do(http.MethodPost, "/api/v1/oncall/schedules", schedPayload, hdrA, ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create schedule = %d %s", w.Code, w.Body.String())
	}
	schedID := body["id"].(string)

	w, body = ts.do(http.MethodGet, "/api/v1/oncall/current", "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("oncall current = %d %s", w.Code, w.Body.String())
	}
	curList := body["schedules"].([]any)
	if len(curList) != 1 {
		t.Fatalf("oncall current count = %d, want 1", len(curList))
	}
	cur := curList[0].(map[string]any)
	if cur["primary"] == nil || cur["secondary"] == nil {
		t.Fatalf("expected resolved primary and secondary: %+v", cur)
	}
	if len(cur["timeline"].([]any)) == 0 {
		t.Fatalf("expected non-empty 7-day timeline")
	}

	now := time.Now().UTC()
	ovPayload := fmt.Sprintf(`{"userName":"Override User","userEmail":"ov@example.com","startsAt":%q,"endsAt":%q,"reason":"swap"}`, now.Add(-time.Hour).Format(time.RFC3339), now.Add(2*time.Hour).Format(time.RFC3339))
	w, body = ts.do(http.MethodPost, "/api/v1/oncall/schedules/"+schedID+"/overrides", ovPayload, hdrA, ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create override = %d %s", w.Code, w.Body.String())
	}
	ovID := body["id"].(string)

	w, body = ts.do(http.MethodGet, "/api/v1/oncall/current", "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("oncall current after override = %d", w.Code)
	}
	primary := body["schedules"].([]any)[0].(map[string]any)["primary"].(map[string]any)
	if primary["userName"] != "Override User" || primary["isOverride"] != true {
		t.Fatalf("override did not take over primary: %+v", primary)
	}

	w, _ = ts.do(http.MethodGet, "/api/v1/oncall/ical?scheduleId="+schedID, "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "BEGIN:VCALENDAR") || !strings.Contains(w.Body.String(), "VEVENT") {
		t.Fatalf("ical response invalid: %d %s", w.Code, w.Body.String())
	}

	w, body = ts.do(http.MethodGet, "/api/v1/oncall/schedules", "", tenancyProjectHeader("proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["schedules"].([]any)) != 0 {
		t.Fatalf("cross-project schedule list = %d %+v", w.Code, body)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/oncall/schedules/"+schedID+"/overrides/"+ovID, "", hdrA, ownerCookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete override = %d", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/oncall/schedules/"+schedID, "", hdrA, ownerCookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete schedule = %d", w.Code)
	}

	// 2b. Import PagerDuty and Opsgenie schedules (viewer 403, invalid 400, isolated).
	pdBody := `{"provider":"pagerduty","payload":{"schedule":{"name":"PD Imported","time_zone":"Europe/Prague","schedule_layers":[{"name":"Primary","rotation_turn_length_seconds":604800,"users":[{"user":{"summary":"Alice","email":"alice@example.com"}}]}]}}}`
	w, _ = ts.do(http.MethodPost, "/api/v1/oncall/import", pdBody, hdrViewer, viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer import schedule = %d, want 403", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/oncall/import", `{"provider":"auto","payload":{}}`, hdrA, ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty import payload = %d, want 400", w.Code)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/oncall/import", pdBody, hdrA, ownerCookies)
	if w.Code != http.StatusCreated || body["name"] != "PD Imported" {
		t.Fatalf("pagerduty import = %d %+v", w.Code, body)
	}
	pdID := body["id"].(string)

	ogBody := `{"provider":"opsgenie","payload":{"data":{"name":"OG Imported","timezone":"UTC","rotations":[{"name":"Night","type":"daily","participants":[{"name":"Bob","username":"bob@example.com"}]}]}}}`
	w, body = ts.do(http.MethodPost, "/api/v1/oncall/import", ogBody, hdrA, ownerCookies)
	if w.Code != http.StatusCreated || body["name"] != "OG Imported" {
		t.Fatalf("opsgenie import = %d %+v", w.Code, body)
	}
	ogID := body["id"].(string)

	w, body = ts.do(http.MethodGet, "/api/v1/oncall/schedules", "", tenancyProjectHeader("proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["schedules"].([]any)) != 0 {
		t.Fatalf("imported schedules leaked across projects: %+v", body)
	}
	for _, id := range []string{pdID, ogID} {
		if w, _ = ts.do(http.MethodDelete, "/api/v1/oncall/schedules/"+id, "", hdrA, ownerCookies); w.Code != http.StatusNoContent {
			t.Fatalf("cleanup imported schedule %s = %d", id, w.Code)
		}
	}

	// 3. Escalation policies validation, CRUD and isolation.
	w, _ = ts.do(http.MethodPost, "/api/v1/escalation-policies", `{"name":"Bad","repeatCount":0,"steps":[{"delayMinutes":0,"targetType":"sms","targetId":"x"}]}`, hdrA, ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid targetType = %d, want 400", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/escalation-policies", `{"name":"BadDelay","repeatCount":0,"steps":[{"delayMinutes":2000,"targetType":"email","targetId":"a@example.com"}]}`, hdrA, ownerCookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid delayMinutes = %d, want 400", w.Code)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/escalation-policies", `{"name":"Core escalation","repeatCount":1,"steps":[{"stepOrder":1,"delayMinutes":0,"targetType":"schedule","targetId":"sch_1"},{"stepOrder":2,"delayMinutes":10,"targetType":"email","targetId":"lead@example.com"}]}`, hdrA, ownerCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create escalation policy = %d %s", w.Code, w.Body.String())
	}
	polID := body["id"].(string)
	w, body = ts.do(http.MethodGet, "/api/v1/escalation-policies", "", tenancyProjectHeader("proj_b"), ownerCookies)
	if w.Code != http.StatusOK || len(body["policies"].([]any)) != 0 {
		t.Fatalf("cross-project escalation list = %d %+v", w.Code, body)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/escalation-policies/"+polID, "", hdrA, ownerCookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete escalation policy = %d", w.Code)
	}

	// 4. Single-use public /ack/:token (GET never mutates, POST consumes once, cross-project mint fails closed).
	ctxA := store.WithProject(store.WithWorkspace(context.Background(), store.DefaultWorkspaceID), "proj_default")
	ctxB := store.WithProject(store.WithWorkspace(context.Background(), "ws_b"), "proj_b")
	if _, err := st.ForProject("proj_b").CreateAckToken(ctxB, "inc_a", "mallory@example.com", time.Hour); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-project CreateAckToken err = %v, want ErrNotFound", err)
	}
	tok, err := st.ForProject("proj_default").CreateAckToken(ctxA, "inc_a", "tomas@example.com", time.Hour)
	if err != nil {
		t.Fatalf("CreateAckToken: %v", err)
	}
	w, _ = ts.do(http.MethodGet, "/ack/"+tok, "", nil, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<form method="POST"`) {
		t.Fatalf("first GET /ack = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/ack/"+tok, "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("second GET /ack must stay valid, got %d", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/ack/"+tok, "", nil, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "acknowledged") {
		t.Fatalf("first POST /ack = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/ack/"+tok, "", nil, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("second POST /ack must fail closed, got %d", w.Code)
	}
	var ackCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM incident_events WHERE incident_id = 'inc_a' AND text LIKE 'Acknowledged via signed link%'`).Scan(&ackCount); err != nil || ackCount != 1 {
		t.Fatalf("expected 1 ack timeline event, got %d err=%v", ackCount, err)
	}
}

func TestSightlineIncidentActionsAndDependencies(t *testing.T) {
	pool, st, ts, ownerCookies := newTenancyIsolationServer(t)
	viewerCookies := createTenancyUser(t, pool, st, ts, "viewer-sl@example.com", "viewer")
	hdrA := hostsMutationHeaders(ownerCookies, "proj_default")
	hdrB := hostsMutationHeaders(ownerCookies, "proj_b")
	hdrViewer := hostsMutationHeaders(viewerCookies, "proj_default")

	var startedAt time.Time
	if err := pool.QueryRow(t.Context(), `SELECT started_at FROM incidents WHERE id = 'inc_a'`).Scan(&startedAt); err != nil {
		t.Fatal(err)
	}
	deployAt := startedAt.Add(-5 * time.Minute)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO change_events (id, project_id, kind, title, version, environment, meta, occurred_at)
		VALUES ('chg_sl_1', 'proj_default', 'deploy', 'Deploy checkout API', 'v2.1.0', 'production', '{}'::jsonb, $1)`, deployAt); err != nil {
		t.Fatal(err)
	}
	metricAt := startedAt.Add(-2 * time.Minute)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO metric_alert_rules (id, project_id, name, expr, for_seconds, severity, enabled, state, firing_since)
		VALUES ('mar_sl_1', 'proj_default', 'High API 5xx rate', 'rate(http_5xx[5m]) > 0.05', 0, 'critical', true, 'firing', $1)`, metricAt); err != nil {
		t.Fatal(err)
	}

	// Sightline correlates deploy event + firing metric before inc_a onset and reports ruledOut quiet layers.
	w, body := ts.do(http.MethodGet, "/api/v1/incidents/inc_a/sightline", "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("sightline = %d %s", w.Code, w.Body.String())
	}
	if body["leadingLayer"] != "changes" {
		t.Fatalf("leadingLayer = %v, want changes: %+v", body["leadingLayer"], body)
	}
	if body["hasSufficientData"] != true {
		t.Fatalf("hasSufficientData = %v, want true", body["hasSufficientData"])
	}
	summaryEN := fmt.Sprint(body["summaryEn"])
	summaryCS := fmt.Sprint(body["summaryCs"])
	if strings.TrimSpace(summaryEN) == "" || strings.TrimSpace(summaryCS) == "" {
		t.Fatalf("expected EN and CS summaries: %+v", body)
	}
	if strings.Contains(summaryEN, "(s)") || strings.Contains(summaryCS, "(s)") {
		t.Fatalf("unexpected (s) slop in Sightline summaries: en=%q cs=%q", summaryEN, summaryCS)
	}
	ruledOut, ok := body["ruledOut"].([]any)
	if !ok || len(ruledOut) == 0 {
		t.Fatalf("expected non-empty ruledOut list: %+v", body)
	}
	hasMetrics := false
	for _, raw := range body["layers"].([]any) {
		if raw.(map[string]any)["layer"] == "metrics" {
			hasMetrics = true
		}
	}
	if !hasMetrics {
		t.Fatalf("expected firing metric alert rule in Sightline layers: %+v", body["layers"])
	}

	// Cross-project sightline / ack / resolve return 404.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/incidents/inc_a/sightline"},
		{http.MethodPost, "/api/v1/incidents/inc_a/acknowledge"},
		{http.MethodPost, "/api/v1/incidents/inc_a/resolve"},
	} {
		w, _ = ts.do(tc.method, tc.path, `{}`, hdrB, ownerCookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("cross-project %s %s = %d, want 404", tc.method, tc.path, w.Code)
		}
	}

	// Viewer cannot acknowledge or resolve.
	w, _ = ts.do(http.MethodPost, "/api/v1/incidents/inc_a/acknowledge", `{}`, hdrViewer, viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer acknowledge = %d, want 403", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/incidents/inc_a/resolve", `{"note":"nope"}`, hdrViewer, viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer resolve = %d, want 403", w.Code)
	}

	// Owner acknowledges and resolves; second resolve returns 409.
	w, _ = ts.do(http.MethodPost, "/api/v1/incidents/inc_a/acknowledge", `{}`, hdrA, ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("acknowledge = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/incidents/inc_a/resolve", `{"note":"Rolled back v2.1.0"}`, hdrA, ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("resolve = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/incidents/inc_a/resolve", `{"note":"Again"}`, hdrA, ownerCookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("second resolve = %d, want 409", w.Code)
	}

	// Telemetry status reports non-secret dependency readiness list.
	w, body = ts.do(http.MethodGet, "/api/v1/telemetry/status", "", tenancyProjectHeader("proj_default"), ownerCookies)
	if w.Code != http.StatusOK {
		t.Fatalf("telemetry/status = %d %s", w.Code, w.Body.String())
	}
	depsRaw, err := json.Marshal(body["dependencies"])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(depsRaw), "postgres://") || strings.Contains(string(depsRaw), "clickhouse://") || strings.Contains(string(depsRaw), "smtp://") {
		t.Fatalf("dependencies leaked secret connection string: %s", depsRaw)
	}
	seen := map[string]bool{}
	for _, item := range body["dependencies"].([]any) {
		seen[item.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"postgres", "tsdb", "clickhouse", "dns_resolver", "geoip", "chromium", "smtp", "oidc"} {
		if !seen[want] {
			t.Errorf("missing dependency %q in telemetry/status.dependencies: %s", want, depsRaw)
		}
	}
}
