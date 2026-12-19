package api

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCreateWebSocketAndSMTPMonitors(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	headers := map[string]string{"X-Crowsnest-CSRF": cookieNamed(owner, csrfCookieName).Value}
	for _, tc := range []struct {
		kind   string
		target string
		want   int
	}{
		{"websocket", "wss://example.com/socket", 201},
		{"websocket", "https://example.com/socket", 400},
		{"smtp", "mail.example.com:587", 201},
		{"smtp", "mail.example.com:65536", 400},
	} {
		body := fmt.Sprintf(`{"name":"Protocol check","type":%q,"target":%q,"intervalSeconds":60}`, tc.kind, tc.target)
		w, _ := ts.do(http.MethodPost, "/api/v1/monitors", body, headers, owner)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d: %s", tc.kind, tc.target, w.Code, tc.want, w.Body)
		}
	}
}
