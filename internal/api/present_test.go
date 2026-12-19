package api

import (
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestRollupUptimeWithoutChecksIsNil(t *testing.T) {
	if got := rollupUptime(nil, time.Now()); got != nil {
		t.Fatalf("no rollups: got %v, want nil (no data is not 100%%)", *got)
	}
	rows := []store.Rollup{{Day: time.Now(), Total: 4, Up: 3, Degraded: 1, Down: 0}}
	got := rollupUptime(rows, time.Now().Add(-24*time.Hour))
	if got == nil || *got != 87.5 {
		t.Fatalf("3 up + 1 degraded of 4: got %v, want 87.5", got)
	}
	if got := rollupUptime(rows, time.Now().Add(24*time.Hour)); got != nil {
		t.Fatalf("outside window: got %v, want nil", *got)
	}
}
