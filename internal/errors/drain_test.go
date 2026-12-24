package errors

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestDrainerStoresEventReleaseChangeAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Now().UTC()
	payload := json.RawMessage(`{"event_id":"abcdef0123456789abcdef0123456789","timestamp":1766577600,"release":"web@1.0.0","environment":"prod","level":"error","message":"Checkout failed","platform":"javascript","tags":{"service":"web"},"user":{"id":"user-1"},"request":{"headers":{"Authorization":"Bearer secret-value"}},"exception":{"values":[{"type":"TypeError","value":"cannot read total","stacktrace":{"frames":[{"function":"pay","filename":"src/cart.js","in_app":true}]}}]}}`)
	rec := SentryRecord{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "event", EventID: "abcdef0123456789abcdef0123456789", ReceivedAt: now, Payload: payload}
	if err := sp.Append(rec); err != nil {
		t.Fatal(err)
	}
	// Replaying the same event ID must not create another issue event.
	if err := sp.Append(rec); err != nil {
		t.Fatal(err)
	}
	session := SentryRecord{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "session", ReceivedAt: now,
		Payload: json.RawMessage(`{"sid":"sess-1","did":"user-1","status":"crashed","started":"2026-12-24T10:00:00Z","attrs":{"release":"web@1.0.0","environment":"prod"}}`)}
	if err := sp.Append(session); err != nil {
		t.Fatal(err)
	}
	d := &Drainer{Store: st, Entities: entity.New(pool)}
	n, err := d.DrainAll(ctx, sp)
	if err != nil || n != 3 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	issues, _, err := st.ListIssues(ctx, store.IssueFilter{})
	if err != nil || len(issues) != 1 || issues[0].EventCount != 1 || issues[0].UserCount != 1 {
		t.Fatalf("issues = %+v (%v)", issues, err)
	}
	events, err := st.ListErrorEvents(ctx, issues[0].ID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %d (%v)", len(events), err)
	}
	if !strings.Contains(string(events[0].Stacktrace), "cart.js") || strings.Contains(string(events[0].Payload), "secret-value") {
		t.Fatalf("event = %+v payload=%s", events[0], events[0].Payload)
	}
	rels, err := st.ListReleases(ctx)
	if err != nil || len(rels) != 1 || rels[0].Version != "web@1.0.0" {
		t.Fatalf("releases = %+v (%v)", rels, err)
	}
	health, err := st.ReleaseHealth(ctx, "web@1.0.0")
	if err != nil || health.Sessions != 1 || health.CrashedSessions != 1 || health.TotalUsers != 1 || health.CrashedUsers != 1 {
		t.Fatalf("health = %+v (%v)", health, err)
	}
	var changes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_events WHERE project_id = $1 AND kind = 'deploy' AND version = 'web@1.0.0'`, store.DefaultProjectID).Scan(&changes); err != nil || changes != 1 {
		t.Fatalf("release change events = %d (%v)", changes, err)
	}
	var leaked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM error_events WHERE payload::text LIKE '%secret-value%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("secret leaked to error_events = %d (%v)", leaked, err)
	}
}

func TestDrainerProjectScope(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	// Insert a second workspace and project directly.
	var ws, proj string
	if err := pool.QueryRow(ctx, `INSERT INTO workspace (id, name, slug) VALUES ('ws_other', 'Other', 'other') RETURNING id`).Scan(&ws); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_other', 'Other', 'other') RETURNING id`).Scan(&proj); err != nil {
		t.Fatal(err)
	}
	_ = ws
	_ = proj
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Now().UTC()
	if err := sp.Append(SentryRecord{ProjectID: "proj_other", WorkspaceID: "ws_other", Kind: "event", EventID: "11111111111111111111111111111111", ReceivedAt: now,
		Payload: json.RawMessage(`{"event_id":"11111111111111111111111111111111","message":"Other project error","level":"error"}`)}); err != nil {
		t.Fatal(err)
	}
	d := &Drainer{Store: st}
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	var otherIssues, defaultIssues int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM issues WHERE project_id = 'proj_other'`).Scan(&otherIssues); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM issues WHERE project_id = $1`, store.DefaultProjectID).Scan(&defaultIssues); err != nil {
		t.Fatal(err)
	}
	if otherIssues != 1 || defaultIssues != 0 {
		t.Fatalf("scoped issues other=%d default=%d", otherIssues, defaultIssues)
	}
}
