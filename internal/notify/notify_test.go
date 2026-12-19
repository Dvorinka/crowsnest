package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateQuietHours(t *testing.T) {
	valid := json.RawMessage(`{"enabled":true,"start":"22:00","end":"07:00","timezone":"Europe/Prague"}`)
	if err := ValidateQuietHours(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"enabled":true,"start":"22:00"}`,
		`{"enabled":true,"start":"25:00","end":"07:00"}`,
		`{"enabled":true,"start":"22:00","end":"22:00"}`,
		`{"enabled":true,"start":"22:00","end":"07:00","timezone":"Mars/Olympus"}`,
		`{"enabled":true,"start":"22:00","end":"07:00","typo":true}`,
	} {
		if err := ValidateQuietHours(json.RawMessage(raw)); err == nil {
			t.Fatalf("ValidateQuietHours(%s) unexpectedly succeeded", raw)
		}
	}
}

func TestValidateProviderConfig(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"provider":"slack"}`, `{"provider":"telegram","chatId":"42"}`,
		`{"provider":"pushover","token":"t","user":"u"}`, `{"provider":"ntfy"}`,
	} {
		if err := ValidateProviderConfig(json.RawMessage(raw)); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{
		`{"provider":"matrix"}`, `{"provider":"telegram"}`, `{"provider":"pushover","token":"t"}`,
	} {
		if err := ValidateProviderConfig(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s unexpectedly valid", raw)
		}
	}
}

func TestSendShapesProviderPayloads(t *testing.T) {
	cases := []struct {
		name     string
		config   string
		wantIn   string
		wantHead string
	}{
		{"slack", `{"provider":"slack"}`, `"text":"Down\n\nbody"`, ""},
		{"discord", `{"provider":"discord"}`, `"content":"Down`, ""},
		{"teams", `{"provider":"teams"}`, `"MessageCard"`, ""},
		{"telegram", `{"provider":"telegram","chatId":"42"}`, `"chat_id":"42"`, ""},
		{"gotify", `{"provider":"gotify"}`, `"priority":5`, ""},
		{"ntfy", `{"provider":"ntfy"}`, "Down\n\nbody", "Title"},
		{"pushover", `{"provider":"pushover","token":"tok","user":"usr"}`, "token=tok&user=usr", ""},
		{"generic", `{}`, `"subject":"Down"`, "X-Crowsnest-Signature"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody, gotHeader string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				gotBody = string(b)
				if tc.wantHead != "" {
					gotHeader = r.Header.Get(tc.wantHead)
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()
			sender := New("", "test-secret-key-at-least-32-chars-long!!", srv.Client())
			ch := Channel{Kind: "webhook", Target: srv.URL, Config: json.RawMessage(tc.config)}
			if err := sender.Send(context.Background(), ch, "Down", "body", json.RawMessage(`{"x":1}`)); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(gotBody, tc.wantIn) {
				t.Fatalf("body %q does not contain %q", gotBody, tc.wantIn)
			}
			if tc.wantHead == "Title" && gotHeader != "Down" {
				t.Fatalf("Title header = %q, want Down", gotHeader)
			}
			if tc.wantHead == "X-Crowsnest-Signature" && gotHeader == "" {
				t.Fatal("generic webhook must be signed")
			}
		})
	}
}

func TestValidateMatrixConfig(t *testing.T) {
	valid := json.RawMessage(`{"roomId":"!room:example.org","accessToken":"matrix-token"}`)
	if err := ValidateMatrixConfig(valid); err != nil {
		t.Fatalf("valid matrix config: %v", err)
	}
	if err := ValidateChannelConfig("matrix", valid); err != nil {
		t.Fatalf("valid channel matrix config: %v", err)
	}
	for _, raw := range []string{
		`{"roomId":"!room:example.org"}`,
		`{"accessToken":"matrix-token"}`,
		`{"roomId":"#alias:example.org","accessToken":"matrix-token"}`,
		`{"roomId":"!white space","accessToken":"matrix-token"}`,
		`{"roomId":"!room:example.org","accessToken":"bad token"}`,
		`{"roomId":"!room:example.org","accessToken":"token\u0007"}`,
	} {
		if err := ValidateMatrixConfig(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s unexpectedly valid", raw)
		}
	}
}

func TestSendMatrixMessage(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode matrix body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event_id":"$event:example.org"}`))
	}))
	defer srv.Close()
	sender := New("", "", srv.Client())
	ch := Channel{
		Kind:   "matrix",
		Target: srv.URL + "/",
		Config: json.RawMessage(`{"roomId":"!room:example.org","accessToken":"matrix-token"}`),
	}
	if err := sender.Send(context.Background(), ch, "Monitor down", "example.com is down", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPut {
		t.Fatalf("method = %s, want PUT", gotMethod)
	}
	prefix := "/_matrix/client/v3/rooms/%21room:example.org/send/m.room.message/"
	if !strings.HasPrefix(gotPath, prefix) || len(strings.TrimPrefix(gotPath, prefix)) == 0 {
		t.Fatalf("path = %q, want transaction below %q", gotPath, prefix)
	}
	if gotAuth != "Bearer matrix-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotBody["msgtype"] != "m.notice" || gotBody["body"] != "Monitor down\n\nexample.com is down" {
		t.Fatalf("matrix body = %#v", gotBody)
	}
}

func TestMatrixEndpointRejectsUncleanTargets(t *testing.T) {
	for _, target := range []string{
		"https://user@matrix.example.org",
		"https://matrix.example.org/?token=secret",
		"https://matrix.example.org/#fragment",
		"https://:443",
		"ftp://matrix.example.org",
	} {
		if endpoint, err := matrixEndpoint(target, "!room:example.org"); err == nil {
			t.Fatalf("matrixEndpoint(%q) = %q, want error", target, endpoint)
		}
	}
	endpoint, err := matrixEndpoint("https://matrix.example.org/", "!room:example.org")
	if err != nil || !strings.HasPrefix(endpoint, "https://matrix.example.org/_matrix/client/v3/rooms/%21room:example.org/send/m.room.message/") {
		t.Fatalf("clean endpoint = %q, err = %v", endpoint, err)
	}
}

func TestQuietDelayCrossesMidnight(t *testing.T) {
	raw := json.RawMessage(`{"enabled":true,"start":"22:00","end":"07:00","timezone":"UTC"}`)
	inside := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	if got := QuietDelay(raw, inside); got != 7*time.Hour+30*time.Minute {
		t.Fatalf("inside delay %s", got)
	}
	outside := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if got := QuietDelay(raw, outside); got != 0 {
		t.Fatalf("outside delay %s", got)
	}
}
