package store

import (
	"context"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestCheckRollupHandlesNullAndMixedLatency(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.New(t))
	monitor, err := s.CreateMonitor(ctx, Monitor{
		Name: "rollup target", Type: "tcp", Target: "example.com:443",
		IntervalSeconds: 60, TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	latencies := []*int{nil, intPtr(100), intPtr(200), nil}
	for i, latency := range latencies {
		status := "up"
		if latency == nil {
			status = "down"
		}
		result, err := s.InsertCheckResult(ctx, CheckResult{MonitorID: monitor.ID, Status: status, LatencyMS: latency})
		if err != nil {
			t.Fatalf("insert check %d: %v", i, err)
		}
		if err := s.AddCheckRollup(ctx, result); err != nil {
			t.Fatalf("add rollup %d: %v", i, err)
		}
	}
	rollups, err := s.RollupsSince(ctx, monitor.ID, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("list rollups: %v", err)
	}
	if len(rollups) != 1 {
		t.Fatalf("got %d rollup rows, want 1", len(rollups))
	}
	rollup := rollups[0]
	if rollup.Total != 4 || rollup.Up != 2 || rollup.Down != 2 {
		t.Fatalf("counts = total %d up %d down %d, want 4/2/2", rollup.Total, rollup.Up, rollup.Down)
	}
	if rollup.AvgMS == nil || *rollup.AvgMS != 150 {
		t.Fatalf("avg latency = %v, want 150", rollup.AvgMS)
	}
	if rollup.MinMS == nil || *rollup.MinMS != 100 || rollup.MaxMS == nil || *rollup.MaxMS != 200 {
		t.Fatalf("latency range = %v..%v, want 100..200", valueOrNil(rollup.MinMS), valueOrNil(rollup.MaxMS))
	}
}

func intPtr(v int) *int { return &v }

func valueOrNil(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
