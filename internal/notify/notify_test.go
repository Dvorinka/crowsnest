package notify

import (
	"encoding/json"
	"testing"
	"time"
)

func TestValidateQuietHours(t *testing.T) {
	valid := json.RawMessage(`{"enabled":true,"start":"22:00","end":"07:00","timezone":"Europe/Prague"}`)
	if err := ValidateQuietHours(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"enabled":true,"start":"22:00"}`,
		`{"enabled":true,"start":"25:00","end":"07:00"}`,
		`{"enabled":true,"start":"22:00","end":"22:00"}`,
		`{"enabled":true,"start":"22:00","end":"07:00","timezone":"Mars/Olympus"}`,
		`{"enabled":true,"start":"22:00","end":"07:00","typo":true}`,
	} {
		if err := ValidateQuietHours(json.RawMessage(raw)); err == nil {
			t.Fatalf("ValidateQuietHours(%s) unexpectedly succeeded", raw)
		}
	}
}

func TestQuietDelayCrossesMidnight(t *testing.T) {
	raw := json.RawMessage(`{"enabled":true,"start":"22:00","end":"07:00","timezone":"UTC"}`)
	inside := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	if got := QuietDelay(raw, inside); got != 7*time.Hour+30*time.Minute {
		t.Fatalf("inside delay %s", got)
	}
	outside := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if got := QuietDelay(raw, outside); got != 0 {
		t.Fatalf("outside delay %s", got)
	}
}
