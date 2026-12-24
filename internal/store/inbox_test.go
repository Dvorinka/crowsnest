package store

import (
	"testing"
	"time"
)

func TestAddBusinessMinutesAcrossWeekendAndDST(t *testing.T) {
	bh := []byte(`{"enabled":true,"timezone":"America/New_York","days":[1,2,3,4,5],"start":"09:00","end":"17:00"}`)
	// Friday 2026-03-06 16:30 EST (21:30 UTC). DST starts Sunday 2026-03-08.
	start := time.Date(2026, 3, 6, 21, 30, 0, 0, time.UTC)
	got := AddBusinessMinutes(start, 60, bh)
	want := time.Date(2026, 3, 9, 13, 30, 0, 0, time.UTC) // Monday 09:30 EDT
	if !got.Equal(want) {
		t.Fatalf("AddBusinessMinutes across DST = %s, want %s", got, want)
	}
	// Outside business hours start moves forward to the next open time.
	night := time.Date(2026, 3, 9, 2, 0, 0, 0, time.UTC) // Sunday 22:00 EDT
	got = AddBusinessMinutes(night, 30, bh)
	want = time.Date(2026, 3, 9, 13, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("AddBusinessMinutes overnight = %s, want %s", got, want)
	}
	// Disabled business hours just add calendar minutes.
	got = AddBusinessMinutes(start, 60, []byte(`{}`))
	if !got.Equal(start.Add(time.Hour)) {
		t.Fatalf("calendar minutes = %s", got)
	}
}

func TestSanitizeInboxBodyAndEmailAddress(t *testing.T) {
	body := SanitizeInboxBody("<script>alert(1)</script><p>Hello <b>team</b></p>\x00\r\n\r\n\r\n\r\nSecond")
	if body != "Hello team\n\n\nSecond" && body != "Hello team\n\nSecond" {
		t.Fatalf("sanitized body = %q", body)
	}
	if len([]rune(SanitizeInboxBody(string(make([]rune, 20050))))) > 20000 {
		t.Fatal("body not bounded")
	}
	name, addr := ParseEmailAddress("Alice Example <Alice@Example.test>")
	if name != "Alice Example" || addr != "alice@example.test" {
		t.Fatalf("parse = %q %q", name, addr)
	}
	if _, addr := ParseEmailAddress("not-an-email"); addr != "" {
		t.Fatalf("invalid addr = %q", addr)
	}
}
