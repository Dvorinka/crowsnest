package store

import (
	"testing"
	"time"
)

func TestOccurrencesOneOff(t *testing.T) {
	start := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	w := MaintenanceWindow{StartsAt: start, EndsAt: start.Add(2 * time.Hour)}
	occs := w.Occurrences(start.Add(-time.Hour), start.Add(3*time.Hour))
	if len(occs) != 1 || !occs[0].Start.Equal(start) {
		t.Fatalf("one-off: got %v", occs)
	}
	if occs := w.Occurrences(start.Add(3*time.Hour), start.Add(4*time.Hour)); len(occs) != 0 {
		t.Fatalf("outside range: got %v", occs)
	}
}

func TestOccurrencesWeeklyCount(t *testing.T) {
	start := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC) // Monday
	rule := "FREQ=WEEKLY;COUNT=3"
	w := MaintenanceWindow{StartsAt: start, EndsAt: start.Add(time.Hour), RRule: &rule}
	occs := w.Occurrences(start.Add(-time.Hour), start.Add(60*24*time.Hour))
	if len(occs) != 3 {
		t.Fatalf("weekly count=3: got %d occurrences %v", len(occs), occs)
	}
	if !occs[2].Start.Equal(start.Add(14 * 24 * time.Hour)) {
		t.Fatalf("third occurrence: got %v", occs[2].Start)
	}
}

func TestOccurrencesDailyUntil(t *testing.T) {
	start := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	rule := "FREQ=DAILY;INTERVAL=2;UNTIL=2026-01-05T02:00:00Z"
	w := MaintenanceWindow{StartsAt: start, EndsAt: start.Add(time.Hour), RRule: &rule}
	occs := w.Occurrences(start.Add(-time.Hour), start.Add(30*24*time.Hour))
	if len(occs) != 3 { // Jan 1, 3, 5
		t.Fatalf("daily interval=2 until Jan 5: got %d %v", len(occs), occs)
	}
	if ValidRRule("FREQ=HOURLY") {
		t.Fatal("HOURLY must be rejected")
	}
	if !ValidRRule("FREQ=WEEKLY;COUNT=4") {
		t.Fatal("WEEKLY;COUNT=4 must be valid")
	}
}
