package api

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestEventsIngestAndMeasure(t *testing.T) {
	_, _, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	writer := createScopedKey(t, ts, cookies, "assistant-server", "events:write")
	reader := createScopedKey(t, ts, cookies, "analysis", "events:read")
	other := createScopedKey(t, ts, cookies, "other", "domains:read")
	at := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339Nano) }

	// The batch T3 Code's AnalyticsService posts to ${T3CODE_TELEMETRY_HOST}/batch/.
	batch := fmt.Sprintf(`{"api_key":%q,"batch":[
	  {"uuid":"u-1","event":"turn completed","distinct_id":"install-a","timestamp":%q,
	   "properties":{"provider":"anthropic","model":"claude-opus-5-5","inputTokens":18234,"outputTokens":912,"email":"dev@example.com"}},
	  {"uuid":"u-2","event":"turn completed","distinct_id":"install-b","timestamp":%q,
	   "properties":{"provider":"openai","model":"gpt-5.5","inputTokens":4021,"outputTokens":388}},
	  {"uuid":"u-3","event":"turn completed","distinct_id":"install-a","timestamp":%q,
	   "properties":{"provider":"anthropic","model":"claude-sonnet-5-5","inputTokens":2000,"outputTokens":100}}
	]}`, writer, at(3*time.Minute), at(2*time.Minute), at(time.Minute))

	w, body := ts.do(http.MethodPost, "/ingest/posthog/batch/", batch, nil, nil)
	if w.Code != http.StatusOK || body["accepted"] != float64(3) || body["status"] != float64(1) {
		t.Fatalf("posthog batch: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/ingest/posthog/batch/", batch, nil, nil)
	if w.Code != http.StatusOK || body["accepted"] != float64(0) || body["duplicates"] != float64(3) {
		t.Fatalf("retry must be deduplicated: %d %s", w.Code, w.Body.String())
	}

	noKey := `{"batch":[{"event":"x"}]}`
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/batch", noKey, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing key status %d", w.Code)
	}
	wrongScope := fmt.Sprintf(`{"api_key":%q,"batch":[{"event":"x"}]}`, other)
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/batch", wrongScope, nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("wrong scope status %d", w.Code)
	}
	allBad := fmt.Sprintf(`{"api_key":%q,"batch":[{"event":""}]}`, writer)
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/batch", allBad, nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("all-invalid batch status %d", w.Code)
	}

	// posthog-js: gzip body, key in properties.token.
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	fmt.Fprintf(zw, `[{"event":"$pageview","properties":{"token":%q,"distinct_id":"browser-1","$current_url":"https://shop.example/"}}]`, writer)
	_ = zw.Close()
	w, _ = ts.do(http.MethodPost, "/ingest/posthog/e/?compression=gzip-js", gz.String(), map[string]string{"Content-Type": "text/plain"}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("posthog-js gzip: %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/decide/?v=3", `{}`, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("decide status %d", w.Code)
	}
	w, _ = ts.do(http.MethodOptions, "/ingest/posthog/batch/", "", map[string]string{"Origin": "https://shop.example", "Access-Control-Request-Method": "POST"}, nil)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight %d %v", w.Code, w.Header())
	}

	// Segment, key as Basic user name.
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(writer+":"))
	seg := `{"batch":[{"type":"track","event":"Order Completed","userId":"u-7","messageId":"m-1","properties":{"revenue":42.5}}]}`
	if w, body := ts.do(http.MethodPost, "/ingest/segment/v1/batch", seg, map[string]string{"Authorization": basic}, nil); w.Code != http.StatusOK || body["success"] != true {
		t.Fatalf("segment: %d %s", w.Code, w.Body.String())
	}

	// Native API with a Bearer key; a read-only key cannot write.
	native := `{"events":[{"id":"n-1","name":"export finished","properties":{"rows":1200}}]}`
	if w, body := ts.do(http.MethodPost, "/api/v1/events", native, bearer(writer), nil); w.Code != http.StatusAccepted || body["accepted"] != float64(1) {
		t.Fatalf("native: %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/events", native, bearer(reader), nil); w.Code != http.StatusForbidden {
		t.Fatalf("reader writing: %d", w.Code)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/events", "", bearer(writer), nil); w.Code != http.StatusForbidden {
		t.Fatalf("writer reading: %d", w.Code)
	}

	w, body = ts.do(http.MethodGet, "/api/v1/events?name=turn%20completed&limit=10", "", bearer(reader), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	list := body["events"].([]any)
	if len(list) != 3 {
		t.Fatalf("list length %d", len(list))
	}
	first := list[0].(map[string]any)
	if first["app"] != "assistant-server" || first["source"] != "posthog" {
		t.Fatalf("event %#v", first)
	}
	if strings.Contains(w.Body.String(), writer) {
		t.Fatal("the write key must never be stored or returned")
	}
	if strings.Contains(w.Body.String(), "dev@example.com") || !strings.Contains(w.Body.String(), `"email":"(hidden)"`) {
		t.Fatal("personal values must be hidden when events are read back")
	}
	if !strings.Contains(w.Body.String(), `"inputTokens":18234`) {
		t.Fatalf("numbers must come back exact: %s", w.Body.String())
	}

	w, body = ts.do(http.MethodGet, "/api/v1/events/schema?hours=1", "", bearer(reader), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("schema: %d %s", w.Code, w.Body.String())
	}
	fields := map[string]map[string]any{}
	for _, f := range body["fields"].([]any) {
		m := f.(map[string]any)
		fields[m["key"].(string)] = m
	}
	if f := fields["inputTokens"]; f == nil || f["type"] != "number" || f["min"] != float64(2000) || f["max"] != float64(18234) || f["sensitive"] != false || len(f["examples"].([]any)) == 0 {
		t.Fatalf("inputTokens field %#v", f)
	}
	if f := fields["email"]; f == nil || f["sensitive"] != true || len(f["examples"].([]any)) != 0 {
		t.Fatalf("email must be marked sensitive with no examples: %#v", f)
	}
	if strings.Contains(w.Body.String(), "dev@example.com") {
		t.Fatal("schema leaked a sensitive example")
	}

	q := `{"event":"turn completed","measure":"sum","field":"inputTokens","groupBy":"provider"}`
	w, body = ts.do(http.MethodPost, "/api/v1/events/query", q, bearer(reader), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("query: %d %s", w.Code, w.Body.String())
	}
	series := body["series"].([]any)
	top := series[0].(map[string]any)
	if len(series) != 2 || top["key"] != "anthropic" || top["value"] != float64(20234) {
		t.Fatalf("series %#v", series)
	}
	var bucketSum float64
	for _, v := range top["values"].([]any) {
		if v != nil {
			bucketSum += v.(float64)
		}
	}
	if bucketSum != 20234 {
		t.Fatalf("buckets add to %v, want 20234", bucketSum)
	}

	w, body = ts.do(http.MethodPost, "/api/v1/events/query", `{"event":"turn completed","measure":"unique"}`, bearer(reader), nil)
	if w.Code != http.StatusOK || body["series"].([]any)[0].(map[string]any)["value"] != float64(2) {
		t.Fatalf("unique: %d %s", w.Code, w.Body.String())
	}
	filtered := `{"event":"turn completed","measure":"p95","field":"outputTokens","where":[{"field":"provider","op":"eq","value":"openai"}]}`
	if w, body := ts.do(http.MethodPost, "/api/v1/events/query", filtered, bearer(reader), nil); w.Code != http.StatusOK || body["series"].([]any)[0].(map[string]any)["value"] != float64(388) {
		t.Fatalf("filtered p95: %d %s", w.Code, w.Body.String())
	}
	for _, bad := range []string{
		`{"event":"turn completed","measure":"median"}`,
		`{"event":"turn completed","measure":"sum"}`,
		`{"event":"turn completed","measure":"count","stepSeconds":10}`,
		`{"event":"","measure":"count"}`,
	} {
		if w, _ := ts.do(http.MethodPost, "/api/v1/events/query", bad, bearer(reader), nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d", bad, w.Code)
		}
	}
}

func TestEventsDedupeIsScopedToApp(t *testing.T) {
	_, _, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	first := createScopedKey(t, ts, cookies, "first-app", "events:write")
	second := createScopedKey(t, ts, cookies, "second-app", "events:write")
	reader := createScopedKey(t, ts, cookies, "reader", "events:read")

	payload := func(name string) string {
		return fmt.Sprintf(`{"events":[{"id":"shared-id","name":%q,"properties":{"app":%q}}]}`, name, name)
	}
	for _, tc := range []struct {
		token string
		name  string
	}{{first, "first event"}, {second, "second event"}} {
		w, body := ts.do(http.MethodPost, "/api/v1/events", payload(tc.name), bearer(tc.token), nil)
		if w.Code != http.StatusAccepted || body["accepted"] != float64(1) {
			t.Fatalf("%s was not stored independently: %d %s", tc.name, w.Code, w.Body.String())
		}
		w, body = ts.do(http.MethodPost, "/api/v1/events", payload(tc.name), bearer(tc.token), nil)
		if w.Code != http.StatusAccepted || body["accepted"] != float64(0) || body["duplicates"] != float64(1) {
			t.Fatalf("%s retry was not deduplicated: %d %s", tc.name, w.Code, w.Body.String())
		}
	}

	w, body := ts.do(http.MethodGet, "/api/v1/events", "", bearer(reader), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	rows := body["events"].([]any)
	if len(rows) != 2 {
		t.Fatalf("stored events = %d, want 2: %s", len(rows), w.Body.String())
	}
	apps := map[string]bool{}
	for _, row := range rows {
		apps[row.(map[string]any)["app"].(string)] = true
	}
	if !apps["first-app"] || !apps["second-app"] {
		t.Fatalf("event apps = %#v", apps)
	}
}

func TestEventsProjectIsolationAndKeyRequirement(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	csrf := tenancyCSRF(cookies)

	createKey := func(project string, projectIDJSON string, scopes string) string {
		t.Helper()
		headers := tenancyProjectHeader(project)
		for k, v := range csrf {
			headers[k] = v
		}
		payload := fmt.Sprintf(`{"name":"ev-key-%s","scopes":%s,"projectId":%s}`, project, scopes, projectIDJSON)
		w, resp := ts.do(http.MethodPost, "/api/v1/api-keys", payload, headers, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create key: %d %s", w.Code, w.Body.String())
		}
		return resp["token"].(string)
	}

	writeA := createKey("proj_default", `"proj_default"`, `["events:write"]`)
	readA := createKey("proj_default", `"proj_default"`, `["events:read"]`)
	writeB := createKey("proj_b", `"proj_b"`, `["events:write"]`)
	readB := createKey("proj_b", `"proj_b"`, `["events:read"]`)
	wsKey := createKey("proj_default", `null`, `["events:write"]`)

	// Workspace-wide key must be rejected for event ingest on all protocols.
	phWS := fmt.Sprintf(`{"api_key":%q,"batch":[{"event":"ws_ev"}]}`, wsKey)
	if w, body := ts.do(http.MethodPost, "/ingest/posthog/batch", phWS, nil, nil); w.Code != http.StatusForbidden || errorString(body) != "project_key_required" {
		t.Fatalf("posthog workspace key = %d %s, want 403 project_key_required", w.Code, w.Body.String())
	}
	segWS := fmt.Sprintf(`{"writeKey":%q,"batch":[{"type":"track","event":"ws_ev"}]}`, wsKey)
	if w, body := ts.do(http.MethodPost, "/ingest/segment/v1/batch", segWS, nil, nil); w.Code != http.StatusForbidden || errorString(body) != "project_key_required" {
		t.Fatalf("segment workspace key = %d %s, want 403 project_key_required", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/events", `{"events":[{"name":"ws_ev"}]}`, bearer(wsKey), nil); w.Code != http.StatusForbidden || errorString(body) != "project_key_required" {
		t.Fatalf("native workspace key = %d %s, want 403 project_key_required", w.Code, w.Body.String())
	}

	// Send distinct events to A and B.
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/batch", fmt.Sprintf(`{"api_key":%q,"batch":[{"uuid":"iso-1","event":"ev_a","properties":{"val":10}}]}`, writeA), nil, nil); w.Code != http.StatusOK {
		t.Fatalf("ingest A: %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/events", `{"events":[{"id":"iso-2","name":"ev_b","properties":{"val":20}}]}`, bearer(writeB), nil); w.Code != http.StatusAccepted {
		t.Fatalf("ingest B: %d %s", w.Code, w.Body.String())
	}

	// Verify stored project_id column matches the key's project.
	var projA, projB string
	if err := pool.QueryRow(t.Context(), `SELECT project_id FROM app_events WHERE name = 'ev_a'`).Scan(&projA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT project_id FROM app_events WHERE name = 'ev_b'`).Scan(&projB); err != nil {
		t.Fatal(err)
	}
	if projA != "proj_default" || projB != "proj_b" {
		t.Fatalf("stored projects = %q / %q", projA, projB)
	}

	// List, schema, and measure are strictly project-scoped.
	for _, tc := range []struct {
		token, want, forbid string
	}{
		{readA, "ev_a", "ev_b"},
		{readB, "ev_b", "ev_a"},
	} {
		w, _ := ts.do(http.MethodGet, "/api/v1/events", "", bearer(tc.token), nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), tc.forbid) {
			t.Fatalf("list events: %d %s", w.Code, w.Body.String())
		}
		w, _ = ts.do(http.MethodGet, "/api/v1/events/schema?hours=1", "", bearer(tc.token), nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), tc.forbid) {
			t.Fatalf("schema events: %d %s", w.Code, w.Body.String())
		}
		w, body := ts.do(http.MethodPost, "/api/v1/events/query", fmt.Sprintf(`{"event":%q,"measure":"count"}`, tc.forbid), bearer(tc.token), nil)
		if w.Code != http.StatusOK || len(body["series"].([]any)) != 0 {
			t.Fatalf("cross-project query leaked: %d %s", w.Code, w.Body.String())
		}
	}
}
