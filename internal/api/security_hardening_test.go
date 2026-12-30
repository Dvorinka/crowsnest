package api

import (
	"net/http"
	"testing"
)

func TestSafeOIDCNextRejectsExternalAndMalformedRedirects(t *testing.T) {
	cases := map[string]string{
		"":                                      "/",
		"/":                                     "/",
		"/settings?tab=runtime":                 "/settings?tab=runtime",
		"https://evil.example/x":                "/",
		"http://evil.example":                   "/",
		"//evil.example/x":                      "/",
		"/\\evil.example":                       "/",
		"/ok\r\nLocation: https://evil.example": "/",
		"javascript:alert(1)":                   "/",
		"relative/path":                         "/",
	}
	for in, want := range cases {
		if got := safeOIDCNext(in); got != want {
			t.Errorf("safeOIDCNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPublicStatusUnlockAndSubscribeAreRateLimited(t *testing.T) {
	statusUnlockLimiter.reset()
	statusSubscribeLimiter.reset()
	statusSubscribeEmailLimiter.reset()
	t.Cleanup(func() {
		statusUnlockLimiter.reset()
		statusSubscribeLimiter.reset()
		statusSubscribeEmailLimiter.reset()
	})
	_, _, ts, cookies := newTenancyIsolationServer(t)
	write := statusPageMutationHeaders(cookies, "proj_default")
	if w, _ := ts.do(http.MethodPut, "/api/v1/status-pages/rl",
		`{"title":"Rate limit","groups":[{"name":"Web","monitorIds":["mon_a"]}],"password":"s3cret-pass"}`, write, cookies); w.Code != http.StatusOK {
		t.Fatalf("create protected page = %d %s", w.Code, w.Body.String())
	}
	for i := 0; i < 10; i++ {
		w, _ := ts.do(http.MethodPost, "/api/v1/public/status/rl/unlock", `{"password":"wrong-pass"}`, nil, nil)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unlock attempt %d = %d, want 401", i+1, w.Code)
		}
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/public/status/rl/unlock", `{"password":"wrong-pass"}`, nil, nil); w.Code != http.StatusTooManyRequests || errorString(body) != "rate_limited" {
		t.Fatalf("11th unlock attempt = %d %s, want 429 rate_limited", w.Code, w.Body.String())
	}

	// Subscribe: three requests for one email are allowed; the fourth is 429.
	if w, _ := ts.do(http.MethodPut, "/api/v1/status-pages/rl2",
		`{"title":"Open","groups":[{"name":"Web","monitorIds":["mon_a"]}]}`, write, cookies); w.Code != http.StatusOK {
		t.Fatalf("create open page = %d %s", w.Code, w.Body.String())
	}
	for i := 0; i < 3; i++ {
		if w, _ := ts.do(http.MethodPost, "/api/v1/public/status/rl2/subscribe", `{"email":"bomb@example.test"}`, nil, nil); w.Code != http.StatusOK {
			t.Fatalf("subscribe request %d = %d %s", i+1, w.Code, w.Body.String())
		}
	}
	if w, body := ts.do(http.MethodPost, "/api/v1/public/status/rl2/subscribe", `{"email":"bomb@example.test"}`, nil, nil); w.Code != http.StatusTooManyRequests || errorString(body) != "rate_limited" {
		t.Fatalf("4th subscribe = %d %s, want 429 rate_limited", w.Code, w.Body.String())
	}
}
