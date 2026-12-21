package work

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestNotifyDrainMatrix(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)

	var hits int
	var auth, path string
	var message map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		auth = r.Header.Get("Authorization")
		path = r.URL.EscapedPath()
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
			t.Errorf("decode matrix message: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"event_id":"$event:example.org"}`))
	}))
	defer srv.Close()

	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name:    "Matrix operations",
		Kind:    "matrix",
		Target:  srv.URL,
		Events:  []string{"down", "test"},
		Config:  json.RawMessage(`{"roomId":"!ops:example.org","accessToken":"matrix-token"}`),
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.QueueNotification(ctx, channel.ID, "Monitor down", "example.com is down", json.RawMessage(`{"test":true}`)); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st, AllowPrivate: true, SecretKey: "test-secret-key-at-least-32-chars-long!!"}
	if err := deps.notifyDrain(ctx, jobs.Job{}); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("matrix hits = %d, want 1", hits)
	}
	if auth != "Bearer matrix-token" {
		t.Fatalf("authorization = %q", auth)
	}
	if !strings.HasPrefix(path, "/_matrix/client/v3/rooms/%21ops:example.org/send/m.room.message/") {
		t.Fatalf("matrix path = %q", path)
	}
	if message["msgtype"] != "m.notice" || !strings.Contains(message["body"], "Monitor down") {
		t.Fatalf("matrix message = %#v", message)
	}
	var status, lastError string
	if err := db.QueryRow(ctx, `SELECT status, coalesce(last_error, '') FROM notifications WHERE channel_id = $1`, channel.ID).Scan(&status, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || lastError != "" {
		t.Fatalf("notification status/error = %s/%q, want sent with no error", status, lastError)
	}
}

func TestRetentionSweepPrunesAppEvents(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	st := store.New(db)
	if _, err := db.Exec(ctx, `
		INSERT INTO app_events (dedupe_scope, dedupe_id, ts, name, source) VALUES
		('retention-test', 'old', now() - interval '31 days', 'old', 'http'),
		('retention-test', 'recent', now(), 'recent', 'http')`); err != nil {
		t.Fatal(err)
	}
	settings, err := st.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.RetentionDays = 30
	if err := st.UpdateSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	if err := deps.retentionSweep(ctx, jobs.Job{}); err != nil {
		t.Fatal(err)
	}
	var total, recent int
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE name = 'recent') FROM app_events`).Scan(&total, &recent); err != nil {
		t.Fatal(err)
	}
	if total != 1 || recent != 1 {
		t.Fatalf("app_events after sweep: total=%d recent=%d, want 1/1", total, recent)
	}
}
