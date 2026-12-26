package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestVersionedJSONGETsReturnETagAnd304(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	w, body := ts.do(http.MethodGet, "/api/v1/domains", "", nil, cookies)
	if w.Code != http.StatusOK || len(body["domains"].([]any)) != 0 {
		t.Fatalf("initial domains: %d %s", w.Code, w.Body.String())
	}
	etag := w.Header().Get("ETag")
	if !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("ETag = %q", etag)
	}
	if w.Header().Get("Cache-Control") != "private, no-cache" || !strings.Contains(strings.Join(w.Header().Values("Vary"), ", "), "X-Crowsnest-Project") {
		t.Fatalf("cache headers = %v", w.Header())
	}

	w2, _ := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"If-None-Match": etag}, cookies)
	if w2.Code != http.StatusNotModified || w2.Body.Len() != 0 {
		t.Fatalf("conditional GET = %d body=%q", w2.Code, w2.Body.String())
	}
	if w2.Header().Get("ETag") != etag {
		t.Fatalf("304 ETag = %q, want %q", w2.Header().Get("ETag"), etag)
	}
	w3, _ := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"If-None-Match": "W/" + etag}, cookies)
	if w3.Code != http.StatusNotModified {
		t.Fatalf("weak comparator conditional GET = %d", w3.Code)
	}

	// A mutation changes the representation and therefore the ETag.
	w4, _ := ts.do(http.MethodPost, "/api/v1/domains", `{"input":"etag.example"}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w4.Code != http.StatusCreated {
		t.Fatalf("create domain = %d %s", w4.Code, w4.Body.String())
	}
	w5, body5 := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"If-None-Match": etag}, cookies)
	if w5.Code != http.StatusOK || len(body5["domains"].([]any)) != 1 {
		t.Fatalf("changed GET = %d %s", w5.Code, w5.Body.String())
	}
	if w5.Header().Get("ETag") == etag {
		t.Fatal("ETag did not change after mutation")
	}
	// Mutations never carry an ETag.
	if w4.Header().Get("ETag") != "" {
		t.Fatalf("mutation ETag = %q", w4.Header().Get("ETag"))
	}
}

func TestETagVariesByProjectSelection(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	_ = pool
	wA, _ := ts.do(http.MethodGet, "/api/v1/domains", "", tenancyProjectHeader("proj_default"), cookies)
	wB, _ := ts.do(http.MethodGet, "/api/v1/domains", "", tenancyProjectHeader("proj_b"), cookies)
	if wA.Code != http.StatusOK || wB.Code != http.StatusOK {
		t.Fatalf("domain reads = %d/%d", wA.Code, wB.Code)
	}
	if wA.Header().Get("ETag") == wB.Header().Get("ETag") {
		t.Fatal("different projects returned the same ETag")
	}
	wA2, _ := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"X-Crowsnest-Project": "proj_default", "If-None-Match": wA.Header().Get("ETag")}, cookies)
	if wA2.Code != http.StatusNotModified {
		t.Fatalf("project A conditional GET = %d", wA2.Code)
	}
	wB2, _ := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"X-Crowsnest-Project": "proj_b", "If-None-Match": wA.Header().Get("ETag")}, cookies)
	if wB2.Code != http.StatusOK {
		t.Fatalf("project B with A's ETag = %d, want 200", wB2.Code)
	}
}
