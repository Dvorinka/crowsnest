package store

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// productVitalsMetricSQL resolves the metric property keys PostHog and the
// first-party script send, ignoring blank values so metric_name and name can
// act as fallbacks.
const productVitalsMetricSQL = `lower(COALESCE(
	NULLIF(props->>'metric', ''),
	NULLIF(props->>'metric_name', ''),
	NULLIF(props->>'name', ''),
	''))`

// CountProductEventsInRange counts app_events in the resolved project inside
// [since, until), optionally limited to one event name. Unlike the legacy
// inclusive CountProductEvents helper, adjacent alert windows do not
// double-count an event at their shared boundary.
func (s *Store) CountProductEventsInRange(ctx context.Context, name string, since, until time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM app_events
		WHERE project_id = $1 AND ts >= $2 AND ts < $3 AND ($4 = '' OR name = $4)`,
		projectID, since.UTC(), until.UTC(), strings.TrimSpace(name)).Scan(&count)
	return count, err
}

func normalizeProductVitalsMetric(metric string) string {
	metric = strings.ToLower(strings.TrimSpace(metric))
	if metric == "" {
		return "lcp"
	}
	return metric
}

// ProductVitalsValue returns the average value of $web_vitals app_events for
// one metric (lcp, inp or cls) in the resolved project inside [since, until).
// Non-finite or non-numeric values are ignored and absent samples return 0.
func (s *Store) ProductVitalsValue(ctx context.Context, metric string, since, until time.Time) (float64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	metric = normalizeProductVitalsMetric(metric)
	rows, err := s.db.Query(ctx, `
		SELECT COALESCE(props->>'value', '')
		FROM app_events
		WHERE project_id = $1 AND name = '$web_vitals'
		  AND ts >= $2 AND ts < $3 AND `+productVitalsMetricSQL+` = $4`,
		projectID, since.UTC(), until.UTC(), metric)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var sum float64
	var count int64
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, err
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		sum += value
		count++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, nil
	}
	avg := sum / float64(count)
	if math.IsNaN(avg) || math.IsInf(avg, 0) {
		return 0, nil
	}
	return avg, nil
}

// CountProductVitalsSamples counts $web_vitals events for one metric in the
// resolved project inside [since, until). Alert evaluation uses it to keep
// low-traffic vitals baselines quiet.
func (s *Store) CountProductVitalsSamples(ctx context.Context, metric string, since, until time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	metric = normalizeProductVitalsMetric(metric)
	rows, err := s.db.Query(ctx, `
		SELECT COALESCE(props->>'value', '')
		FROM app_events
		WHERE project_id = $1 AND name = '$web_vitals'
		  AND ts >= $2 AND ts < $3 AND `+productVitalsMetricSQL+` = $4`,
		projectID, since.UTC(), until.UTC(), metric)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var count int64
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, err
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		count++
	}
	return count, rows.Err()
}

// ProductContextEvent is one bounded recent product event attached to an
// Inbox conversation's Full context snapshot.
type ProductContextEvent struct {
	Name       string          `json:"name"`
	Time       time.Time       `json:"time"`
	DistinctID string          `json:"distinctId,omitempty"`
	Props      json.RawMessage `json:"props,omitempty"`
}

// RecentProductEventsForContext lists recent app_events matching a session,
// URL or distinct id inside [since, until) for the resolved project. Callers
// pass the conversation's Lite context hints; empty filters match nothing.
func (s *Store) RecentProductEventsForContext(ctx context.Context, distinctID, sessionID, url string, since, until time.Time, limit int) ([]ProductContextEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	distinctID = strings.TrimSpace(distinctID)
	sessionID = strings.TrimSpace(sessionID)
	url = strings.TrimSpace(url)
	if distinctID == "" && sessionID == "" && url == "" {
		return []ProductContextEvent{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(ctx, `
		SELECT name, ts, distinct_id, props
		FROM app_events
		WHERE project_id = $1 AND ts >= $2 AND ts < $3
		  AND (
		    ($4 <> '' AND distinct_id = $4)
		    OR ($5 <> '' AND (
		      props->>'$session_id' = $5 OR props->>'sessionId' = $5 OR props->>'session_id' = $5
		    ))
		    OR ($6 <> '' AND (
		      props->>'$current_url' = $6 OR props->>'url' = $6
		    ))
		  )
		ORDER BY ts DESC, id DESC
		LIMIT $7`,
		projectID, since.UTC(), until.UTC(), distinctID, sessionID, url, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProductContextEvent{}
	for rows.Next() {
		var ev ProductContextEvent
		var props []byte
		if err := rows.Scan(&ev.Name, &ev.Time, &ev.DistinctID, &props); err != nil {
			return nil, err
		}
		if len(props) > 0 {
			ev.Props = json.RawMessage(append([]byte(nil), props...))
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
