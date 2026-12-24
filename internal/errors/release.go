package errors

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Session is one release-health session item.
type Session struct {
	SID         string
	DID         string
	Release     string
	Environment string
	Status      string
	Started     time.Time
	DurationMS  float64
	Errors      int
}

// SessionAggregate is the count form sent in a Sentry sessions item.
type SessionAggregate struct {
	Started    time.Time
	Exited     int
	Errored    int
	Abnormal   int
	Crashed    int
	OK         int
	DurationMS float64
}

// SessionTotals aggregates release-health counts and distinct users.
type SessionTotals struct {
	Sessions         int
	CrashedSessions  int
	Users            map[string]bool
	CrashedUsers     map[string]bool
	Aggregates       int
	AggregateErrored int
}

func NewSessionTotals() *SessionTotals {
	return &SessionTotals{Users: map[string]bool{}, CrashedUsers: map[string]bool{}}
}

// AddSession records one session. A session is unhealthy when its status is
// crashed or abnormal; errored sessions may still exit cleanly and count as
// crash-free sessions (their handled errors are tracked separately).
func (t *SessionTotals) AddSession(s Session) {
	if t.Users == nil {
		t.Users = map[string]bool{}
	}
	if t.CrashedUsers == nil {
		t.CrashedUsers = map[string]bool{}
	}
	t.Sessions++
	if s.DID != "" {
		t.Users[s.DID] = true
	}
	if s.IsCrashed() {
		t.CrashedSessions++
		if s.DID != "" {
			t.CrashedUsers[s.DID] = true
		}
	}
}

// AddAggregate records a sessions item aggregate (users are unavailable, so
// crash-free users are only reported when distinct session IDs were seen).
func (t *SessionTotals) AddAggregate(a SessionAggregate) {
	t.Sessions += a.Exited + a.Errored + a.Abnormal + a.Crashed + a.OK
	t.CrashedSessions += a.Crashed + a.Abnormal
	t.Aggregates++
	t.AggregateErrored += a.Errored
}

func (s Session) IsCrashed() bool {
	switch strings.ToLower(strings.TrimSpace(s.Status)) {
	case "crashed", "abnormal":
		return true
	default:
		return false
	}
}

// CrashFreeSessions returns a 0..1 ratio, or 0 when there are no sessions.
func (t *SessionTotals) CrashFreeSessions() float64 {
	if t.Sessions == 0 {
		return 0
	}
	bad := min(t.CrashedSessions, t.Sessions)
	return float64(t.Sessions-bad) / float64(t.Sessions)
}

// CrashFreeUsers returns a 0..1 ratio based on distinct session user IDs.
func (t *SessionTotals) CrashFreeUsers() float64 {
	if len(t.Users) == 0 {
		return 0
	}
	bad := 0
	for id := range t.CrashedUsers {
		if t.Users[id] {
			bad++
		}
	}
	return float64(len(t.Users)-bad) / float64(len(t.Users))
}

// Percent rounds a 0..1 ratio to two decimal places for display/API.
func Percent(ratio float64) float64 {
	return math.Round(ratio*10000) / 100
}

type rawSession struct {
	SID       string          `json:"sid"`
	Did       string          `json:"did"`
	Status    string          `json:"status"`
	Errors    int             `json:"errors"`
	Started   json.RawMessage `json:"started"`
	Timestamp json.RawMessage `json:"timestamp"`
	Duration  float64         `json:"duration"`
	Attrs     struct {
		Release     string `json:"release"`
		Environment string `json:"environment"`
	} `json:"attrs"`
}

// ParseSession decodes a Sentry session item payload.
func ParseSession(payload []byte) (Session, error) {
	var raw rawSession
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Session{}, err
	}
	if strings.TrimSpace(raw.SID) == "" && strings.TrimSpace(raw.Did) == "" && strings.TrimSpace(raw.Status) == "" {
		return Session{}, errors.New("session payload has no sid, did or status")
	}
	started := parseSentryTime(raw.Started)
	if started.IsZero() {
		started = parseSentryTime(raw.Timestamp)
	}
	if started.IsZero() {
		started = time.Now().UTC()
	}
	return Session{
		SID: raw.SID, DID: raw.Did, Release: raw.Attrs.Release, Environment: raw.Attrs.Environment,
		Status: strings.ToLower(strings.TrimSpace(raw.Status)), Started: started,
		DurationMS: raw.Duration, Errors: raw.Errors,
	}, nil
}

type rawSessionsPayload struct {
	Aggregates []struct {
		Started  json.RawMessage `json:"started"`
		Exited   int             `json:"exited"`
		Errored  int             `json:"errored"`
		Abnormal int             `json:"abnormal"`
		Crashed  int             `json:"crashed"`
		OK       int             `json:"ok"`
		Duration float64         `json:"duration"`
	} `json:"aggregates"`
	Attrs struct {
		Release     string `json:"release"`
		Environment string `json:"environment"`
	} `json:"attrs"`
}

// ParseSessions decodes the counts form of a Sentry sessions item.
func ParseSessions(payload []byte) (aggregates []SessionAggregate, release, environment string, err error) {
	var raw rawSessionsPayload
	if err := json.Unmarshal(payload, &raw); err != nil {
		return nil, "", "", err
	}
	if len(raw.Aggregates) == 0 {
		return nil, "", "", errors.New("sessions payload has no aggregates")
	}
	for _, a := range raw.Aggregates {
		aggregates = append(aggregates, SessionAggregate{
			Started: parseSentryTime(a.Started), Exited: a.Exited, Errored: a.Errored,
			Abnormal: a.Abnormal, Crashed: a.Crashed, OK: a.OK, DurationMS: a.Duration,
		})
	}
	return aggregates, raw.Attrs.Release, raw.Attrs.Environment, nil
}

// parseSentryTime accepts unix seconds/milliseconds, RFC3339 and numeric
// strings, which cover the SDK session payload variants.
func parseSentryTime(raw json.RawMessage) time.Time {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == `""` {
		return time.Time{}
	}
	s = strings.Trim(s, `"`)
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		if n > 1e12 {
			return time.UnixMilli(int64(n)).UTC()
		}
		if n > 0 {
			return time.Unix(int64(n), int64((n-math.Floor(n))*1e9)).UTC()
		}
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// ReleaseFromEvent extracts the release/environment pair from an event.
func ReleaseFromEvent(event map[string]any) (release, environment string) {
	release, _ = event["release"].(string)
	environment, _ = event["environment"].(string)
	return strings.TrimSpace(release), strings.TrimSpace(environment)
}

// VersionKey is a stable key for a release within a project.
func VersionKey(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "unversioned"
	}
	return fmt.Sprintf("%s", version)
}
