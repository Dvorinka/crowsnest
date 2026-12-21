package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestApplyMCPWriteConcurrentRetryIsIdempotent(t *testing.T) {
	pool := testdb.New(t)
	st := New(pool)
	ctx := context.Background()
	monitor, err := st.CreateMonitor(ctx, Monitor{Name: "Concurrent", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	input := MCPWriteInput{
		Actor: MCPWriteActor{Type: "api_key", ID: "key-concurrent", UserID: "usr-concurrent"},
		Tool:  MCPWritePauseMonitor, IdempotencyKey: "same-concurrent-key", MonitorID: monitor.ID, Confirm: true,
	}
	const callers = 8
	type outcome struct {
		output MCPWriteOutput
		err    error
	}
	start := make(chan struct{})
	outcomes := make(chan outcome, callers)
	for i := 0; i < callers; i++ {
		go func() {
			<-start
			output, err := st.ApplyMCPWrite(ctx, input)
			outcomes <- outcome{output: output, err: err}
		}()
	}
	close(start)
	replayed := 0
	for i := 0; i < callers; i++ {
		outcome := <-outcomes
		if outcome.err != nil {
			t.Fatalf("concurrent write: %v", outcome.err)
		}
		var result map[string]any
		if err := json.Unmarshal(outcome.output.Result, &result); err != nil {
			t.Fatal(err)
		}
		if result["replayed"] == true {
			replayed++
		}
	}
	if replayed != callers-1 {
		t.Fatalf("replayed responses = %d, want %d", replayed, callers-1)
	}
	var receipts, audit int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_write_receipts), (SELECT count(*) FROM events WHERE type = 'mcp.write')`).Scan(&receipts, &audit); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 || audit != 1 {
		t.Fatalf("concurrent retries wrote receipts/audit %d/%d, want 1/1", receipts, audit)
	}
	paused, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil || paused.Status != "paused" {
		t.Fatalf("concurrent pause state: %+v, %v", paused, err)
	}
}
