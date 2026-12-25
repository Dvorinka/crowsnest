package oncall

import (
	"strings"
	"testing"
	"time"
)

func TestResolveDSTHandoffAndEmptyLayer(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Fatal(err)
	}
	// Starts before EU spring-forward DST transition (2026-03-29).
	sched := Schedule{ID: "sch_1", Name: "Primary Ops", Timezone: "Europe/Prague"}
	layers := []Layer{
		{ID: "l_empty", Name: "Empty", Position: 0, RotationType: "daily", Members: nil},
		{
			ID: "l_primary", Name: "Primary", Position: 1, RotationType: "daily",
			StartsAt: time.Date(2026, 3, 28, 9, 0, 0, 0, loc),
			Members:  []Member{{Name: "Alice", Email: "alice@example.test"}, {Name: "Bob", Email: "bob@example.test"}},
		},
	}

	// Just before 09:00 CEST on 2026-03-30 (post-DST): Bob's shift started 09:00 CEST on 2026-03-29.
	before := time.Date(2026, 3, 30, 8, 59, 0, 0, loc)
	res := Resolve(sched, layers, nil, before)
	if res.Primary == nil || res.Primary.UserName != "Bob" {
		t.Fatalf("expected Bob before handoff, got %+v", res.Primary)
	}
	// At 09:00 CEST on 2026-03-30 wall-clock handoff fires cleanly despite 23-hour day.
	after := time.Date(2026, 3, 30, 9, 0, 0, 0, loc)
	res2 := Resolve(sched, layers, nil, after)
	if res2.Primary == nil || res2.Primary.UserName != "Alice" {
		t.Fatalf("expected Alice after DST handoff, got %+v", res2.Primary)
	}
	if got := res2.Primary.StartsAt.In(loc).Hour(); got != 9 {
		t.Fatalf("handoff hour drifted across DST: got %d, want 9", got)
	}
}

func TestResolveOverlappingOverridesLatestWins(t *testing.T) {
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	sched := Schedule{ID: "sch_1", Name: "Platform", Timezone: "UTC"}
	layers := []Layer{{
		ID: "l1", Name: "Primary", Position: 0, RotationType: "weekly",
		StartsAt: base.Add(-24 * time.Hour),
		Members:  []Member{{Name: "Base", Email: "base@example.test"}},
	}}
	overrides := []Override{
		{ID: "ov1", UserName: "First", UserEmail: "first@example.test", StartsAt: base.Add(-time.Hour), EndsAt: base.Add(2 * time.Hour), CreatedAt: base.Add(-2 * time.Hour)},
		{ID: "ov2", UserName: "Second", UserEmail: "second@example.test", StartsAt: base.Add(-30 * time.Minute), EndsAt: base.Add(time.Hour), CreatedAt: base.Add(-time.Minute)},
	}
	res := Resolve(sched, layers, overrides, base)
	if res.Primary == nil || !res.Primary.IsOverride || res.Primary.UserName != "Second" {
		t.Fatalf("expected latest override Second, got %+v", res.Primary)
	}
	if res.Secondary == nil || res.Secondary.UserName != "Base" {
		t.Fatalf("expected Base as secondary fallback, got %+v", res.Secondary)
	}
}

func TestTimelineAndRenderICal(t *testing.T) {
	start := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	sched := Schedule{ID: "sch_1", Name: "Core", Timezone: "UTC"}
	layers := []Layer{{
		ID: "l1", Name: "Primary", Position: 0, RotationType: "daily",
		StartsAt: start,
		Members:  []Member{{Name: "Alice", Email: "alice@example.test"}, {Name: "Bob", Email: "bob@example.test"}},
	}}
	shifts := Timeline(sched, layers, nil, start, start.Add(48*time.Hour))
	if len(shifts) != 2 {
		t.Fatalf("expected 2 shifts, got %d: %+v", len(shifts), shifts)
	}
	ics := RenderICal(sched, shifts, "alice@example.test")
	if !strings.Contains(ics, "BEGIN:VCALENDAR") || !strings.Contains(ics, "Alice") || strings.Contains(ics, "Bob") {
		t.Fatalf("unexpected filtered iCal:\n%s", ics)
	}
}
