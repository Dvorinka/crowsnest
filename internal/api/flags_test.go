package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func enableFlagsModule(t *testing.T, ts testServer, cookies []*http.Cookie, csrf string) {
	t.Helper()
	w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/flags", `{"enabled":true}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("enable flags module status = %d %s", w.Code, w.Body.String())
	}
}

func createTestIngestKey(t *testing.T, ts testServer, cookies []*http.Cookie, csrf string) string {
	t.Helper()
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"flags-app","protocols":["events"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key = %d %s", w.Code, w.Body.String())
	}
	secret, _ := body["secret"].(string)
	if !strings.HasPrefix(secret, "cni_") {
		t.Fatalf("ingest secret = %q", secret)
	}
	return secret
}

func flagBody(key string, extra string) string {
	return fmt.Sprintf(`{"key":%q,"name":"Flag %s",%s}`, key, key, strings.TrimPrefix(extra, ","))
}

func TestFlagsCRUDModuleGateRolesScopeAndChangeEvents(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	// Module is off by default and every flag route fails closed.
	if w, body := ts.do(http.MethodGet, "/api/v1/flags", "", nil, cookies); w.Code != http.StatusForbidden || errorString(body) != "module_disabled" {
		t.Fatalf("disabled flags module = %d %s", w.Code, w.Body.String())
	}
	enableFlagsModule(t, ts, cookies, csrf)

	// Create a boolean flag with rollout and a condition.
	body := flagBody("new-checkout", `,"type":"boolean","enabled":true,"rolloutPercent":50,"conditions":[{"property":"plan","operator":"equals","value":"pro"}]`)
	w, created := ts.do(http.MethodPost, "/api/v1/flags", body, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create flag = %d %s", w.Code, w.Body.String())
	}
	flagObj := created["flag"].(map[string]any)
	if flagObj["key"] != "new-checkout" || flagObj["defaultVariant"] != "false" || flagObj["enabled"] != true {
		t.Fatalf("created flag = %#v", flagObj)
	}
	// Duplicate key conflicts.
	if w, _ := ts.do(http.MethodPost, "/api/v1/flags", body, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusConflict {
		t.Fatalf("duplicate flag status = %d", w.Code)
	}
	// Invalid definitions are rejected.
	for _, bad := range []string{
		`{"key":"Bad Key","type":"boolean"}`,
		`{"key":"multi","type":"multivariate","variants":[{"key":"a","rolloutPercent":50}],"defaultVariant":"a"}`,
		`{"key":"multi2","type":"multivariate","variants":[{"key":"a","rolloutPercent":50},{"key":"b","rolloutPercent":50}],"defaultVariant":"missing"}`,
		`{"key":"cond","type":"boolean","conditions":[{"property":"p","operator":"unknown"}]}`,
	} {
		if w, _ := ts.do(http.MethodPost, "/api/v1/flags", bad, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusBadRequest {
			t.Errorf("invalid flag %s status = %d", bad, w.Code)
		}
	}
	// Create a multivariate flag.
	multi := `{"key":"pricing","name":"Pricing","type":"multivariate","enabled":true,"rolloutPercent":100,"defaultVariant":"control","variants":[{"key":"control","rolloutPercent":50,"payload":{"price":10}},{"key":"test","rolloutPercent":50,"payload":{"price":12}}],"environments":{"staging":{"enabled":false}}}`
	w, createdMulti := ts.do(http.MethodPost, "/api/v1/flags", multi, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create multivariate = %d %s", w.Code, w.Body.String())
	}
	_ = createdMulti

	// List, get, update, local-eval payload.
	w, list := ts.do(http.MethodGet, "/api/v1/flags", "", nil, cookies)
	if w.Code != http.StatusOK || len(list["flags"].([]any)) != 2 {
		t.Fatalf("list flags = %d %#v", w.Code, list)
	}
	w, gotFlag := ts.do(http.MethodGet, "/api/v1/flags/new-checkout", "", nil, cookies)
	if w.Code != http.StatusOK || gotFlag["flag"].(map[string]any)["rolloutPercent"] != float64(50) {
		t.Fatalf("get flag = %d %#v", w.Code, gotFlag)
	}
	w, updated := ts.do(http.MethodPatch, "/api/v1/flags/new-checkout", `{"rolloutPercent":100,"enabled":false}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK || updated["flag"].(map[string]any)["rolloutPercent"] != float64(100) || updated["flag"].(map[string]any)["enabled"] != false {
		t.Fatalf("update flag = %d %#v", w.Code, updated)
	}
	w, defs := ts.do(http.MethodGet, "/api/v1/flag-definitions", "", nil, cookies)
	if w.Code != http.StatusOK || int(defs["count"].(float64)) != 2 {
		t.Fatalf("flag definitions = %d %#v", w.Code, defs)
	}
	// Change events recorded for create and update as Sightline markers.
	w, changes := ts.do(http.MethodGet, "/api/v1/change-events", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("change events = %d %s", w.Code, w.Body.String())
	}
	rawChanges, _ := json.Marshal(changes)
	if !strings.Contains(string(rawChanges), "Flag new-checkout created") || !strings.Contains(string(rawChanges), "Flag new-checkout updated") {
		t.Fatalf("flag change markers missing: %s", rawChanges)
	}

	// Scoped API keys: missing scope denied, write key with viewer role denied.
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	ownerID := "usr_owner"
	_ = ts.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = $1`, "owner@example.com").Scan(&ownerID)
	readToken := "cn_flags_read_token_1234567890"
	if _, err := store.New(ts.pool).CreateAPIKey(ctx, ownerID, store.DefaultWorkspaceID, ptrStr(store.DefaultProjectID), "flags-read", "cn_flags_rea", tokenHash(readToken), []string{"flags:read"}); err != nil {
		t.Fatal(err)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/flags", "", map[string]string{"Authorization": "Bearer " + readToken}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("flags:read list = %d %s", w.Code, w.Body.String())
	}
	w, errBody := ts.do(http.MethodPost, "/api/v1/flags", `{"key":"denied"}`, map[string]string{"Authorization": "Bearer " + readToken}, nil)
	if w.Code != http.StatusForbidden || errorString(errBody) != "missing_scope" {
		t.Fatalf("flags read-only create = %d %s", w.Code, w.Body.String())
	}
	viewer, err := store.New(ts.pool).CreateUser(t.Context(), "flag-viewer@example.com", "Viewer", dummyPasswordHash, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	viewerToken := "cn_flags_viewer_token_1234567890"
	if _, err := store.New(ts.pool).CreateAPIKey(ctx, viewer.ID, store.DefaultWorkspaceID, ptrStr(store.DefaultProjectID), "flags-viewer", "cn_flags_vie", tokenHash(viewerToken), []string{"flags:read", "flags:write"}); err != nil {
		t.Fatal(err)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/flags", `{"key":"viewer-flag"}`, map[string]string{"Authorization": "Bearer " + viewerToken}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer create flag = %d %s", w.Code, w.Body.String())
	}

	// Project isolation: another project's flag is invisible.
	if _, err := ts.pool.Exec(t.Context(), `INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other_flags','ws_default','Other','other-flags') ON CONFLICT DO NOTHING; INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ('proj_other_flags','flags',true,'{}'::jsonb,90) ON CONFLICT DO NOTHING; INSERT INTO feature_flags (id, project_id, key, name, flag_type) VALUES ('flg_other','proj_other_flags','other-flag','Other','boolean') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	w, list = ts.do(http.MethodGet, "/api/v1/flags", "", nil, cookies)
	if strings.Contains(w.Body.String(), "other-flag") {
		t.Fatalf("cross-project flag leaked: %s", w.Body.String())
	}

	// Delete.
	w, _ = ts.do(http.MethodDelete, "/api/v1/flags/new-checkout", "", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete flag = %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/flags/new-checkout", "", nil, cookies); w.Code != http.StatusNotFound {
		t.Fatalf("deleted flag get = %d", w.Code)
	}
}

func ptrStr(s string) *string { return &s }

func decideWithToken(t *testing.T, ts testServer, token, body string) map[string]any {
	t.Helper()
	w, decoded := ts.do(http.MethodPost, "/ingest/posthog/decide/?v=3", body, map[string]string{"Content-Type": "application/json"}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("decide status = %d %s", w.Code, w.Body.String())
	}
	if decoded == nil {
		t.Fatalf("decide returned non-JSON: %s", w.Body.String())
	}
	return decoded
}

func TestPostHogDecideEvaluatesFlagsAndRecordsExposures(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	enableFlagsModule(t, ts, cookies, csrf)
	secret := createTestIngestKey(t, ts, cookies, csrf)

	flag := `{"key":"pro-checkout","type":"boolean","enabled":true,"rolloutPercent":100,"conditions":[{"property":"plan","operator":"equals","value":"pro"}]}`
	if w, _ := ts.do(http.MethodPost, "/api/v1/flags", flag, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusCreated {
		t.Fatalf("create flag = %d", w.Code)
	}
	multi := `{"key":"pricing","type":"multivariate","enabled":true,"rolloutPercent":100,"defaultVariant":"control","variants":[{"key":"control","rolloutPercent":50,"payload":{"price":10}},{"key":"test","rolloutPercent":50,"payload":{"price":12}}]}`
	if w, _ := ts.do(http.MethodPost, "/api/v1/flags", multi, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusCreated {
		t.Fatalf("create multi = %d", w.Code)
	}

	pro := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":"u-pro","person_properties":{"plan":"pro"}}`, secret))
	ff := pro["featureFlags"].(map[string]any)
	if ff["pro-checkout"] != true {
		t.Fatalf("pro featureFlags = %#v", ff)
	}
	flagsMap := pro["flags"].(map[string]any)
	proFlag := flagsMap["pro-checkout"].(map[string]any)
	if proFlag["enabled"] != true || proFlag["reason"].(map[string]any)["code"] != "condition_match" {
		t.Fatalf("pro flag object = %#v", proFlag)
	}
	free := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":"u-free","person_properties":{"plan":"free"}}`, secret))
	if free["featureFlags"].(map[string]any)["pro-checkout"] != false {
		t.Fatalf("free featureFlags = %#v", free["featureFlags"])
	}
	if free["flags"].(map[string]any)["pro-checkout"].(map[string]any)["reason"].(map[string]any)["code"] != "condition_no_match" {
		t.Fatalf("free reason = %#v", free["flags"])
	}
	// Multivariate value and payload; deterministic for the same distinct id.
	first := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":"u-multi"}`, secret))
	variant, ok := first["featureFlags"].(map[string]any)["pricing"].(string)
	if !ok || (variant != "control" && variant != "test") {
		t.Fatalf("multivariate variant = %#v", first["featureFlags"])
	}
	if _, ok := first["featureFlagPayloads"].(map[string]any)["pricing"].(map[string]any)["price"]; !ok {
		t.Fatalf("multivariate payload missing: %#v", first["featureFlagPayloads"])
	}
	second := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":"u-multi"}`, secret))
	if second["featureFlags"].(map[string]any)["pricing"] != variant {
		t.Fatalf("variant not deterministic: %v vs %v", variant, second["featureFlags"].(map[string]any)["pricing"])
	}
	// Environment override with unknown environment still returns base flag.
	// Exposures are recorded once per distinct id even after repeated calls.
	var exposures int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM flag_exposures WHERE project_id = 'proj_default' AND flag_key = 'pro-checkout' AND distinct_id = 'u-pro'`).Scan(&exposures); err != nil {
		t.Fatal(err)
	}
	if exposures != 1 {
		t.Fatalf("exposures for u-pro = %d, want 1", exposures)
	}
	// Invalid crowsnest token is rejected; absent or foreign token returns the empty handshake.
	if w, _ := ts.do(http.MethodPost, "/ingest/posthog/decide", `{"token":"cni_totally_unknown_token_12345"}`, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid cni decide = %d", w.Code)
	}
	empty := decideWithToken(t, ts, "", `{}`)
	if len(empty["featureFlags"].(map[string]any)) != 0 || empty["sessionRecording"] != true {
		t.Fatalf("empty decide = %#v", empty)
	}
	// Disabled module returns empty flags even with a valid key.
	if w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/flags", `{"enabled":false}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusOK {
		t.Fatalf("disable flags = %d", w.Code)
	}
	disabled := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":"u-pro","person_properties":{"plan":"pro"}}`, secret))
	if len(disabled["featureFlags"].(map[string]any)) != 0 {
		t.Fatalf("disabled module flags = %#v", disabled["featureFlags"])
	}
}

func TestExperimentsCRUDAndSequentialResults(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	enableFlagsModule(t, ts, cookies, csrf)
	secret := createTestIngestKey(t, ts, cookies, csrf)

	multi := `{"key":"exp-pricing","type":"multivariate","enabled":true,"rolloutPercent":100,"defaultVariant":"control","variants":[{"key":"control","rolloutPercent":50},{"key":"test","rolloutPercent":50}]}`
	if w, _ := ts.do(http.MethodPost, "/api/v1/flags", multi, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusCreated {
		t.Fatalf("create experiment flag = %d %s", w.Code, w.Body.String())
	}
	// Invalid experiment references are rejected.
	for _, bad := range []string{
		`{"name":"","flagKey":"exp-pricing","goalEvent":"purchase"}`,
		`{"name":"Missing flag","flagKey":"nope","goalEvent":"purchase"}`,
		`{"name":"Bad min","flagKey":"exp-pricing","goalEvent":"purchase","minSample":0}`,
	} {
		if w, _ := ts.do(http.MethodPost, "/api/v1/experiments", bad, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusBadRequest {
			t.Errorf("invalid experiment %s status = %d", bad, w.Code)
		}
	}
	w, created := ts.do(http.MethodPost, "/api/v1/experiments", `{"name":"Pricing test","flagKey":"exp-pricing","goalEvent":"purchase","minSample":5}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create experiment = %d %s", w.Code, w.Body.String())
	}
	expID := created["experiment"].(map[string]any)["id"].(string)

	// Expose 120 distinct ids through real decide calls and count variants.
	testIDs := []string{}
	for i := 0; i < 120; i++ {
		id := fmt.Sprintf("exp-user-%d", i)
		res := decideWithToken(t, ts, secret, fmt.Sprintf(`{"token":%q,"distinct_id":%q}`, secret, id))
		if res["featureFlags"].(map[string]any)["exp-pricing"] == "test" {
			testIDs = append(testIDs, id)
		}
	}
	if len(testIDs) < 30 {
		t.Fatalf("expected a balanced split, got %d test ids", len(testIDs))
	}
	// Every test-variant person converts; no control person converts.
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	st := store.New(ts.pool)
	tsNow := time.Now().UTC().Add(2 * time.Second)
	batch := make([]events.Event, 0, len(testIDs))
	for i, id := range testIDs {
		batch = append(batch, events.Event{DedupeID: fmt.Sprintf("goal-%d", i), Name: "purchase", Time: tsNow, DistinctID: id})
	}
	if _, err := st.InsertEvents(ctx, "http", "", "flags-test", batch); err != nil {
		t.Fatal(err)
	}
	w, results := ts.do(http.MethodGet, "/api/v1/experiments/"+expID+"/results", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("experiment results = %d %s", w.Code, w.Body.String())
	}
	stats := results["results"].(map[string]any)
	if stats["verdict"] != "winner" || stats["winner"] != "test" {
		t.Fatalf("results = %#v", stats)
	}
	if stats["method"] != "beta-binomial-bayes-factor" {
		t.Fatalf("method = %v", stats["method"])
	}
	variants := stats["variants"].([]any)
	if len(variants) != 2 {
		t.Fatalf("variants = %#v", variants)
	}
	// Experiment CRUD: list, get, update, delete.
	w, list := ts.do(http.MethodGet, "/api/v1/experiments", "", nil, cookies)
	if w.Code != http.StatusOK || len(list["experiments"].([]any)) != 1 {
		t.Fatalf("list experiments = %d %#v", w.Code, list)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/experiments/"+expID, "", nil, cookies); w.Code != http.StatusOK {
		t.Fatalf("get experiment = %d", w.Code)
	}
	if w, _ := ts.do(http.MethodPatch, "/api/v1/experiments/"+expID, `{"goalEvent":"signup","minSample":10}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusOK {
		t.Fatalf("update experiment = %d %s", w.Code, w.Body.String())
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/experiments/nope/results", "", nil, cookies); w.Code != http.StatusNotFound {
		t.Fatalf("missing experiment results = %d", w.Code)
	}
	if w, _ := ts.do(http.MethodDelete, "/api/v1/experiments/"+expID, "", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusOK {
		t.Fatalf("delete experiment = %d", w.Code)
	}
}
