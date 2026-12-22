package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func dashboardTestEngine() *httptest.Server {
	files := fstest.MapFS{
		"index.html":    {Data: []byte("<html>shell</html>")},
		"favicon.svg":   {Data: []byte("<svg/>")},
		"assets/app.js": {Data: []byte("js")},
	}
	return httptest.NewServer(New(Deps{WebFS: files}))
}

func TestDashboardServesPageRoutesWithDots(t *testing.T) {
	ts := dashboardTestEngine()
	defer ts.Close()
	cases := []struct {
		path     string
		accept   string
		wantCode int
		wantBody string
	}{
		{"/domains/example.com", "text/html,application/xhtml+xml", http.StatusOK, "shell"},
		{"/monitors/mon_123", "text/html", http.StatusOK, "shell"},
		{"/metrics", "text/html", http.StatusOK, "shell"},
		{"/metrics", "text/plain", http.StatusUnauthorized, "metrics requires an API key"},
		{"/assets/missing.js", "text/html", http.StatusNotFound, "not_found"},
		{"/missing.png", "image/avif,image/webp,*/*", http.StatusNotFound, "not_found"},
		{"/api/v1/nope", "application/json", http.StatusNotFound, "not_found"},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+tc.path, nil)
		req.Header.Set("Accept", tc.accept)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body := make([]byte, 4096)
		n, _ := resp.Body.Read(body)
		resp.Body.Close()
		got := string(body[:n])
		if resp.StatusCode != tc.wantCode || len(got) < len(tc.wantBody) || !contains(got, tc.wantBody) {
			t.Errorf("%s: got %d %q, want %d containing %q", tc.path, resp.StatusCode, got, tc.wantCode, tc.wantBody)
		}
	}
	resp, err := http.Get(ts.URL + "/favicon.ico")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/favicon.ico: got %d, want 200 with the app mark", resp.StatusCode)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
