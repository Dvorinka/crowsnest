package store

import (
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestMCPWriteRejectsOtherProject(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_default', 'Other', 'other');
		INSERT INTO monitors (id, name, type, target, interval_seconds, timeout_seconds, project_id) VALUES
			('mon_default', 'Default', 'http', 'https://default.example', 60, 5, 'proj_default'),
			('mon_other', 'Other', 'http', 'https://other.example', 60, 5, 'proj_other')`); err != nil {
		t.Fatal(err)
	}
	st := New(pool).ForProject(DefaultProjectID).ForWorkspace(DefaultWorkspaceID)
	input := MCPWriteInput{
		Actor: MCPWriteActor{Type: "api_key", ID: "key_test", UserID: "usr_test"},
		Tool:  MCPWritePauseMonitor, MonitorID: "mon_other", IdempotencyKey: "tenancy-pause", Confirm: true,
	}
	if _, err := st.ApplyMCPWrite(ctx, input); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project pause error = %v, want ErrNotFound", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM monitors WHERE id = 'mon_other'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "up" {
		t.Fatalf("cross-project monitor status = %q, want up", status)
	}
	for _, query := range []string{
		`SELECT count(*) FROM mcp_write_receipts`,
		`SELECT count(*) FROM events WHERE type = 'mcp.write'`,
	} {
		var count int
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("%s returned %d rows after rejected write", query, count)
		}
	}

	input.MonitorID = "mon_default"
	input.IdempotencyKey = "tenancy-pause-default"
	if _, err := st.ApplyMCPWrite(ctx, input); err != nil {
		t.Fatalf("default-project pause: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM monitors WHERE id = 'mon_default'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "paused" {
		t.Fatalf("default-project monitor status = %q, want paused", status)
	}
}
