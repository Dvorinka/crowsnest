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

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func TestMattermostAndGoogleChatSendTextWebhook(t *testing.T) {
	var gotPath, gotType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		gotType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	client := safenet.HTTPClient(true, 5*time.Second)
	sender := New("", "secret", client)
	for _, tc := range []struct {
		kind string
		path string
	}{
		{"mattermost", "/hooks/abc123"},
		{"googlechat", "/v1/spaces/AAAA/messages?key=k&token=t"},
	} {
		gotPath, gotType, gotBody = "", "", ""
		err := sender.Send(context.Background(), Channel{
			Kind: tc.kind, Target: srv.URL + tc.path, IdempotencyKey: "test-" + tc.kind,
		}, "Monitor down", "API is down\nhttps://watch.example.test", json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("%s send: %v", tc.kind, err)
		}
		if gotPath != tc.path {
			t.Errorf("%s path = %q, want %q", tc.kind, gotPath, tc.path)
		}
		if !strings.HasPrefix(gotType, "application/json") {
			t.Errorf("%s content-type = %q, want application/json", tc.kind, gotType)
		}
		var payload map[string]string
		if err := json.Unmarshal([]byte(gotBody), &payload); err != nil {
			t.Fatalf("%s body not JSON: %q", tc.kind, gotBody)
		}
		if payload["text"] != "Monitor down\n\nAPI is down\nhttps://watch.example.test" {
			t.Errorf("%s text payload = %q", tc.kind, payload["text"])
		}
	}
}

func TestMattermostAndGoogleChatErrorsAndSafenetBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	sender := New("", "secret", safenet.HTTPClient(true, 5*time.Second))
	for _, kind := range []string{"mattermost", "googlechat"} {
		err := sender.Send(context.Background(), Channel{Kind: kind, Target: srv.URL}, "S", "B", nil)
		if err == nil || !strings.Contains(err.Error(), "webhook returned HTTP 500") {
			t.Fatalf("%s non-2xx error = %v", kind, err)
		}
		// Loopback is blocked by default safenet policy.
		blocked := New("", "secret", safenet.HTTPClient(false, 2*time.Second))
		err = blocked.Send(context.Background(), Channel{Kind: kind, Target: srv.URL}, "S", "B", nil)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
			t.Fatalf("%s safenet block error = %v", kind, err)
		}
		// Config cannot smuggle a secret into the stored channel.
		if err := ValidateChannelConfig(kind, json.RawMessage(`{"accessToken":"secret"}`)); err == nil {
			t.Fatalf("%s accepted unexpected secret config", kind)
		}
		if err := ValidateChannelConfig(kind, json.RawMessage(`{}`)); err != nil {
			t.Fatalf("%s rejected empty config: %v", kind, err)
		}
	}
}
