package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestPostHogCaptureV1Endpoint(t *testing.T) {
	pool, st, _, cookies := newTenancyIsolationServer(t)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st})}
	w, created := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Capture v1","protocols":["events"],"rateLimitPerMin":100}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := created["secret"].(string)
	payload := `{"created_at":"2026-12-22T12:00:00Z","batch":[{"event":"sdk.contract","uuid":"v1-api-ok","distinct_id":"install-1","timestamp":"2026-12-22T11:59:59Z","options":{},"properties":{"contract":"posthog-node"}},{"event":"","uuid":"v1-api-drop","distinct_id":"install-1","options":{},"properties":{}}]}`
	w, _ = ts.do(http.MethodPost, "/ingest/posthog/i/v1/analytics/events", payload, map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("capture v1: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"v1-api-ok":{"result":"ok"`) || !strings.Contains(body, `"v1-api-drop":{"result":"drop"`) {
		t.Fatalf("capture v1 results: %s", body)
	}
	w, eventsList := ts.do(http.MethodGet, "/api/v1/events?name=sdk.contract", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK || len(eventsList["events"].([]any)) != 1 {
		t.Fatalf("stored capture v1 event: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/ingest/posthog/i/v1/analytics/events", `{"created_at":"2026-12-22T12:00:00Z","batch":[{"event":"","uuid":"v1-only-drop","distinct_id":"install-1","options":{},"properties":{}}]}`, map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"v1-only-drop":{"result":"drop"`) {
		t.Fatalf("all-dropped capture v1 should still use the v1 result contract: %d %s", w.Code, w.Body.String())
	}
}

func TestIngestFoundationKeysSpoolWebhooksMeasuresAndRoles(t *testing.T) {
	pool, st, _, cookies := newTenancyIsolationServer(t)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	projAHdr := map[string]string{"X-Crowsnest-Project": "proj_default", "X-Crowsnest-CSRF": csrf}
	projBHdr := map[string]string{"X-Crowsnest-Project": "proj_b", "X-Crowsnest-CSRF": csrf}

	// Wire a real disk spooler onto a second engine sharing the same DB.
	spDir := t.TempDir()
	sp, err := spool.Open(spDir, 64<<10)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	spooler := NewEventSpooler(sp, st, nil)
	tsSpool := testServer{t: t, engine: New(Deps{DB: pool, Store: st, Spooler: spooler})}

	// 1. Create a cni_ ingest key with events + webhook protocols and tight rate limit.
	w, created := tsSpool.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"App ingest","protocols":["events","webhook"],"rateLimitPerMin":2}`, projAHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := created["secret"].(string)
	keyObj := created["key"].(map[string]any)
	keyID := keyObj["id"].(string)
	if !strings.HasPrefix(secret, "cni_") {
		t.Fatalf("expected cni_ secret, got %q", secret)
	}

	// Cross-project rotate/revoke must return 404.
	w, _ = tsSpool.do(http.MethodPost, "/api/v1/ingest-keys/"+keyID+"/rotate", "", projBHdr, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project rotate: %d %s, want 404", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodDelete, "/api/v1/ingest-keys/"+keyID, "", projBHdr, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project revoke: %d %s, want 404", w.Code, w.Body.String())
	}

	// 2. PostHog capture accepts cni_ key and writes durably into the spool.
	phBody := `{"api_key":"` + secret + `","batch":[{"uuid":"ph_1","event":"order.paid","distinct_id":"cust_1","properties":{"email":"alice@example.com","amount":42,"customSecretField":"top-secret-val"}}]}`
	w, _ = tsSpool.do(http.MethodPost, "/ingest/posthog/batch", phBody, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("posthog ingest: %d %s", w.Code, w.Body.String())
	}
	if err := spooler.Flush(t.Context()); err != nil {
		t.Fatalf("flush spool: %v", err)
	}

	// 3. Generic webhook mapping CRUD + cross-project key denial + dotted path ingest.
	w, wm := tsSpool.do(http.MethodPost, "/api/v1/webhook-mappings", `{"name":"Stripe","slug":"stripe-hook","eventField":"meta.type","distinctField":"meta.userId","timeField":"meta.ts"}`, projAHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create webhook mapping: %d %s", w.Code, w.Body.String())
	}
	wmID := wm["id"].(string)

	// Second project key cannot post into proj_default's webhook mapping.
	w, keyBCreated := tsSpool.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Proj B hook","protocols":["webhook"],"rateLimitPerMin":100}`, projBHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create proj_b key: %d %s", w.Code, w.Body.String())
	}
	secretB := keyBCreated["secret"].(string)
	w, _ = tsSpool.do(http.MethodPost, "/ingest/webhook/stripe-hook", `{"meta":{"type":"invoice.paid","userId":"u_9"}}`, map[string]string{"Authorization": "Bearer " + secretB}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-project webhook ingest: %d %s, want 403", w.Code, w.Body.String())
	}

	// Valid webhook ingest with proj_default key succeeds.
	w, _ = tsSpool.do(http.MethodPost, "/ingest/webhook/stripe-hook", `{"id":"wh_1","meta":{"type":"invoice.paid","userId":"u_9"},"amount":99}`, map[string]string{"Authorization": "Bearer " + secret}, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("webhook ingest: %d %s", w.Code, w.Body.String())
	}
	if err := spooler.Flush(t.Context()); err != nil {
		t.Fatalf("flush webhook spool: %v", err)
	}

	// 4. Rate limit on cni_ key (limit=2 already consumed by ph_1 + wh_1).
	w, _ = tsSpool.do(http.MethodPost, "/ingest/webhook/stripe-hook", `{"id":"wh_2","meta":{"type":"invoice.paid","userId":"u_9"}}`, map[string]string{"Authorization": "Bearer " + secret}, nil)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit expected 429, got %d %s", w.Code, w.Body.String())
	}

	// Disabling webhook mapping returns 404.
	w, _ = tsSpool.do(http.MethodPatch, "/api/v1/webhook-mappings/"+wmID, `{"enabled":false}`, projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("disable webhook mapping: %d %s", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodPost, "/ingest/webhook/stripe-hook", `{"meta":{"type":"invoice.paid"}}`, map[string]string{"Authorization": "Bearer " + secret}, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled webhook expected 404, got %d %s", w.Code, w.Body.String())
	}

	// 5. Rotate key immediately invalidates old secret.
	w, rot := tsSpool.do(http.MethodPost, "/api/v1/ingest-keys/"+keyID+"/rotate", "", projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate key: %d %s", w.Code, w.Body.String())
	}
	newSecret := rot["secret"].(string)
	if newSecret == secret {
		t.Fatal("rotate returned same secret")
	}
	w, _ = tsSpool.do(http.MethodPost, "/ingest/posthog/batch", `{"api_key":"`+secret+`","batch":[{"uuid":"ph_old","event":"x"}]}`, nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("old rotated secret should 401, got %d %s", w.Code, w.Body.String())
	}

	// 6. Revoke key rejects immediately.
	w, _ = tsSpool.do(http.MethodDelete, "/api/v1/ingest-keys/"+keyID, "", projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("revoke key: %d %s", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodPost, "/ingest/posthog/batch", `{"api_key":"`+newSecret+`","batch":[{"uuid":"ph_rev","event":"x"}]}`, nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked secret should 401, got %d %s", w.Code, w.Body.String())
	}

	// 7. Per-project field roles mask custom personal field and annotate money role.
	w, _ = tsSpool.do(http.MethodPut, "/api/v1/events/field-roles/customSecretField", `{"role":"personal"}`, projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("put personal role: %d %s", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodPut, "/api/v1/events/field-roles/amount", `{"role":"money"}`, projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("put money role: %d %s", w.Code, w.Body.String())
	}
	w, evList := tsSpool.do(http.MethodGet, "/api/v1/events?name=order.paid", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list events: %d %s", w.Code, w.Body.String())
	}
	evs := evList["events"].([]any)
	if len(evs) != 1 {
		t.Fatalf("expected 1 order.paid event, got %d", len(evs))
	}
	props := evs[0].(map[string]any)["properties"].(map[string]any)
	if props["customSecretField"] != "(hidden)" || props["email"] != "(hidden)" {
		t.Fatalf("expected personal fields hidden, got %#v", props)
	}
	w, schema := tsSpool.do(http.MethodGet, "/api/v1/events/schema?hours=24", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("event schema: %d %s", w.Code, w.Body.String())
	}
	foundMoney, foundPersonal := false, false
	for _, raw := range schema["fields"].([]any) {
		f := raw.(map[string]any)
		if f["key"] == "amount" && f["role"] == "money" {
			foundMoney = true
		}
		if f["key"] == "customSecretField" && f["role"] == "personal" && f["sensitive"] == true {
			foundPersonal = true
		}
	}
	if !foundMoney || !foundPersonal {
		t.Fatalf("expected money and personal roles in schema: foundMoney=%v foundPersonal=%v", foundMoney, foundPersonal)
	}

	// Clearing role back to default removes override.
	w, _ = tsSpool.do(http.MethodPut, "/api/v1/events/field-roles/amount", `{"role":"default"}`, projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("clear field role: %d %s", w.Code, w.Body.String())
	}
	w, rolesList := tsSpool.do(http.MethodGet, "/api/v1/events/field-roles", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list field roles: %d %s", w.Code, w.Body.String())
	}
	if len(rolesList["roles"].([]any)) != 1 {
		t.Fatalf("expected 1 remaining role override, got %#v", rolesList)
	}

	// 8. Saved measures CRUD and project isolation.
	w, msr := tsSpool.do(http.MethodPost, "/api/v1/events/measures", `{"name":"Revenue","event":"order.paid","measure":"sum","field":"amount","groupBy":"","where":[]}`, projAHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create saved measure: %d %s", w.Code, w.Body.String())
	}
	msrID := msr["id"].(string)
	w, msrB := tsSpool.do(http.MethodGet, "/api/v1/events/measures", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(msrB["measures"].([]any)) != 0 {
		t.Fatalf("proj_b saw proj_default saved measure: %d %#v", w.Code, msrB)
	}
	w, _ = tsSpool.do(http.MethodDelete, "/api/v1/events/measures/"+msrID, "", projBHdr, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project measure delete: %d, want 404", w.Code)
	}
	w, _ = tsSpool.do(http.MethodDelete, "/api/v1/events/measures/"+msrID, "", projAHdr, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete saved measure: %d %s", w.Code, w.Body.String())
	}

	// 9. Sources endpoint reports counters and spool stats.
	w, srcResp := tsSpool.do(http.MethodGet, "/api/v1/ingest-sources", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("ingest sources: %d %s", w.Code, w.Body.String())
	}
	if _, ok := srcResp["spool"].(map[string]any); !ok {
		t.Fatalf("expected spool status in ingest-sources: %#v", srcResp)
	}

	// 10. Prometheus /metrics exposes spool and ingest counters.
	w, metricsKey := tsSpool.do(http.MethodPost, "/api/v1/api-keys", `{"name":"Scraper","scopes":["metrics:read"]}`, projAHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create metrics key: %d %s", w.Code, w.Body.String())
	}
	scraperToken := metricsKey["token"].(string)
	rec, _ := tsSpool.do(http.MethodGet, "/metrics", "", map[string]string{"Authorization": "Bearer " + scraperToken}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics: %d %s", rec.Code, rec.Body.String())
	}
	metricsBody := rec.Body.String()
	if !strings.Contains(metricsBody, "crowsnest_spool_accepted_total") || !strings.Contains(metricsBody, "crowsnest_ingest_accepted_total") {
		t.Fatalf("missing spool/ingest metrics in:\n%s", metricsBody)
	}

	// 11. Spool full returns 429 spool_full + Retry-After.
	tinySpool, err := spool.Open(t.TempDir(), 40)
	if err != nil {
		t.Fatal(err)
	}
	defer tinySpool.Close()
	tsFull := testServer{t: t, engine: New(Deps{DB: pool, Store: st, Spooler: NewEventSpooler(tinySpool, st, nil)})}
	w, fullKey := tsFull.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Full test","protocols":["events"],"rateLimitPerMin":1000}`, projAHdr, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create full key: %d %s", w.Code, w.Body.String())
	}
	w, _ = tsFull.do(http.MethodPost, "/ingest/posthog/batch", `{"api_key":"`+fullKey["secret"].(string)+`","batch":[{"uuid":"f1","event":"overflow"}]}`, nil, nil)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After on full spool, got %d %s hdr=%q", w.Code, w.Body.String(), w.Header().Get("Retry-After"))
	}

	// 12. Native POST /api/v1/events accepts cni_ events keys while keeping control-plane GET closed.
	fullSecret := fullKey["secret"].(string)
	w, _ = tsSpool.do(http.MethodPost, "/api/v1/events", `{"events":[{"id":"nat_cni_1","name":"order.native","distinctId":"u_nat","properties":{"ok":true}}]}`, map[string]string{"Authorization": "Bearer " + fullSecret}, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/events with cni_ events key: %d %s, want 202", w.Code, w.Body.String())
	}
	if err := spooler.Flush(t.Context()); err != nil {
		t.Fatalf("flush native cni spool: %v", err)
	}
	w, _ = tsSpool.do(http.MethodPost, "/api/v1/events", `{"events":[{"id":"nat_wh_deny","name":"denied"}]}`, map[string]string{"Authorization": "Bearer " + secretB}, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "missing_scope") {
		t.Fatalf("POST /api/v1/events with webhook-only cni_ key: %d %s, want 403 missing_scope", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodGet, "/api/v1/events", "", map[string]string{"Authorization": "Bearer " + fullSecret}, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/events with cni_ key: %d %s, want 401", w.Code, w.Body.String())
	}
	w, _ = tsSpool.do(http.MethodGet, "/api/v1/ingest-sources", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"source":"http"`) {
		t.Fatalf("expected http source stats after native cni_ ingest: %d %s", w.Code, w.Body.String())
	}

	// 13. NewIngestOnly mounts ingest routes (including cni_ POST /api/v1/events) but omits control-plane /api/v1/domains.
	ioSrv := testServer{t: t, engine: NewIngestOnly(Deps{DB: pool, Store: st, Spooler: spooler})}
	w, _ = ioSrv.do(http.MethodGet, "/healthz", "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ingest-only healthz: %d", w.Code)
	}
	w, _ = ioSrv.do(http.MethodPost, "/api/v1/events", `{"events":[{"id":"nat_io_1","name":"order.native"}]}`, map[string]string{"Authorization": "Bearer " + fullSecret}, nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("ingest-only POST /api/v1/events with cni_ key: %d %s, want 202", w.Code, w.Body.String())
	}
	w, _ = ioSrv.do(http.MethodGet, "/api/v1/domains", "", nil, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("ingest-only should not expose /api/v1/domains, got %d", w.Code)
	}
	_ = testdb.New
}
