package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/events"
)

// lz-string compressToBase64 of
// {"events":[{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/"}}],"metadata":{"session_id":"lz-sess","distinct_id":"u_lz","chunk_id":"c1"}}.
const replayLZ64Body = "N4IgpgbmB2AuDOIBcBtUsCeAHMyAsANCLAJYC2Y8sAhmVsgIwDsADG+xy0QCbU3KgAFgCcwAM2QhBsWFnhIA9AviCA9lgB0YAB60sAGzAKQAXxMBdIhRq9+SUPErwSq6AH0S3SfoBeAWkd4RB4SKhJoAGNYDy8kEABXN18QIgjBeOgAaxjJCIZTEyA=="

const replayValidPayload = `{"events":[{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/cart"}},{"type":3,"timestamp":1700000000500,"data":{"source":2,"type":2}}],"metadata":{"session_id":"sess-1","distinct_id":"u-1","chunk_id":"c1","browser":"Chrome","device":"desktop","country":"US"}}`

func errorCodeOf(body map[string]any) string {
	errObj, _ := body["error"].(map[string]any)
	code, _ := errObj["code"].(string)
	return code
}

func TestReplayIngestAuthValidationAndTelemetryUnavailable(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'sessions'`); err != nil {
		t.Fatal(err)
	}
	csrf := tenancyCSRF(cookies)
	createIngest := func(name string, protocols string, rate int) string {
		t.Helper()
		headers := map[string]string{"X-Crowsnest-CSRF": csrf["X-Crowsnest-CSRF"], "X-Crowsnest-Project": "proj_default"}
		payload := fmt.Sprintf(`{"name":%q,"protocols":%s,"rateLimitPerMin":%d}`, name, protocols, rate)
		w, resp := ts.do(http.MethodPost, "/api/v1/ingest-keys", payload, headers, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create ingest key %s: %d %s", name, w.Code, w.Body.String())
		}
		return resp["secret"].(string)
	}
	eventsKey := createIngest("replay-events", `["events"]`, 100)
	replaysKey := createIngest("replay-protocol", `["replays"]`, 100)
	metricsKey := createIngest("replay-wrong", `["metrics"]`, 100)
	slowKey := createIngest("replay-slow", `["events"]`, 1)
	apiWrite := createScopedKey(t, ts, cookies, "replay-api-write", "events:write")
	apiRead := createScopedKey(t, ts, cookies, "replay-api-read", "events:read")

	expect := func(name, method, path, body string, headers map[string]string, wantStatus int, wantCode string) *bytes.Buffer {
		t.Helper()
		w, decoded := ts.do(method, path, body, headers, nil)
		if w.Code != wantStatus {
			t.Fatalf("%s: status %d body %s, want %d", name, w.Code, w.Body.String(), wantStatus)
		}
		if wantCode != "" && errorCodeOf(decoded) != wantCode {
			t.Fatalf("%s: error code %q body %s, want %q", name, errorCodeOf(decoded), w.Body.String(), wantCode)
		}
		return w.Body
	}

	// Missing and unknown keys.
	expect("missing key", http.MethodPost, "/s/", replayValidPayload, nil, http.StatusUnauthorized, "unauthorized")
	expect("unknown key", http.MethodPost, "/s/", replayValidPayload, map[string]string{"Authorization": "Bearer cni_unknown_unknown_unknown"}, http.StatusUnauthorized, "unauthorized")
	expect("wrong protocol", http.MethodPost, "/s/", replayValidPayload, bearer(metricsKey), http.StatusForbidden, "missing_scope")
	expect("api read-only", http.MethodPost, "/s/", replayValidPayload, bearer(apiRead), http.StatusForbidden, "missing_scope")

	// Valid keys on all accepted auth paths reach the telemetry-unavailable 202.
	for _, tc := range []struct {
		name    string
		path    string
		body    string
		headers map[string]string
	}{
		{"events cni bearer", "/s/", replayValidPayload, bearer(eventsKey)},
		{"replays cni query key", "/s?key=" + replaysKey, replayValidPayload, nil},
		{"project api key", "/s", replayValidPayload, bearer(apiWrite)},
		{"lz64 query compression", "/s/?compression=lz64", replayLZ64Body, bearer(eventsKey)},
		{"array shape", "/s/", `[{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/"}}]`, bearer(eventsKey)},
		{"batch shape", "/s/", `{"batch":[{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/"}}]}`, bearer(eventsKey)},
		{"traversal sanitized", "/s/", `{"events":[{"type":4,"timestamp":1700000000000}],"metadata":{"session_id":"../escape","chunk_id":"../../chunk"}}`, bearer(eventsKey)},
	} {
		w, body := ts.do(http.MethodPost, tc.path, tc.body, tc.headers, nil)
		if w.Code != http.StatusAccepted {
			t.Fatalf("%s: status %d body %s, want 202", tc.name, w.Code, w.Body.String())
		}
		if body["accepted"] != float64(0) || body["dropped"] != float64(1) || body["reason"] != "ClickHouse telemetry plane not configured" {
			t.Fatalf("%s: body %#v", tc.name, body)
		}
	}

	// Gzip body over the replay endpoint uses the same decoder.
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = io.WriteString(zw, replayValidPayload)
	_ = zw.Close()
	w, body := ts.do(http.MethodPost, "/s/", gz.String(), map[string]string{
		"Content-Type": "application/json", "Content-Encoding": "gzip", "Authorization": "Bearer " + eventsKey,
	}, nil)
	if w.Code != http.StatusAccepted || body["accepted"] != float64(0) {
		t.Fatalf("gzip replay: %d %s", w.Code, w.Body.String())
	}

	// Empty and malformed payloads are 400 even with a valid key.
	for _, bad := range []string{"", "{}", "[]", `{"events":[]}`, `{"events":[null]}`, `{bad`} {
		expect("bad payload "+bad, http.MethodPost, "/s/", bad, bearer(eventsKey), http.StatusBadRequest, "invalid_events")
	}
	expect("session dot", http.MethodPost, "/s/", `{"events":[{"type":4,"timestamp":1700000000000}],"metadata":{"session_id":"."}}`, bearer(eventsKey), http.StatusBadRequest, "invalid_session_id")
	expect("chunk dot", http.MethodPost, "/s/", `{"events":[{"type":4,"timestamp":1700000000000}],"metadata":{"chunk_id":".."}}`, bearer(eventsKey), http.StatusBadRequest, "invalid_chunk_id")
	expect("invalid json", http.MethodPost, "/s/", `{"events":[{"type":4}`, bearer(eventsKey), http.StatusBadRequest, "invalid_events")

	// Rate limit is enforced per key before telemetry checks.
	oneEvent := `{"events":[{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/"}}],"metadata":{"session_id":"sess-rate"}}`
	w, _ = ts.do(http.MethodPost, "/s/", oneEvent, bearer(slowKey), nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("rate limit first: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/s/", oneEvent, bearer(slowKey), nil)
	if w.Code != http.StatusTooManyRequests || errorCodeOf(mustDecode(t, w.Body.Bytes())) != "rate_limited" || w.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit second: %d %s", w.Code, w.Body.String())
	}

	// CORS preflight on the replay route.
	w, _ = ts.do(http.MethodOptions, "/s/", "", map[string]string{"Origin": "https://shop.example", "Access-Control-Request-Method": "POST"}, nil)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("replay preflight: %d %v", w.Code, w.Header())
	}

	// New keys may be created with the replays protocol.
	w, resp := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"replay-validation","protocols":["replays"]}`, map[string]string{
		"X-Crowsnest-CSRF": csrf["X-Crowsnest-CSRF"], "X-Crowsnest-Project": "proj_default",
	}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create replays protocol key: %d %s", w.Code, w.Body.String())
	}
	_ = resp
}

func mustDecode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return out
}

func TestReplayPayloadShapesAndAnalysis(t *testing.T) {
	for _, text := range []string{
		`[{"type":4,"timestamp":1700000000000}]`,
		`{"events":[{"type":4,"timestamp":1700000000000}],"metadata":{"session_id":"s"}}`,
		`{"batch":[{"type":4,"timestamp":1700000000000}]}`,
	} {
		p, err := parseReplayPayload([]byte(text))
		if err != nil || len(p.Events) != 1 {
			t.Fatalf("parse %s: %+v err %v", text, p, err)
		}
	}
	if _, err := parseReplayPayload([]byte("")); !errors.Is(err, events.ErrEmpty) {
		t.Fatalf("empty err %v", err)
	}
	if _, err := parseReplayPayload([]byte("{}")); !errors.Is(err, events.ErrEmpty) {
		t.Fatalf("empty object err %v", err)
	}
	if _, err := parseReplayPayload([]byte("{bad")); !errors.Is(err, events.ErrFormat) {
		t.Fatalf("bad json err %v", err)
	}

	raw := []byte(`[
	 {"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/a"}},
	 {"type":3,"timestamp":1700000000100,"data":{"source":2,"type":2}},
	 {"type":3,"timestamp":1700000000500,"data":{"source":2,"type":2}},
	 {"type":3,"timestamp":1700000000900,"data":{"source":2,"type":2}},
	 {"type":5,"timestamp":1700000001000,"data":{"tag":"$exception","payload":{"message":"boom"}}},
	 {"type":4,"timestamp":1700000002000,"data":{"href":"https://shop.example/b"}},
	 {"type":3,"timestamp":1700000002500,"data":{"source":2,"type":2}},
	 {"type":3,"timestamp":1700000006000,"data":{"clicks":[{"timestamp":1700000006000},{"timestamp":1700000006100},{"timestamp":1700000006200}]}},
	 {"type":6,"timestamp":1700000007000,"data":{"plugin":"rrweb/exception","payload":{"exception":{"type":"TypeError"}}}}
	]`)
	var rawEvents []json.RawMessage
	if err := json.Unmarshal(raw, &rawEvents); err != nil {
		t.Fatal(err)
	}
	a := analyzeReplayEvents(rawEvents, time.Time{})
	if !a.StartedAt.Equal(time.UnixMilli(1700000000000).UTC()) || !a.EndedAt.Equal(time.UnixMilli(1700000007000).UTC()) {
		t.Fatalf("range %v .. %v", a.StartedAt, a.EndedAt)
	}
	if a.DurationMs != 7000 || a.PageCount != 2 || a.ClickCount != 7 {
		t.Fatalf("analysis %+v", a)
	}
	if a.ErrorCount != 2 || len(a.ErrorMarkers) != 2 || a.ErrorMarkers[0] != 4 || a.ErrorMarkers[1] != 8 {
		t.Fatalf("errors %+v", a)
	}
	if a.RageClickCount != 2 || fmt.Sprint(a.RageClickMarkers) != "[1 7]" {
		t.Fatalf("rage %+v markers %v", a, a.RageClickMarkers)
	}

	// Clicks separated by more than one second are not a rage cluster.
	slow := []json.RawMessage{
		json.RawMessage(`{"type":3,"timestamp":1700000000000,"data":{"source":2,"type":2}}`),
		json.RawMessage(`{"type":3,"timestamp":1700000002000,"data":{"source":2,"type":2}}`),
		json.RawMessage(`{"type":3,"timestamp":1700000004000,"data":{"source":2,"type":2}}`),
	}
	if got := analyzeReplayEvents(slow, time.Time{}); got.RageClickCount != 0 || got.ClickCount != 3 {
		t.Fatalf("slow clicks %+v", got)
	}
	fallback := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	empty := analyzeReplayEvents(nil, fallback)
	if !empty.StartedAt.Equal(fallback) || !empty.EndedAt.Equal(fallback) || empty.DurationMs != 0 || empty.ErrorMarkers == nil || empty.RageClickMarkers == nil {
		t.Fatalf("empty analysis %+v", empty)
	}
}

func TestReplayChunkStorageOrderingAndPathSafety(t *testing.T) {
	dir := t.TempDir()
	chunkA := []json.RawMessage{json.RawMessage(`{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/a"}}`)}
	chunkB := []json.RawMessage{
		json.RawMessage(`{"type":4,"timestamp":1700000001000,"data":{"href":"https://shop.example/b"}}`),
		json.RawMessage(`{"type":3,"timestamp":1700000001500,"data":{"source":2,"type":2}}`),
	}
	pathB, err := writeReplayChunk(dir, "proj_default", "sess-1", "b", chunkB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeReplayChunk(dir, "proj_default", "sess-1", "a", chunkA); err != nil {
		t.Fatal(err)
	}
	if pathB != filepath.Join(dir, "replays", "proj_default", "sess-1", "b.json.gz") {
		t.Fatalf("chunk path %s", pathB)
	}
	if n := countReplayChunks(dir, "proj_default", "sess-1"); n != 2 {
		t.Fatalf("chunk count %d", n)
	}
	// The stored file is gzip-compressed JSON.
	f, err := os.Open(pathB)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	_ = zr.Close()
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	var stored []json.RawMessage
	if err := json.Unmarshal(raw, &stored); err != nil || len(stored) != 2 {
		t.Fatalf("stored chunk = %s err %v", raw, err)
	}

	got, err := readReplayChunkEvents(dir, "proj_default", "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("merged events %d, want 3", len(got))
	}
	var hrefs []string
	for _, ev := range got {
		var m map[string]any
		_ = json.Unmarshal(ev, &m)
		if data, ok := m["data"].(map[string]any); ok {
			if href, ok := data["href"].(string); ok {
				hrefs = append(hrefs, href)
			}
		}
	}
	if len(hrefs) != 2 || hrefs[0] != "https://shop.example/a" || hrefs[1] != "https://shop.example/b" {
		t.Fatalf("merged chunk order unexpected: %v", hrefs)
	}

	// Missing session directories yield no events and no error.
	got, err = readReplayChunkEvents(dir, "proj_default", "missing")
	if err != nil || got != nil {
		t.Fatalf("missing session: %v %v", got, err)
	}

	// Traversal attempts are sanitized to one path segment inside the root.
	for _, tc := range []struct{ in, want string }{
		{"../escape", "..-escape"},
		{"a/b", "a-b"},
		{".", ""},
		{"..", ""},
		{"", ""},
		{strings.Repeat("x", 200), strings.Repeat("x", 128)},
		{"sess_1.ok-2", "sess_1.ok-2"},
	} {
		if got := safeReplayPathID(tc.in); got != tc.want {
			t.Fatalf("safeReplayPathID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	traversalPath, err := writeReplayChunk(dir, "proj_default", "../escape", "../../chunk", chunkA)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Join(dir, "replays", "proj_default"), traversalPath)
	if err != nil || rel != filepath.Join("..-escape", "..-..-chunk.json.gz") {
		t.Fatalf("traversal chunk escaped: %s rel %q err %v", traversalPath, rel, err)
	}
	if filepath.Base(traversalPath) != "..-..-chunk.json.gz" {
		t.Fatalf("chunk filename not sanitized: %s", traversalPath)
	}
	// Removing a sanitized session only deletes inside its project root.
	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeReplaySessionBlobs(dir, "proj_default", "../escape"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file removed: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(traversalPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sanitized session dir still present: %v", err)
	}
	// Sorting check helper sanity for names list.
	names := []string{"b.json.gz", "a.json.gz"}
	sort.Strings(names)
	if names[0] != "a.json.gz" {
		t.Fatal("sort")
	}
}

func TestSessionsAndAnalyticsRoutesValidationAndTelemetryUnavailable(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	csrf := tenancyCSRF(cookies)

	// Module gates come before telemetry availability.
	if w, body := ts.do(http.MethodGet, "/api/v1/analytics/overview", "", nil, cookies); w.Code != http.StatusForbidden || errorCodeOf(body) != "module_disabled" {
		t.Fatalf("analytics module disabled: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodGet, "/api/v1/sessions", "", nil, cookies); w.Code != http.StatusForbidden || errorCodeOf(body) != "module_disabled" {
		t.Fatalf("sessions module disabled: %d %s", w.Code, w.Body.String())
	}
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('analytics', 'sessions')`); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"/api/v1/analytics/overview",
		"/api/v1/analytics/trends",
		"/api/v1/analytics/funnels?steps=$pageview,checkout",
		"/api/v1/analytics/retention",
		"/api/v1/analytics/persons",
		"/api/v1/analytics/persons/per_123",
		"/api/v1/sessions",
		"/api/v1/sessions/sess-1",
	} {
		w, body := ts.do(http.MethodGet, path, "", nil, cookies)
		if w.Code != http.StatusServiceUnavailable || errorCodeOf(body) != "telemetry_unavailable" {
			t.Fatalf("%s with nil telemetry: %d %s", path, w.Code, w.Body.String())
		}
	}

	// Input validation runs before the telemetry check.
	for _, tc := range []struct{ path, code string }{
		{"/api/v1/analytics/overview?range=2d", "invalid_range"},
		{"/api/v1/analytics/trends?event=%20", "invalid_event"},
		{"/api/v1/analytics/trends?breakdown=" + strings.Repeat("x", 201), "invalid_breakdown"},
		{"/api/v1/analytics/funnels", "invalid_steps"},
		{"/api/v1/analytics/funnels?steps=a,,b", "invalid_steps"},
		{"/api/v1/analytics/funnels?steps=a,b,c,d,e,f,g,h,i", "invalid_steps"},
		{"/api/v1/analytics/retention?startEvent=", "invalid_event"},
		{"/api/v1/analytics/persons?limit=0", "invalid_limit"},
		{"/api/v1/analytics/persons?limit=201", "invalid_limit"},
		{"/api/v1/analytics/persons?limit=abc", "invalid_limit"},
		{"/api/v1/analytics/persons?search=" + strings.Repeat("x", 201), "invalid_search"},
		{"/api/v1/analytics/persons/" + strings.Repeat("x", 201), "invalid_id"},
		{"/api/v1/sessions?range=1y", "invalid_range"},
		{"/api/v1/sessions?limit=0", "invalid_limit"},
		{"/api/v1/sessions?errorsOnly=maybe", "invalid_errors_only"},
		{"/api/v1/sessions/%20", "invalid_id"},
	} {
		w, body := ts.do(http.MethodGet, tc.path, "", nil, cookies)
		if w.Code != http.StatusBadRequest || errorCodeOf(body) != tc.code {
			t.Fatalf("%s: status %d body %s, want 400 %s", tc.path, w.Code, w.Body.String(), tc.code)
		}
	}

	// Scopes on reads and deletes.
	readKey := createScopedKey(t, ts, cookies, "analytics-read", "events:read")
	writeKey := createScopedKey(t, ts, cookies, "analytics-write", "events:read", "events:write")
	wrongKey := createScopedKey(t, ts, cookies, "analytics-wrong", "domains:read")
	if w, _ := ts.do(http.MethodGet, "/api/v1/analytics/overview", "", bearer(readKey), nil); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("read key overview: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodGet, "/api/v1/analytics/overview", "", bearer(wrongKey), nil); w.Code != http.StatusForbidden || errorCodeOf(body) != "missing_scope" {
		t.Fatalf("wrong key overview: %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/sessions", "", bearer(readKey), nil); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("read key sessions: %d %s", w.Code, w.Body.String())
	}

	// Delete auth, role, and input validation.
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{"distinctId":"u_1"}`, nil, cookies); w.Code != http.StatusForbidden || errorCodeOf(body) != "csrf_failed" {
		t.Fatalf("delete without csrf: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{"distinctId":"u_1"}`, bearer(readKey), nil); w.Code != http.StatusForbidden || errorCodeOf(body) != "missing_scope" {
		t.Fatalf("delete read key: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{}`, bearer(writeKey), nil); w.Code != http.StatusBadRequest || errorCodeOf(body) != "invalid_distinct_id" {
		t.Fatalf("delete empty distinct id: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{bad`, bearer(writeKey), nil); w.Code != http.StatusBadRequest || errorCodeOf(body) != "invalid_json" {
		t.Fatalf("delete bad json: %d %s", w.Code, w.Body.String())
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{"distinctId":"u_1"}`, bearer(writeKey), nil); w.Code != http.StatusServiceUnavailable || errorCodeOf(body) != "telemetry_unavailable" {
		t.Fatalf("delete valid: %d %s", w.Code, w.Body.String())
	}

	// A workspace member passes project write but fails the owner/admin role gate.
	member, err := st.CreateUser(t.Context(), "member@example.com", "Member", "hash", "viewer")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE workspace_member SET role = 'member' WHERE workspace_id = 'ws_default' AND user_id = $1`, member.ID); err != nil {
		t.Fatal(err)
	}
	sessionToken := "member-session-token-1234567890"
	if _, err := st.CreateSession(t.Context(), member.ID, tokenHash(sessionToken), "member-csrf", time.Hour); err != nil {
		t.Fatal(err)
	}
	memberCookies := []*http.Cookie{
		{Name: sessionCookieName, Value: sessionToken},
		{Name: csrfCookieName, Value: "member-csrf"},
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/analytics/delete", `{"distinctId":"u_1"}`, map[string]string{
		"X-Crowsnest-CSRF": "member-csrf", "X-Crowsnest-Project": "proj_default",
	}, memberCookies); w.Code != http.StatusForbidden || errorCodeOf(body) != "forbidden" {
		t.Fatalf("delete member: %d %s", w.Code, w.Body.String())
	}
	_ = csrf
}

type replayMemoryBlobs struct {
	data          map[string][]byte
	deletedPrefix []string
	putKeys       []string
}

func (m *replayMemoryBlobs) Put(_ context.Context, key string, data []byte) error {
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	m.putKeys = append(m.putKeys, key)
	m.data[key] = append([]byte(nil), data...)
	return nil
}

func (m *replayMemoryBlobs) Get(_ context.Context, key string) ([]byte, error) {
	data, ok := m.data[key]
	if !ok {
		return nil, blobstore.ErrNotFound
	}
	return append([]byte(nil), data...), nil
}

func (m *replayMemoryBlobs) Delete(_ context.Context, key string) error {
	delete(m.data, key)
	return nil
}

func (m *replayMemoryBlobs) DeletePrefix(_ context.Context, prefix string) error {
	m.deletedPrefix = append(m.deletedPrefix, prefix)
	for key := range m.data {
		if strings.HasPrefix(key, prefix) {
			delete(m.data, key)
		}
	}
	return nil
}

func (m *replayMemoryBlobs) List(_ context.Context, prefix string) ([]string, error) {
	keys := []string{}
	for key := range m.data {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func TestReplayBlobStoreKeyLayoutAndPrefixRemoval(t *testing.T) {
	ctx := context.Background()
	blobs := &replayMemoryBlobs{}
	chunkA := []json.RawMessage{json.RawMessage(`{"type":4,"timestamp":1700000000000,"data":{"href":"https://shop.example/a"}}`)}
	chunkB := []json.RawMessage{json.RawMessage(`{"type":4,"timestamp":1700000001000,"data":{"href":"https://shop.example/b"}}`)}

	key, err := writeReplayChunkStore(ctx, blobs, "proj_default", "sess-1", "b", chunkB)
	if err != nil {
		t.Fatal(err)
	}
	if key != "replays/proj_default/sess-1/b.json.gz" {
		t.Fatalf("chunk key = %q", key)
	}
	if _, err := writeReplayChunkStore(ctx, blobs, "proj_default", "sess-1", "a", chunkA); err != nil {
		t.Fatal(err)
	}
	traversalKey, err := writeReplayChunkStore(ctx, blobs, "../escape", "../../sess", "../../chunk", chunkA)
	if err != nil {
		t.Fatal(err)
	}
	if traversalKey != "replays/..-escape/..-..-sess/..-..-chunk.json.gz" {
		t.Fatalf("sanitized key = %q", traversalKey)
	}
	if n := countReplayChunksStore(ctx, blobs, "proj_default", "sess-1"); n != 2 {
		t.Fatalf("chunk count = %d", n)
	}
	got, err := readReplayChunkEventsStore(ctx, blobs, "proj_default", "sess-1")
	if err != nil || len(got) != 2 {
		t.Fatalf("read events = %d, %v", len(got), err)
	}
	if missing, err := readReplayChunkEventsStore(ctx, blobs, "proj_default", "missing"); err != nil || missing != nil {
		t.Fatalf("missing session = %v, %v", missing, err)
	}
	if err := removeReplaySessionBlobsStore(ctx, blobs, "proj_default", "sess-1"); err != nil {
		t.Fatal(err)
	}
	if len(blobs.deletedPrefix) != 1 || blobs.deletedPrefix[0] != "replays/proj_default/sess-1/" {
		t.Fatalf("deleted prefixes = %v", blobs.deletedPrefix)
	}
	if _, err := blobs.Get(ctx, traversalKey); err != nil {
		t.Fatalf("unrelated session removed: %v", err)
	}
	if _, err := blobs.Get(ctx, key); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("session key still present: %v", err)
	}
	// Invalid ids are a no-op during removal.
	if err := removeReplaySessionBlobsStore(ctx, blobs, ".", "sess-1"); err != nil {
		t.Fatal(err)
	}
	if len(blobs.deletedPrefix) != 1 {
		t.Fatalf("invalid removal issued delete: %v", blobs.deletedPrefix)
	}
}

func TestReplayIngestHonorsDisabledSessionsModule(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	csrf := tenancyCSRF(cookies)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'sessions'`); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"X-Crowsnest-CSRF": csrf["X-Crowsnest-CSRF"], "X-Crowsnest-Project": "proj_default"}
	w, resp := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"replay-disabled","protocols":["replays"],"rateLimitPerMin":100}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	key := resp["secret"].(string)
	w, body := ts.do(http.MethodPost, "/s/", replayValidPayload, bearer(key), nil)
	if w.Code != http.StatusAccepted || body["accepted"] != float64(0) || body["dropped"] != float64(1) || body["reason"] != "sessions module disabled" {
		t.Fatalf("disabled sessions replay: %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/ingest-sources", "", nil, cookies); w.Code != http.StatusOK {
		t.Fatalf("flush ingest stats: %d %s", w.Code, w.Body.String())
	}
	var dropped int64
	var reason string
	if err := pool.QueryRow(t.Context(), `SELECT dropped_count, last_drop_reason FROM ingest_source_stats WHERE project_id = 'proj_default' AND source = 'replays'`).Scan(&dropped, &reason); err != nil || dropped == 0 || reason != "sessions module disabled" {
		t.Fatalf("replay drop stats: dropped=%d reason=%q err=%v", dropped, reason, err)
	}
}
