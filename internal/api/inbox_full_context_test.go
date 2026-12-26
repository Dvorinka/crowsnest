package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestInboxConversationExposesStoredFullContext(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ts.engine = New(Deps{DB: pool, Store: st, AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default','inbox',true,'{}'::jsonb,90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations",
		`{"message":"Checkout broke","email":"alice@example.test","externalId":"ext-alice","url":"https://shop.example/checkout","sessionId":"s-1"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create conversation: %d %s", w.Code, w.Body.String())
	}
	convID := body["conversation"].(map[string]any)["id"].(string)

	// Lite responses stay unchanged until Full context has been stored.
	w, body = ts.do(http.MethodGet, "/api/v1/conversations/"+convID, "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get lite conversation: %d %s", w.Code, w.Body.String())
	}
	if _, ok := body["fullContext"]; ok {
		t.Fatalf("unexpected fullContext before snapshot: %s", w.Body.String())
	}

	full := map[string]any{
		"windowStart": "2026-12-25T11:55:00Z",
		"windowEnd":   "2026-12-25T12:00:00Z",
		"logs":        []any{map[string]any{"body": "failed request", "severity": "ERROR"}},
		"traces":      []any{map[string]any{"traceId": "t-1", "error": true}},
		"issues":      []any{map[string]any{"traceId": "t-1", "message": "payment declined"}},
		"events":      []any{map[string]any{"name": "checkout_failed"}},
	}
	scoped := st.ForProject("proj_default")
	writeCtx := store.WithProject(ctx, "proj_default")
	if _, err := scoped.UpdateConversationContext(writeCtx, convID, map[string]any{"fullContext": full}); err != nil {
		t.Fatal(err)
	}

	w, body = ts.do(http.MethodGet, "/api/v1/conversations/"+convID, "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get full conversation: %d %s", w.Code, w.Body.String())
	}
	got, ok := body["fullContext"].(map[string]any)
	if !ok {
		t.Fatalf("missing fullContext on conversation detail: %s", w.Body.String())
	}
	if len(got["logs"].([]any)) != 1 || len(got["traces"].([]any)) != 1 || len(got["issues"].([]any)) != 1 || len(got["events"].([]any)) != 1 {
		t.Fatalf("fullContext = %#v", got)
	}
	// Lite keys remain intact alongside the nested snapshot.
	ctxMap := body["conversation"].(map[string]any)["context"].(map[string]any)
	if ctxMap["url"] != "https://shop.example/checkout" || ctxMap["sessionId"] != "s-1" {
		t.Fatalf("lite context lost: %#v", ctxMap)
	}

	w, body = ts.do(http.MethodGet, "/api/v1/conversations/"+convID+"/context", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get context: %d %s", w.Code, w.Body.String())
	}
	if got, ok := body["fullContext"].(map[string]any); !ok || len(got["traces"].([]any)) != 1 {
		t.Fatalf("context endpoint fullContext = %#v raw=%s", body["fullContext"], w.Body.String())
	}
	raw, _ := json.Marshal(body["fullContext"])
	if len(raw) == 0 {
		t.Fatal("empty fullContext response")
	}
}
