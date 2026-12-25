package telemetry

import (
	"testing"
)

func TestLogTailHubSlowClientBoundedMemoryAndIsolation(t *testing.T) {
	hub := NewLogTailHub(4)
	subA := hub.Subscribe("proj_a")
	subB := hub.Subscribe("proj_b")
	defer subA.Close()
	defer subB.Close()

	batch := make([]LogRecord, 20)
	for i := range batch {
		batch[i] = LogRecord{Body: "line", ProjectID: "proj_a"}
	}
	// Must never block even when subA never reads.
	hub.Publish("proj_a", batch)
	if len(subA.C) != 4 {
		t.Fatalf("subA buffer len = %d, want capped 4", len(subA.C))
	}
	if subA.Dropped() != 16 {
		t.Fatalf("subA dropped = %d, want 16", subA.Dropped())
	}
	if len(subB.C) != 0 || subB.Dropped() != 0 {
		t.Fatalf("cross-project leakage into subB: len=%d dropped=%d", len(subB.C), subB.Dropped())
	}
}

func TestDurationBucketBounds(t *testing.T) {
	if DurationBucket(0) != 0 || DurationBucket(9_000_000) != 0 {
		t.Fatal("under 10ms should map to bucket 0")
	}
	if DurationBucket(100_000_000) != 8 {
		t.Fatalf("100ms bucket = %d, want 8", DurationBucket(100_000_000))
	}
	if DurationBucket(1_000_000_000) != 16 {
		t.Fatalf("1s bucket = %d, want 16", DurationBucket(1_000_000_000))
	}
	if DurationBucket(60_000_000_000) != TraceHistBuckets-1 {
		t.Fatal("over 10s should clamp to last bucket")
	}
}
