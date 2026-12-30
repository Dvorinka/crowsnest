package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMattermostAndGoogleChatChannelCreateAndConfirmedTest(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	var lastPath, lastBody string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	ts.engine = New(Deps{DB: pool, Store: st, AllowPrivate: true, Log: slog.Default()})
	write := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}

	for _, tc := range []struct {
		kind string
		path string
	}{
		{"mattermost", "/hooks/mattermost-test"},
		{"googlechat", "/v1/spaces/AAAA/messages?key=k&token=t"},
	} {
		body := `{"name":"` + tc.kind + ` ops","kind":"` + tc.kind + `","target":"` + target.URL + tc.path + `","events":["down","test"]}`
		w, resp := ts.do(http.MethodPost, "/api/v1/notification-channels", body, write, cookies)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("%s create channel = %d %s", tc.kind, w.Code, w.Body.String())
		}
		channel, _ := resp["channel"].(map[string]any)
		id, _ := channel["id"].(string)
		if id == "" || channel["kind"] != tc.kind {
			t.Fatalf("%s create response = %s", tc.kind, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%s create response leaked config: %s", tc.kind, w.Body.String())
		}
		// Confirmed test path delivers synchronously and reports success.
		tw, tresp := ts.do(http.MethodPost, "/api/v1/notification-channels/"+id+"/test", `{"confirm":true}`, write, cookies)
		if tw.Code != http.StatusOK || tresp["ok"] != true || tresp["delivered"] != true || tresp["confirmed"] != true {
			t.Fatalf("%s confirmed test = %d %s", tc.kind, tw.Code, tw.Body.String())
		}
		if lastPath != strings.SplitN(tc.path, "?", 2)[0] {
			t.Fatalf("%s delivered path = %q, want %q", tc.kind, lastPath, tc.path)
		}
		var payload map[string]string
		if err := json.Unmarshal([]byte(lastBody), &payload); err != nil || !strings.Contains(payload["text"], "crowsnest test notification") {
			t.Fatalf("%s delivered payload = %q err=%v", tc.kind, lastBody, err)
		}
		// Config is not needed; a non-empty config is rejected instead of storing secrets.
		badW, _ := ts.do(http.MethodPost, "/api/v1/notification-channels", `{"name":"bad","kind":"`+tc.kind+`","target":"`+target.URL+`","events":["down"],"config":{"secret":"value"}}`, write, cookies)
		if badW.Code != http.StatusBadRequest {
			t.Fatalf("%s channel with secret config = %d, want 400", tc.kind, badW.Code)
		}
	}
	// Invalid target is rejected.
	w, _ := ts.do(http.MethodPost, "/api/v1/notification-channels", `{"name":"bad","kind":"mattermost","target":"ftp://example.com","events":["down"]}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad mattermost target = %d, want 400", w.Code)
	}
}
