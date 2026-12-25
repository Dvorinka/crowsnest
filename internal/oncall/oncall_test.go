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

func TestResolveSelfOverrideFallsBackToSecondaryLayer(t *testing.T) {
	base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	sched := Schedule{ID: "sch_1", Name: "Platform Primary", Timezone: "Europe/Prague"}
	layers := []Layer{
		{
			ID: "l1", Name: "Primary", Position: 0, RotationType: "weekly",
			StartsAt: base.Add(-24 * time.Hour),
			Members:  []Member{{Name: "Tomas Dvorak", Email: "tomas@crowsnest.test"}},
		},
		{
			ID: "l2", Name: "Secondary", Position: 1, RotationType: "weekly",
			StartsAt: base.Add(-24 * time.Hour),
			Members:  []Member{{Name: "Eva Kral", Email: "eva@crowsnest.test"}},
		},
	}
	overrides := []Override{
		{
			ID: "ov1", UserName: "Tomas Dvorak", UserEmail: "TOMAS@crowsnest.test",
			StartsAt: base.Add(-time.Hour), EndsAt: base.Add(2 * time.Hour), CreatedAt: base.Add(-time.Minute),
		},
	}
	res := Resolve(sched, layers, overrides, base)
	if res.Primary == nil || !res.Primary.IsOverride || res.Primary.UserName != "Tomas Dvorak" {
		t.Fatalf("expected Tomas Dvorak override as primary, got %+v", res.Primary)
	}
	if res.Secondary == nil || res.Secondary.UserName != "Eva Kral" {
		t.Fatalf("expected Eva Kral as secondary fallback (not duplicated Tomas), got %+v", res.Secondary)
	}
}

func TestImportPagerDutyAndOpsgenieSchedules(t *testing.T) {
	pdNested := []byte(`{
		"schedule": {
			"name": "PD Platform",
			"time_zone": "Europe/Prague",
			"schedule_layers": [
				{
					"name": "Primary",
					"start": "2026-06-01T09:00:00Z",
					"rotation_turn_length_seconds": 604800,
					"users": [
						{"user": {"summary": "Alice One", "email": "alice@example.test"}},
						{"user": {"name": "Bob Two", "email": "bob@example.test"}}
					]
				},
				{
					"name": "Escalation",
					"rotation_turn_length_seconds": 86400,
					"users": [{"summary": "Carol Three", "email": "carol@example.test"}]
				},
				{
					"name": "Custom",
					"rotation_turn_length_seconds": 172800,
					"users": [{"name": "Dan Four"}]
				}
			]
		}
	}`)
	sched, layers, err := ImportScheduleJSON("auto", pdNested)
	if err != nil {
		t.Fatalf("auto PagerDuty nested: %v", err)
	}
	if sched.Name != "PD Platform" || sched.Timezone != "Europe/Prague" || len(layers) != 3 {
		t.Fatalf("unexpected PD result: %+v %+v", sched, layers)
	}
	if layers[0].RotationType != "weekly" || layers[1].RotationType != "daily" || layers[2].RotationType != "custom" || layers[2].ShiftHours != 48 {
		t.Fatalf("unexpected PD rotations: %+v", layers)
	}

	pdFlat := []byte(`{
		"name": "PD Flat",
		"time_zone": "Not/A_Zone",
		"schedule_layers": [{"users": [{"email": "only@example.test"}]}]
	}`)
	sched, layers, err = ImportScheduleJSON("pagerduty", pdFlat)
	if err != nil || sched.Timezone != "UTC" || len(layers) != 1 || layers[0].Members[0].Name != "only@example.test" {
		t.Fatalf("unexpected PD flat: %+v %+v err=%v", sched, layers, err)
	}

	ogNested := []byte(`{
		"data": {
			"name": "OG Ops",
			"timezone": "America/New_York",
			"rotations": [
				{
					"name": "Night Shift",
					"startDate": "2026-06-01T00:00:00Z",
					"type": "hourly",
					"length": 12,
					"participants": [
						{"name": "Eve Ops", "username": "eve@example.test"},
						{"username": "frank@example.test"}
					]
				}
			]
		}
	}`)
	sched, layers, err = ImportScheduleJSON("auto", ogNested)
	if err != nil {
		t.Fatalf("auto Opsgenie nested: %v", err)
	}
	if sched.Name != "OG Ops" || sched.Timezone != "America/New_York" || len(layers) != 1 {
		t.Fatalf("unexpected OG nested: %+v %+v", sched, layers)
	}
	if layers[0].RotationType != "custom" || layers[0].ShiftHours != 12 || len(layers[0].Members) != 2 || layers[0].Members[1].Email != "frank@example.test" {
		t.Fatalf("unexpected OG layer: %+v", layers[0])
	}

	ogFlat := []byte(`{
		"name": "OG Flat",
		"rotations": [{"type": "weekly", "participants": [{"id": "usr_1"}]}]
	}`)
	sched, layers, err = ImportScheduleJSON("opsgenie", ogFlat)
	if err != nil || sched.Name != "OG Flat" || layers[0].Members[0].Name != "usr_1" {
		t.Fatalf("unexpected OG flat: %+v %+v err=%v", sched, layers, err)
	}

	for name, tc := range map[string]struct {
		provider string
		body     string
	}{
		"empty":        {"auto", "  "},
		"bad json":     {"auto", "{"},
		"unknown auto": {"auto", `{"foo":"bar"}`},
		"bad provider": {"victorops", `{"name":"x"}`},
		"pd empty":     {"pagerduty", `{"name":"Empty","schedule_layers":[]}`},
		"og empty":     {"opsgenie", `{"name":"Empty","rotations":[{"participants":[]}]}`},
	} {
		if _, _, err := ImportScheduleJSON(tc.provider, []byte(tc.body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
