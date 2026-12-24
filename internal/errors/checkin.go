package errors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// CheckIn is the subset of a Sentry check_in item mapped onto push monitors.
// Unknown fields and monitor_config are intentionally ignored.
type CheckIn struct {
	CheckInID   string   `json:"check_in_id"`
	MonitorSlug string   `json:"monitor_slug"`
	Status      string   `json:"status"`
	Duration    *float64 `json:"duration"`
	Environment string   `json:"environment"`
}

// ParseCheckIn decodes and validates a Sentry cron check-in payload.
func ParseCheckIn(raw []byte) (CheckIn, error) {
	var in CheckIn
	if err := json.Unmarshal(raw, &in); err != nil {
		return CheckIn{}, fmt.Errorf("decode sentry check-in: %w", err)
	}
	in.CheckInID = strings.TrimSpace(in.CheckInID)
	in.MonitorSlug = strings.TrimSpace(in.MonitorSlug)
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	in.Environment = strings.TrimSpace(in.Environment)
	if in.CheckInID == "" || utf8.RuneCountInString(in.CheckInID) > 200 || hasControlRunes(in.CheckInID) {
		return CheckIn{}, errors.New("sentry check-in has an invalid check_in_id")
	}
	if in.MonitorSlug == "" || utf8.RuneCountInString(in.MonitorSlug) > 120 || hasControlRunes(in.MonitorSlug) {
		return CheckIn{}, errors.New("sentry check-in has an invalid monitor_slug")
	}
	switch in.Status {
	case "ok", "error", "in_progress":
	default:
		return CheckIn{}, errors.New("sentry check-in has an unsupported status")
	}
	if in.Duration != nil && (math.IsNaN(*in.Duration) || math.IsInf(*in.Duration, 0) || *in.Duration < 0) {
		return CheckIn{}, errors.New("sentry check-in has an invalid duration")
	}
	if utf8.RuneCountInString(in.Environment) > 80 || hasControlRunes(in.Environment) {
		in.Environment = ""
	}
	return in, nil
}

func hasControlRunes(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func (d *Drainer) processCheckIn(ctx context.Context, scoped *store.Store, rec SentryRecord) error {
	in, err := ParseCheckIn(rec.Payload)
	if err != nil {
		d.Log.Warn("error spool check-in skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	if in.Status == "in_progress" {
		// A started check-in is not a heartbeat: wait for the terminal ok/error
		// item so a hung job never marks its push monitor up.
		return nil
	}
	received := rec.ReceivedAt.UTC()
	if received.IsZero() {
		received = time.Now().UTC()
	}
	status := "up"
	var errText *string
	if in.Status == "error" {
		status = "down"
		msg := "Sentry check-in reported an error."
		errText = &msg
	}
	var latency *int
	if in.Duration != nil {
		ms := int(math.Round(*in.Duration * 1000))
		if ms >= 0 && ms <= 24*60*60*1000 {
			latency = &ms
		}
	}
	details, _ := json.Marshal(map[string]any{
		"sentryCheckInId": in.CheckInID, "monitorSlug": in.MonitorSlug,
		"status": in.Status, "environment": in.Environment, "durationSeconds": in.Duration,
	})
	_, err = scoped.RecordSentryCheckIn(ctx, store.SentryCheckInInput{
		MonitorSlug: in.MonitorSlug, CheckInID: in.CheckInID, Status: status,
		LatencyMS: latency, Error: errText, Details: details, OccurredAt: received,
	})
	return err
}
