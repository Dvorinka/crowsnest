package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendHeraldContract(t *testing.T) {
	var (
		gotMethod  string
		gotPath    string
		gotAuth    string
		gotProject string
		gotIdem    string
		gotBody    map[string]any
		status     = http.StatusCreated
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotProject = r.Header.Get("Herald-Project")
		gotIdem = r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"id":"em_1","status":"queued"}`))
	}))
	defer srv.Close()

	sender := New("", "", srv.Client())
	ch := Channel{
		Kind:           "herald",
		Target:         srv.URL + "/",
		IdempotencyKey: "crowsnest-notif-42",
		Config:         json.RawMessage(`{"apiKey":"hk_secret_test_123","from":"Crowsnest <alerts@example.test>","to":["ops@example.test","oncall@example.test"],"project":"proj_ops"}`),
	}
	if err := sender.Send(t.Context(), ch, "API down", "Check failed twice.", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("send herald: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/emails" {
		t.Fatalf("request = %s %s, want POST /v1/emails", gotMethod, gotPath)
	}
	if gotAuth != "Bearer hk_secret_test_123" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotProject != "proj_ops" {
		t.Fatalf("Herald-Project = %q", gotProject)
	}
	if gotIdem != "crowsnest-notif-42" {
		t.Fatalf("Idempotency-Key = %q", gotIdem)
	}
	if gotBody["from"] != "Crowsnest <alerts@example.test>" || gotBody["subject"] != "API down" || gotBody["text"] != "Check failed twice." {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
	if html, _ := gotBody["html"].(string); !strings.Contains(html, "crowsnest") || !strings.Contains(html, "Check failed twice.") {
		t.Fatalf("expected Pennant HTML body, got %q", html)
	}
	to, _ := gotBody["to"].([]any)
	if len(to) != 2 || to[0] != "ops@example.test" || to[1] != "oncall@example.test" {
		t.Fatalf("unexpected recipients: %#v", gotBody["to"])
	}

	status = http.StatusUnprocessableEntity
	err := sender.Send(t.Context(), ch, "API down", "Retry.", json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "422") || strings.Contains(err.Error(), "hk_secret_test_123") {
		t.Fatalf("error = %v, want 422 without leaking apiKey", err)
	}
}

func TestValidateHeraldConfig(t *testing.T) {
	invalid := []string{
		``,
		`{}`,
		`{"apiKey":"hk_1","from":"bad","to":["a@example.test"]}`,
		`{"apiKey":"hk_1","from":"a@example.test","to":[]}`,
		`{"apiKey":"hk_1","from":"a@example.test","to":["not-an-email"]}`,
		`{"apiKey":"bad key","from":"a@example.test","to":["b@example.test"]}`,
		`{"apiKey":"hk_1","from":"a@example.test","to":["b@example.test"],"project":"bad\nproj"}`,
	}
	for _, raw := range invalid {
		if err := ValidateHeraldConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("ValidateHeraldConfig(%q) = nil, want error", raw)
		}
	}
	if err := ValidateHeraldConfig(json.RawMessage(`{"apiKey":"hk_1","from":"a@example.test","to":["b@example.test"]}`)); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}
