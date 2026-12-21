package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestCreateProtocolMonitors(t *testing.T) {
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
		{"postgres", "APP", 201},
		{"mysql", "APP", 201},
		{"redis", "CACHE_2", 201},
		{"postgres", "postgres://monitor:secret@example.com/app", 400},
		{"redis", "cache.example.com", 400},
		{"grpc", "grpcs://example.com:443/svc", 201},
		{"grpc", "https://example.com", 400},
		{"mqtt", "BROKER_2", 201},
		{"mqtt", "mqtts://probe:secret@example.com", 400},
	} {
		body := fmt.Sprintf(`{"name":"Protocol check","type":%q,"target":%q,"intervalSeconds":60}`, tc.kind, tc.target)
		w, _ := ts.do(http.MethodPost, "/api/v1/monitors", body, headers, owner)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d: %s", tc.kind, tc.target, w.Code, tc.want, w.Body)
		}
	}
}

func TestCheckMonitorNowQueuesJob(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'uptime'`); err != nil {
		t.Fatal(err)
	}
	q := jobs.NewQueue(pool)
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st, Queue: q})}
	cookies := setupOwner(t, ts)
	m, err := st.CreateMonitor(t.Context(), store.Monitor{
		Name: "Database check", Type: "postgres", Target: "APP", IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/monitors/"+m.ID+"/check", "", map[string]string{
		"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value,
	}, cookies)
	if w.Code != http.StatusAccepted {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	job, err := q.Claim(t.Context(), "test")
	if err != nil || job.Kind != "monitor.check" || !strings.Contains(string(job.Payload), m.ID) {
		t.Fatalf("unexpected job: %+v, %v", job, err)
	}
}
