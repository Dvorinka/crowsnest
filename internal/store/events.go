package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/events"
)

// InsertEvents stores a parsed batch. Dedupe ids are scoped to the sending
// API key or signed-in user, so retries are safe without dropping another
// app's event that happens to use the same id. It returns how many rows were new.
func (s *Store) InsertEvents(ctx context.Context, source, keyID, dedupeScope string, batch []events.Event) (int, error) {
	if len(batch) == 0 {
		return 0, nil
	}
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	if dedupeScope == "" {
		dedupeScope = keyID
	}
	if dedupeScope == "" {
		dedupeScope = source
	}
	scopes := make([]string, len(batch))
	ids := make([]*string, len(batch))
	times := make([]time.Time, len(batch))
	names := make([]string, len(batch))
	distinct := make([]string, len(batch))
	props := make([]string, len(batch))
	for i, e := range batch {
		scopes[i] = dedupeScope
		if e.DedupeID != "" {
			id := e.DedupeID
			ids[i] = &id
		}
		times[i] = e.Time
		names[i] = e.Name
		distinct[i] = e.DistinctID
		raw, err := json.Marshal(e.Props)
		if err != nil {
			return 0, err
		}
		props[i] = string(raw)
	}
	var key, ingestKey *string
	if strings.HasPrefix(keyID, "ink_") {
		ingestKey = &keyID
	} else if keyID != "" {
		key = &keyID
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO app_events (dedupe_scope, dedupe_id, ts, name, distinct_id, props, source, key_id, ingest_key_id, project_id)
		SELECT scope, d, t, n, di, p::jsonb, $7, $8, $9, $10
		FROM unnest($1::text[], $2::text[], $3::timestamptz[], $4::text[], $5::text[], $6::text[]) AS u(scope, d, t, n, di, p)
		ON CONFLICT (dedupe_scope, dedupe_id) WHERE dedupe_id IS NOT NULL DO NOTHING`,
		scopes, ids, times, names, distinct, props, source, key, ingestKey, projectID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// StoredEvent is one row as the API shows it. App is the name of the key that sent it.
type StoredEvent struct {
	ID         int64
	Name       string
	Time       time.Time
	Source     string
	DistinctID string
	App        string
	Props      json.RawMessage
}

// RecentEvents lists the newest events, optionally of one name, before an id cursor.
func (s *Store) RecentEvents(ctx context.Context, name string, before int64, limit int) ([]StoredEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT e.id, e.name, e.ts, e.source, e.distinct_id, COALESCE(k.name, ik.name, ''), e.props
		FROM app_events e
		LEFT JOIN api_keys k ON k.id = e.key_id
		LEFT JOIN ingest_keys ik ON ik.id = e.ingest_key_id
		WHERE e.project_id = $4 AND ($1 = '' OR e.name = $1) AND ($2::bigint = 0 OR e.id < $2)
		ORDER BY e.id DESC LIMIT $3`, name, before, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredEvent{}
	for rows.Next() {
		var e StoredEvent
		if err := rows.Scan(&e.ID, &e.Name, &e.Time, &e.Source, &e.DistinctID, &e.App, &e.Props); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventName summarises one event name over the schema window.
type EventName struct {
	Name     string
	Count    int64
	LastSeen time.Time
	Apps     []string
}

// EventField is a property discovered in recent events. Values are sampled from
// the newest SchemaSample events, so counts describe the sample, not all time.
type EventField struct {
	Key      string
	Type     string // number, string, boolean, object, array, null
	Seen     int64
	Distinct int64
	Events   []string
	Examples []string
	Min, Max *float64
}

// SchemaSample bounds how many recent events field discovery reads.
const SchemaSample = 20000

// EventSchema describes what apps have sent since `since`: event names with
// counts, and every top-level property with its type and examples.
func (s *Store) EventSchema(ctx context.Context, since time.Time) ([]EventName, []EventField, int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	names := []EventName{}
	rows, err := s.db.Query(ctx, `
		SELECT e.name, count(*), max(e.ts), COALESCE(array_remove(array_agg(DISTINCT COALESCE(k.name, ik.name)), NULL), '{}')
		FROM app_events e
		LEFT JOIN api_keys k ON k.id = e.key_id
		LEFT JOIN ingest_keys ik ON ik.id = e.ingest_key_id
		WHERE e.project_id = $2 AND e.ts >= $1 GROUP BY e.name ORDER BY count(*) DESC LIMIT 200`, since, projectID)
	if err != nil {
		return nil, nil, 0, err
	}
	for rows.Next() {
		var n EventName
		if err := rows.Scan(&n.Name, &n.Count, &n.LastSeen, &n.Apps); err != nil {
			rows.Close()
			return nil, nil, 0, err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, 0, err
	}

	var sampled int64
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM app_events WHERE project_id = $3 AND ts >= $1 ORDER BY ts DESC LIMIT $2) s`, since, SchemaSample, projectID).Scan(&sampled); err != nil {
		return nil, nil, 0, err
	}
	fields := []EventField{}
	rows, err = s.db.Query(ctx, `
		WITH s AS (SELECT name, props FROM app_events WHERE project_id = $3 AND ts >= $1 ORDER BY ts DESC LIMIT $2)
		SELECT kv.key, jsonb_typeof(kv.value), count(*), count(DISTINCT kv.value),
		       (array_agg(DISTINCT s.name))[1:20],
		       (array_agg(DISTINCT left(kv.value #>> '{}', 80)))[1:5],
		       min((kv.value #>> '{}')::float8) FILTER (WHERE jsonb_typeof(kv.value) = 'number'),
		       max((kv.value #>> '{}')::float8) FILTER (WHERE jsonb_typeof(kv.value) = 'number')
		FROM s CROSS JOIN LATERAL jsonb_each(s.props) AS kv
		GROUP BY 1, 2 ORDER BY 3 DESC, 1 LIMIT 300`, since, SchemaSample, projectID)
	if err != nil {
		return nil, nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var f EventField
		if err := rows.Scan(&f.Key, &f.Type, &f.Seen, &f.Distinct, &f.Events, &f.Examples, &f.Min, &f.Max); err != nil {
			return nil, nil, 0, err
		}
		fields = append(fields, f)
	}
	return names, fields, sampled, rows.Err()
}

// Measures an app can ask for. Additive ones fold small groups into "Other".
var measureSQL = map[string]string{
	"count":  "count(*)::float8",
	"unique": "count(DISTINCT distinct_id)::float8",
	"sum":    "sum(%[1]s)",
	"avg":    "avg(%[1]s)",
	"min":    "min(%[1]s)",
	"max":    "max(%[1]s)",
	"p50":    "percentile_cont(0.5) WITHIN GROUP (ORDER BY %[1]s)",
	"p95":    "percentile_cont(0.95) WITHIN GROUP (ORDER BY %[1]s)",
	"p99":    "percentile_cont(0.99) WITHIN GROUP (ORDER BY %[1]s)",
}

// MeasureNeedsField reports whether a measure aggregates a numeric property.
func MeasureNeedsField(m string) bool { return m != "count" && m != "unique" }

// ValidMeasure reports whether m is a measure name the query understands.
func ValidMeasure(m string) bool { _, ok := measureSQL[m]; return ok }

func additive(m string) bool { return m == "count" || m == "sum" }

// EventFilter keeps events whose property equals (eq) or differs from (neq) a value.
type EventFilter struct {
	Field string
	Op    string
	Value string
}

// MeasureQuery asks for one number per time bucket, optionally split by a property.
type MeasureQuery struct {
	Event   string
	Measure string
	Field   string // dotted path into properties, e.g. usage.input_tokens
	GroupBy string // dotted path; empty for one series
	Where   []EventFilter
	From    time.Time
	To      time.Time
	Step    time.Duration
}

// MeasureSeries is one group's buckets (nil where no event fell) and its value over the whole range.
type MeasureSeries struct {
	Key    string
	Values []*float64
	Value  *float64
}

// MaxGroups is how many groups a measure returns before the rest fold into "Other".
const MaxGroups = 8

// QueryMeasure runs a measure. Property paths are bound as parameters, never
// spliced into SQL; only the aggregate comes from a fixed list.
func (s *Store) QueryMeasure(ctx context.Context, q MeasureQuery) ([]MeasureSeries, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, false, err
	}
	tmpl, ok := measureSQL[q.Measure]
	if !ok {
		return nil, false, ErrInvalid
	}
	args := []any{q.Event, q.From, q.To, projectID}
	param := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	agg := tmpl
	if MeasureNeedsField(q.Measure) {
		p := param(path(q.Field))
		agg = fmt.Sprintf(tmpl, fmt.Sprintf("(CASE WHEN jsonb_typeof(props #> %[1]s) = 'number' THEN (props #>> %[1]s)::float8 END)", p))
	}
	group := "'all'"
	if q.GroupBy != "" {
		group = fmt.Sprintf("COALESCE(props #>> %s, '(none)')", param(path(q.GroupBy)))
	}
	var where strings.Builder
	for _, f := range q.Where {
		op := "="
		if f.Op == "neq" {
			op = "IS DISTINCT FROM"
		}
		fmt.Fprintf(&where, " AND props #>> %s %s %s", param(path(f.Field)), op, param(f.Value))
	}
	base := "FROM app_events WHERE project_id = $4 AND name = $1 AND ts >= $2 AND ts < $3" + where.String()

	// Whole-range value per group, for ranking and for breakdowns.
	overall := map[string]*float64{}
	rows, err := s.db.Query(ctx, fmt.Sprintf("SELECT %s AS g, %s AS v %s GROUP BY 1", group, agg, base), args...)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var g string
		var v *float64
		if err := rows.Scan(&g, &v); err != nil {
			rows.Close()
			return nil, false, err
		}
		overall[g] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	n := int(q.To.Sub(q.From) / q.Step)
	if q.To.Sub(q.From)%q.Step != 0 {
		n++
	}
	stepArg := param(q.Step.Seconds())
	rows, err = s.db.Query(ctx, fmt.Sprintf("SELECT date_bin(make_interval(secs => %s), ts, $2) AS b, %s AS g, %s AS v %s GROUP BY 1, 2", stepArg, group, agg, base), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	buckets := map[string][]*float64{}
	for rows.Next() {
		var b time.Time
		var g string
		var v *float64
		if err := rows.Scan(&b, &g, &v); err != nil {
			return nil, false, err
		}
		i := int(b.Sub(q.From) / q.Step)
		if i < 0 || i >= n {
			continue
		}
		if buckets[g] == nil {
			buckets[g] = make([]*float64, n)
		}
		buckets[g][i] = v
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	keys := make([]string, 0, len(overall))
	for k := range overall {
		keys = append(keys, k)
	}
	val := func(k string) float64 {
		if v := overall[k]; v != nil {
			return *v
		}
		return 0
	}
	sort.Slice(keys, func(i, j int) bool {
		if val(keys[i]) != val(keys[j]) {
			return val(keys[i]) > val(keys[j])
		}
		return keys[i] < keys[j]
	})
	out := []MeasureSeries{}
	for i, k := range keys {
		if i == MaxGroups {
			break
		}
		values := buckets[k]
		if values == nil {
			values = make([]*float64, n)
		}
		out = append(out, MeasureSeries{Key: k, Values: values, Value: overall[k]})
	}
	truncated := len(keys) > MaxGroups
	if truncated && additive(q.Measure) {
		other := MeasureSeries{Key: "Other", Values: make([]*float64, n)}
		var total float64
		for _, k := range keys[MaxGroups:] {
			total += val(k)
			for i, v := range buckets[k] {
				if v == nil {
					continue
				}
				sum := *v
				if other.Values[i] != nil {
					sum += *other.Values[i]
				}
				other.Values[i] = &sum
			}
		}
		other.Value = &total
		out = append(out, other)
		truncated = false
	}
	return out, truncated, nil
}

func path(dotted string) []string { return strings.Split(dotted, ".") }

// PruneEvents deletes events older than the retention window.
func (s *Store) PruneEvents(ctx context.Context, retentionDays int) error {
	_, err := s.db.Exec(ctx, `DELETE FROM app_events WHERE ts < now() - $1 * interval '1 day'`, retentionDays)
	return err
}

// PruneEventsByModule deletes events older than each project's enabled
// analytics retention window, falling back to fallbackDays when unset or disabled.
func (s *Store) PruneEventsByModule(ctx context.Context, fallbackDays int) error {
	_, err := s.db.Exec(ctx, `
		DELETE FROM app_events ae
		WHERE ae.ts < now() - COALESCE(
			(SELECT pm.retention_days FROM project_module pm WHERE pm.project_id = ae.project_id AND pm.module = 'analytics' AND pm.enabled),
			$1
		) * interval '1 day'`, fallbackDays)
	return err
}
