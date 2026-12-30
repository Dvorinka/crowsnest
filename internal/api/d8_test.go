package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestBootstrapIncludesOneBootPayload(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES ('host_boot', 'proj_default', 'ent_boot', 'boot-node', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now())`); err != nil {
		t.Fatal(err)
	}
	w, body := ts.do(http.MethodGet, "/api/v1/bootstrap", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("bootstrap: status = %d body = %s", w.Code, w.Body.String())
	}
	for _, key := range []string{"user", "settings", "domains", "monitors", "incidents", "events", "hosts", "projectModules", "preferences", "health"} {
		if _, ok := body[key]; !ok {
			t.Errorf("bootstrap missing %q: %#v", key, body)
		}
	}
	hosts, _ := body["hosts"].([]any)
	if len(hosts) != 1 || hosts[0].(map[string]any)["id"] != "host_boot" {
		t.Errorf("bootstrap hosts = %#v, want host_boot", body["hosts"])
	}
	prefs, _ := body["preferences"].(map[string]any)
	if prefs["spacing"] != "comfortable" {
		t.Errorf("bootstrap preferences = %#v, want defaults", body["preferences"])
	}
	health, _ := body["health"].(map[string]any)
	if health["projectId"] != "proj_default" {
		t.Errorf("bootstrap health = %#v", body["health"])
	}
	modules, _ := body["projectModules"].([]any)
	if len(modules) == 0 {
		t.Error("bootstrap projectModules is empty")
	}
}

func TestChangeEventsStreamDeliversNewEvents(t *testing.T) {
	pool, _, ts, owner := newTenancyIsolationServer(t)
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/change-events/stream?environment=prod", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("X-Crowsnest-Project", "proj_default")
	for _, cookie := range owner {
		req.AddCookie(cookie)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("stream content type = %q", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	readEvent := func() (string, string) {
		t.Helper()
		event, data := "", ""
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data = strings.TrimPrefix(line, "data: ")
			case line == "":
				if event != "" || data != "" {
					return event, data
				}
			}
		}
		if err := scanner.Err(); err != nil {
			t.Fatalf("read stream: %v", err)
		}
		t.Fatal("stream ended before an event arrived")
		return "", ""
	}

	event, data := readEvent()
	if event != "connected" || !strings.Contains(data, `"projectId":"proj_default"`) {
		t.Fatalf("first stream event = %q %q, want connected for proj_default", event, data)
	}

	// A different environment is filtered out; the matching event is delivered.
	ent := entity.New(pool)
	streamCtx := store.WithProject(t.Context(), "proj_default")
	if _, err := ent.RecordChangeEvent(streamCtx, entity.ChangeInput{Kind: "deploy", Title: "dev deploy", Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ent.RecordChangeEvent(streamCtx, entity.ChangeInput{Kind: "deploy", Title: "prod deploy", Environment: "prod", Version: "v1"}); err != nil {
		t.Fatal(err)
	}

	event, data = readEvent()
	if event != "change" || !strings.Contains(data, "prod deploy") || !strings.Contains(data, `"environment":"prod"`) {
		t.Fatalf("change event = %q %q, want prod deploy", event, data)
	}
	if strings.Contains(data, "dev deploy") {
		t.Errorf("stream leaked filtered dev event: %s", data)
	}
}

func TestChangeEventsStreamRejectsInvalidSince(t *testing.T) {
	_, _, ts, owner := newTenancyIsolationServer(t)
	w, body := ts.do(http.MethodGet, "/api/v1/change-events/stream?since=not-a-time", "", map[string]string{"Accept": "text/event-stream"}, owner)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid since status = %d body = %s, want 400", w.Code, w.Body.String())
	}
	if errorString(body) != "invalid_since" {
		t.Errorf("error = %#v, want invalid_since", body)
	}
}
