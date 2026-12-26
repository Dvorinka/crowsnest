package errors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// CheckIn is the subset of a Sentry check_in item mapped onto push monitors.
// MonitorConfig optionally carries the Sentry schedule used to adopt the push
// monitor interval.
type CheckIn struct {
	CheckInID       string          `json:"check_in_id"`
	MonitorSlug     string          `json:"monitor_slug"`
	Status          string          `json:"status"`
	Duration        *float64        `json:"duration"`
	Environment     string          `json:"environment"`
	MonitorConfig   json.RawMessage `json:"monitor_config,omitempty"`
	IntervalSeconds int             `json:"-"`
}

const (
	minCheckInIntervalSeconds = 5
	maxCheckInIntervalSeconds = 7 * 24 * 60 * 60
)

type sentryMonitorConfig struct {
	Schedule *struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
		Unit  string          `json:"unit"`
	} `json:"schedule"`
	Timezone string `json:"timezone"`
}

// MonitorConfigIntervalSeconds derives a push monitor interval in seconds from
// a Sentry monitor_config object. It supports interval schedules (value + unit,
// numeric seconds string or Go duration) and five-field crontab schedules. An
// absent, invalid or unsupported config returns 0 so callers keep the default.
func MonitorConfigIntervalSeconds(raw json.RawMessage) int {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return 0
	}
	var cfg sentryMonitorConfig
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Schedule == nil {
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Schedule.Type)) {
	case "interval":
		return intervalScheduleSeconds(cfg.Schedule.Value, cfg.Schedule.Unit)
	case "crontab":
		var expr string
		if err := json.Unmarshal(cfg.Schedule.Value, &expr); err != nil {
			return 0
		}
		loc := time.UTC
		if tz := strings.TrimSpace(cfg.Timezone); tz != "" {
			if loaded, err := time.LoadLocation(tz); err == nil {
				loc = loaded
			}
		}
		return crontabIntervalSeconds(expr, loc)
	default:
		return 0
	}
}

func clampCheckInInterval(seconds int) int {
	if seconds < minCheckInIntervalSeconds {
		return minCheckInIntervalSeconds
	}
	if seconds > maxCheckInIntervalSeconds {
		return maxCheckInIntervalSeconds
	}
	return seconds
}

func intervalScheduleSeconds(raw json.RawMessage, unit string) int {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return 0
	}
	// A bare string may already be a duration such as "5m" or "1h".
	if unquoted, err := strconv.Unquote(text); err == nil {
		text = strings.TrimSpace(unquoted)
		if d, err := time.ParseDuration(text); err == nil && d > 0 {
			return clampCheckInInterval(int(math.Round(d.Seconds())))
		}
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	unit = strings.ToLower(strings.TrimSpace(unit))
	mult := 60.0
	switch unit {
	case "", "minute", "minutes", "min", "m":
		mult = 60
	case "second", "seconds", "sec", "s":
		mult = 1
	case "hour", "hours", "hr", "h":
		mult = 3600
	case "day", "days", "d":
		mult = 86400
	case "week", "weeks", "w":
		mult = 7 * 86400
	default:
		return 0
	}
	return clampCheckInInterval(int(math.Round(value * mult)))
}

type cronField struct {
	any  bool
	set  map[int]bool
	list []int
}

func (f cronField) matches(v int) bool {
	return f.any || f.set[v]
}

func parseCronField(expr string, min, max int, names map[string]int) (cronField, error) {
	expr = strings.TrimSpace(strings.ToLower(expr))
	if expr == "" {
		return cronField{}, errors.New("empty cron field")
	}
	out := cronField{set: map[int]bool{}}
	if expr == "*" || expr == "?" {
		out.any = true
	}
	for _, part := range strings.Split(expr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return cronField{}, errors.New("empty cron list item")
		}
		step := 1
		rangePart := part
		if base, stepText, ok := strings.Cut(part, "/"); ok {
			rangePart = base
			n, err := strconv.Atoi(stepText)
			if err != nil || n <= 0 {
				return cronField{}, errors.New("bad cron step")
			}
			step = n
		}
		lo, hi := min, max
		if rangePart == "*" || rangePart == "?" {
			// full range
		} else if a, b, ok := strings.Cut(rangePart, "-"); ok {
			av, err := cronValue(a, names, min, max)
			if err != nil {
				return cronField{}, err
			}
			bv, err := cronValue(b, names, min, max)
			if err != nil {
				return cronField{}, err
			}
			if av > bv {
				return cronField{}, errors.New("cron range reversed")
			}
			lo, hi = av, bv
		} else {
			v, err := cronValue(rangePart, names, min, max)
			if err != nil {
				return cronField{}, err
			}
			lo, hi = v, v
		}
		for v := lo; v <= hi; v += step {
			out.set[v] = true
		}
	}
	if len(out.set) == 0 && !out.any {
		return cronField{}, errors.New("empty cron field")
	}
	for v := range out.set {
		out.list = append(out.list, v)
	}
	sort.Ints(out.list)
	return out, nil
}

func cronValue(raw string, names map[string]int, min, max int) (int, error) {
	raw = strings.TrimSpace(raw)
	if names != nil {
		if v, ok := names[raw]; ok {
			return v, nil
		}
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min || v > max {
		return 0, errors.New("cron value out of range")
	}
	return v, nil
}

// crontabIntervalSeconds computes the shortest gap in seconds between the
// next scheduled runs of a five-field crontab expression in loc.
func crontabIntervalSeconds(expr string, loc *time.Location) int {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return 0
	}
	months := map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	dows := map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
	minute, err := parseCronField(fields[0], 0, 59, nil)
	if err != nil {
		return 0
	}
	hour, err := parseCronField(fields[1], 0, 23, nil)
	if err != nil {
		return 0
	}
	dom, err := parseCronField(fields[2], 1, 31, nil)
	if err != nil {
		return 0
	}
	month, err := parseCronField(fields[3], 1, 12, months)
	if err != nil {
		return 0
	}
	dow, err := parseCronField(fields[4], 0, 7, dows)
	if err != nil {
		return 0
	}
	if dow.set[7] {
		dow.set[0] = true
		delete(dow.set, 7)
		dow.list = nil
		for v := range dow.set {
			dow.list = append(dow.list, v)
		}
		sort.Ints(dow.list)
	}

	if loc == nil {
		loc = time.UTC
	}
	start := time.Now().In(loc).Truncate(time.Minute)
	var prev time.Time
	best := 0
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	// Two weeks covers every weekly schedule with two consecutive runs.
	for i := 0; i < 14; i++ {
		d := day.AddDate(0, 0, i)
		if !month.matches(int(d.Month())) {
			continue
		}
		domOK, dowOK := dom.matches(d.Day()), dow.matches(int(d.Weekday()))
		matchDay := domOK && dowOK
		if !dom.any && !dow.any {
			matchDay = domOK || dowOK
		}
		if !matchDay {
			continue
		}
		for _, h := range hour.list {
			for _, m := range minute.list {
				ts := time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc)
				if !ts.After(start) {
					continue
				}
				if !prev.IsZero() {
					gap := int(math.Round(ts.Sub(prev).Seconds()))
					if gap >= minCheckInIntervalSeconds && (best == 0 || gap < best) {
						best = gap
					}
				}
				prev = ts
			}
		}
	}
	if best == 0 {
		return 0
	}
	return clampCheckInInterval(best)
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
	if len(in.MonitorConfig) > 0 {
		in.IntervalSeconds = MonitorConfigIntervalSeconds(in.MonitorConfig)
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
		IntervalSeconds: in.IntervalSeconds,
	})
	return err
}
