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
