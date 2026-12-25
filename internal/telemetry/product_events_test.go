package telemetry

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestProductPersonIDDeterministic(t *testing.T) {
	a := PersonID("proj_a", "distinct_1")
	b := PersonID("proj_a", "distinct_1")
	if a != b {
		t.Fatalf("PersonID not deterministic: %q != %q", a, b)
	}
	if !strings.HasPrefix(a, "per_") || len(a) != len("per_")+16 {
		t.Fatalf("PersonID shape = %q, want per_ + 16 hex chars", a)
	}
	if other := PersonID("proj_b", "distinct_1"); other == a {
		t.Fatalf("PersonID must be project scoped: %q == %q", a, other)
	}
	if other := PersonID("proj_a", "distinct_2"); other == a {
		t.Fatalf("PersonID must vary by distinct id: %q == %q", a, other)
	}
}

func TestProductInsertNoopDisabled(t *testing.T) {
	ctx := context.Background()
	var nilSvc *Service
	if err := nilSvc.InsertProductEvents(ctx, []ProductEvent{{ProjectID: "p", Event: "e"}}); err != nil {
		t.Fatalf("nil service insert should no-op: %v", err)
	}
	if err := (&Service{}).InsertProductEvents(ctx, []ProductEvent{{ProjectID: "p", Event: "e"}}); err != nil {
		t.Fatalf("disabled service insert should no-op: %v", err)
	}
	now := time.Now()
	if got := floorUnix(now.Unix(), 3600); got > now.Unix() || now.Unix()-got >= 3600 {
		t.Fatalf("floorUnix mismatch: %d for %d", got, now.Unix())
	}
}
