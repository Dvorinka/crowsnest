package api

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestIngestPerfStopFlushesStatsAndTouches(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := store.WithProject(store.WithWorkspace(context.Background(), store.DefaultWorkspaceID), store.DefaultProjectID)
	key, err := st.ForProject(store.DefaultProjectID).CreateIngestKey(ctx, "perf-stop", "cnp", []byte("perf-stop-key-hash"), []string{"events"}, 0)
	if err != nil {
		t.Fatalf("create ingest key: %v", err)
	}

	perf := newIngestPerf(st)
	perf.record(store.DefaultProjectID, store.DefaultWorkspaceID, "otlp_traces", 7, 3, "stop_drop")
	perf.touchKey(store.DefaultProjectID, store.DefaultWorkspaceID, key.ID)
	perf.Stop()
	// Stop is idempotent and must not block or double-close channels.
	perf.Stop()

	sources, err := st.ForProject(store.DefaultProjectID).ListIngestSourceStats(ctx)
	if err != nil {
		t.Fatalf("list ingest stats: %v", err)
	}
	found := false
	for _, s := range sources {
		if s.Source == "otlp_traces" {
			found = true
			if s.AcceptedCount != 7 || s.DroppedCount != 3 || s.LastDropReason != "stop_drop" {
				t.Fatalf("flushed stats = %+v, want accepted=7 dropped=3 reason=stop_drop", s)
			}
		}
	}
	if !found {
		t.Fatalf("otlp_traces stats were not flushed on Stop: %+v", sources)
	}
	keys, err := st.ForProject(store.DefaultProjectID).ListIngestKeys(ctx)
	if err != nil {
		t.Fatalf("list ingest keys: %v", err)
	}
	touched := false
	for _, k := range keys {
		if k.ID == key.ID {
			touched = true
			if k.LastUsedAt == nil {
				t.Fatal("pending key touch was not flushed on Stop")
			}
		}
	}
	if !touched {
		t.Fatalf("ingest key %s not found", key.ID)
	}
}

func TestIngestPerfStopBeforeStartIsSafe(t *testing.T) {
	// Never started, no store attached.
	newIngestPerf(nil).Stop()
	// Never started, store attached but nothing pending.
	perf := newIngestPerf(&store.Store{})
	perf.Stop()
	perf.Stop()
}
