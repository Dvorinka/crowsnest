package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestErrorKeysAndIssuesAPIWorkflow(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st}), pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Error DSN key lifecycle.
	w, body := ts.do(http.MethodPost, "/api/v1/error-keys", `{"rateLimitPerMin":250}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create error key: %d %s", w.Code, w.Body.String())
	}
	keyObj := body["key"].(map[string]any)
	keyID := keyObj["id"].(string)
	if keyObj["publicKey"] == "" || keyObj["dsnProjectId"].(float64) == 0 || keyObj["rateLimitPerMin"].(float64) != 250 {
		t.Fatalf("created key = %#v", keyObj)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/error-keys", "", nil, cookies)
	if w.Code != 200 || len(body["keys"].([]any)) != 1 {
		t.Fatalf("list keys: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/error-keys/"+keyID+"/rotate", "", write, cookies)
	if w.Code != 200 || body["key"].(map[string]any)["publicKey"] == keyObj["publicKey"] {
		t.Fatalf("rotate key: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/error-keys/"+keyID, `{"enabled":false,"rateLimitPerMin":50}`, write, cookies)
	if w.Code != 200 {
		t.Fatalf("update key: %d %s", w.Code, w.Body.String())
	}

	// Seed two issues and read them through the list, detail and events routes.
	now := time.Now().UTC()
	issue, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", OccurredAt: now, ReceivedAt: now,
		Level: "error", Release: "1.0.0", Environment: "prod", Message: "Checkout failed",
		GroupKey: "exc:checkout", GroupingVersion: 1, Title: "TypeError: Checkout failed", DistinctID: "u1",
		Tags: rawJSON(`{"service":"web"}`), Stacktrace: rawJSON(`[{"function":"pay","in_app":true}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", OccurredAt: now.Add(time.Minute), ReceivedAt: now.Add(time.Minute),
		Level: "warning", Release: "1.1.0", Environment: "staging", Message: "Slow query",
		GroupKey: "exc:slow", GroupingVersion: 1, Title: "Slow query", DistinctID: "u2",
	})
	if err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/issues", "", nil, cookies)
	if w.Code != 200 || len(body["issues"].([]any)) != 2 {
		t.Fatalf("list issues: %d %s", w.Code, w.Body.String())
	}
	// Viewer/read-only API key cannot mutate an issue.
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"reader","scopes":["monitors:read"]}`, write, cookies)
	reader := keyResp["token"].(string)
	w, _ = ts.do(http.MethodPatch, "/api/v1/issues/"+issue.ID, `{"status":"resolved"}`, map[string]string{"Authorization": "Bearer " + reader}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only key mutation status=%d", w.Code)
	}
	// Resolve through PATCH; a new event regresses the issue.
	w, body = ts.do(http.MethodPatch, "/api/v1/issues/"+issue.ID, `{"status":"resolved","resolvedInRelease":"1.2.0"}`, write, cookies)
	if w.Code != 200 || body["issue"].(map[string]any)["status"] != "resolved" {
		t.Fatalf("resolve issue: %d %s", w.Code, w.Body.String())
	}
	regressed, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "cccccccccccccccccccccccccccccccc", OccurredAt: now.Add(2 * time.Minute), ReceivedAt: now.Add(2 * time.Minute),
		Level: "error", Release: "1.2.0", Environment: "prod", Message: "Checkout failed",
		GroupKey: "exc:checkout", GroupingVersion: 1, Title: "TypeError: Checkout failed", DistinctID: "u3",
	})
	if err != nil || regressed.Status != "regressed" {
		t.Fatalf("regressed issue = %+v (%v)", regressed, err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/issues/"+issue.ID, "", nil, cookies)
	if w.Code != 200 || body["issue"].(map[string]any)["status"] != "regressed" || len(body["events"].([]any)) != 2 {
		t.Fatalf("issue detail: %d %s", w.Code, w.Body.String())
	}
	// Ignore until, then clear.
	until := now.Add(24 * time.Hour).Format(time.RFC3339)
	w, body = ts.do(http.MethodPatch, "/api/v1/issues/"+other.ID, `{"ignoreUntil":"`+until+`"}`, write, cookies)
	if w.Code != 200 || body["issue"].(map[string]any)["status"] != "ignored" {
		t.Fatalf("ignore issue: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/issues/"+other.ID+"/events", "", nil, cookies)
	if w.Code != 200 {
		t.Fatalf("issue events listing: %d %s", w.Code, w.Body.String())
	}
	// Release health endpoint.
	if _, _, err := st.EnsureRelease(ctx, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/releases", "", nil, cookies)
	if w.Code != 200 || len(body["releases"].([]any)) != 1 {
		t.Fatalf("releases: %d %s", w.Code, w.Body.String())
	}
	// Delete the key.
	w, _ = ts.do(http.MethodDelete, "/api/v1/error-keys/"+keyID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete key: %d %s", w.Code, w.Body.String())
	}
}

func rawJSON(s string) json.RawMessage { return json.RawMessage(s) }
