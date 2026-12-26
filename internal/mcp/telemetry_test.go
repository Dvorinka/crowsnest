package mcp

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestMCPTelemetryToolsHandleDisabledAndUnconfigured(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool).RequireProject()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	s := &server{store: st, access: Access{Read: true, Telemetry: tel}}
	_, res, err := s.searchTraces(ctx, nil, telemetrySearchInput{Query: "service:api"})
	if err != nil || res["available"].(bool) {
		t.Fatalf("expected clean unavailable response: %+v err=%v", res, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'logs',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	_, lres, err := s.searchLogs(ctx, nil, telemetrySearchInput{Query: "level:error"})
	if err != nil || lres["available"].(bool) {
		t.Fatalf("expected clean ClickHouse unavailable response: %+v err=%v", lres, err)
	}
}

func TestMCPSightlineAndAcknowledgeIncident(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool).RequireProject()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_mcp_sl', 'mcp-sl@example.com', 'MCP Operator', 'x', 'owner')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO monitors (id, name, type, target, interval_seconds, timeout_seconds, project_id) VALUES ('mon_mcp_sl', 'MCP API', 'http', 'https://api.example.test', 60, 5, 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO incidents (id, monitor_id, title, state, project_id) VALUES ('inc_mcp_sl', 'mon_mcp_sl', 'API down', 'open', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	enableProjectModules(t, st, "uptime")
	s := &server{
		store: st,
		access: Access{
			Read: true, Write: true, WorkspaceRole: "owner",
			Actor: store.MCPWriteActor{Type: "api_key", ID: "key_mcp_sl", UserID: "usr_mcp_sl"},
		},
	}

	_, sl, err := s.getSightline(ctx, nil, getSightlineInput{ID: "inc_mcp_sl"})
	if err != nil {
		t.Fatalf("getSightline: %v", err)
	}
	for _, key := range []string{"confidence", "summaryEn", "summaryCs", "layers", "ruledOut"} {
		if _, ok := sl[key]; !ok {
			t.Fatalf("missing key %q in getSightline response: %+v", key, sl)
		}
	}
	if _, got, err := s.getIncident(ctx, nil, getIncidentInput{ID: "inc_mcp_sl"}); err != nil {
		t.Fatalf("getIncident: %v", err)
	} else if sm, ok := got["sightline"].(map[string]any); !ok || sm["ruledOut"] == nil {
		t.Fatalf("expected getIncident to attach sightline with ruledOut, got %+v", got["sightline"])
	}

	_, ack1, err := s.acknowledgeIncident(ctx, nil, acknowledgeIncidentInput{ID: "inc_mcp_sl", IdempotencyKey: "ack-key-1"})
	if err != nil {
		t.Fatalf("acknowledgeIncident first: %v", err)
	}
	if ack1["changed"] != true || ack1["replayed"] != false {
		t.Fatalf("unexpected first ack result: %+v", ack1)
	}
	_, ack2, err := s.acknowledgeIncident(ctx, nil, acknowledgeIncidentInput{ID: "inc_mcp_sl", IdempotencyKey: "ack-key-1"})
	if err != nil {
		t.Fatalf("acknowledgeIncident replay: %v", err)
	}
	if ack2["replayed"] != true {
		t.Fatalf("expected replayed=true, got %+v", ack2)
	}
	if _, _, err := s.acknowledgeIncident(ctx, nil, acknowledgeIncidentInput{ID: "other_inc", IdempotencyKey: "ack-key-1"}); err == nil {
		t.Fatalf("expected error reusing idempotency key for a different incident")
	}
}
