package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// InsertProductEvents writes product events and maintains the project-scoped
// person identity tables transactionally.
func (s *PGStore) InsertProductEvents(ctx context.Context, events []ProductEvent) error {
	if s == nil || !s.Enabled() || len(events) == 0 {
		return nil
	}
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i := range events {
		ev := events[i]
		if strings.TrimSpace(ev.ProjectID) == "" {
			return fmt.Errorf("%w: product event project id is required", ErrBadQuery)
		}
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Now().UTC()
		} else {
			ev.Timestamp = ev.Timestamp.UTC()
		}
		if ev.EventID == "" {
			ev.EventID = derivedEventID(ev)
		}
		pid := ev.PersonID
		if ev.DistinctID != "" && pid == "" {
			var mapped string
			err := tx.QueryRow(ctx, `SELECT person_id FROM telemetry_person_distinct_ids
				WHERE project_id = $1 AND distinct_id = $2`, ev.ProjectID, ev.DistinctID).Scan(&mapped)
			if err == nil && mapped != "" {
				pid = mapped
			} else if ev.AliasDistinctID != "" {
				_ = tx.QueryRow(ctx, `SELECT person_id FROM telemetry_person_distinct_ids
					WHERE project_id = $1 AND distinct_id = $2`, ev.ProjectID, ev.AliasDistinctID).Scan(&mapped)
				if mapped != "" {
					pid = mapped
				}
			}
		}
		if pid == "" && ev.DistinctID != "" {
			pid = PersonID(ev.ProjectID, ev.DistinctID)
		}
		if pid == "" {
			pid = PersonID(ev.ProjectID, ev.PersonID)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO telemetry_product_events
			(project_id, event_id, workspace_id, ts, event, distinct_id, person_id, properties, source)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9)
			ON CONFLICT (project_id, event_id) DO NOTHING`,
			ev.ProjectID, ev.EventID, ev.WorkspaceID, ev.Timestamp, ev.Event, ev.DistinctID, pid,
			jsonMapJSON(nonNilMap(ev.Properties)), ev.Source); err != nil {
			return fmt.Errorf("telemetry: insert product event: %w", err)
		}
		distincts := []string{}
		if ev.DistinctID != "" {
			distincts = append(distincts, ev.DistinctID)
		}
		if ev.AliasDistinctID != "" && ev.AliasDistinctID != ev.DistinctID {
			distincts = append(distincts, ev.AliasDistinctID)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO telemetry_persons
			(project_id, person_id, properties, distinct_ids, first_seen_at, last_seen_at, updated_at)
			VALUES ($1,$2, $3::jsonb || $4::jsonb, $5, $6, $6, now())
			ON CONFLICT (project_id, person_id) DO UPDATE SET
				properties = (($3::jsonb || telemetry_persons.properties) || $4::jsonb),
				distinct_ids = ARRAY(SELECT DISTINCT unnest(telemetry_persons.distinct_ids || $5::text[])),
				first_seen_at = LEAST(telemetry_persons.first_seen_at, EXCLUDED.first_seen_at),
				last_seen_at = GREATEST(telemetry_persons.last_seen_at, EXCLUDED.last_seen_at),
				updated_at = now()`,
			ev.ProjectID, pid, jsonMapJSON(ev.SetOnceProperties), jsonMapJSON(ev.SetProperties),
			distincts, ev.Timestamp); err != nil {
			return fmt.Errorf("telemetry: upsert person: %w", err)
		}
		for _, did := range distincts {
			if _, err := tx.Exec(ctx, `INSERT INTO telemetry_person_distinct_ids
				(project_id, distinct_id, person_id, first_seen_at, last_seen_at)
				VALUES ($1,$2,$3,$4,$4)
				ON CONFLICT (project_id, distinct_id) DO UPDATE SET
					person_id = EXCLUDED.person_id,
					first_seen_at = LEAST(telemetry_person_distinct_ids.first_seen_at, EXCLUDED.first_seen_at),
					last_seen_at = GREATEST(telemetry_person_distinct_ids.last_seen_at, EXCLUDED.last_seen_at)`,
				ev.ProjectID, did, pid, ev.Timestamp); err != nil {
				return fmt.Errorf("telemetry: upsert person distinct id: %w", err)
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *PGStore) productReady(ctx context.Context, projectID string) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	return nil
}

// AnalyticsOverview computes web analytics KPIs, breakdowns and web vitals.
func (s *PGStore) AnalyticsOverview(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsOverview, error) {
	if err := s.productReady(ctx, f.ProjectID); err != nil {
		return AnalyticsOverview{}, err
	}
	label := rangeLabel(f.Start, f.End)
	out := AnalyticsOverview{
		Range: label, TopPages: []AnalyticsBreakdownItem{}, TopReferrers: []AnalyticsBreakdownItem{},
		Countries: []AnalyticsBreakdownItem{}, Devices: []AnalyticsBreakdownItem{},
	}
	if !f.End.After(f.Start) {
		return out, nil
	}
	start, end := f.Start.UTC(), f.End.UTC()
	project := f.ProjectID
	qctx, cancel := context.WithTimeout(ctx, analyticsReadTimeout)
	defer cancel()

	var visitors, pageviews, sessions int64
	if err := s.pool.QueryRow(qctx, `SELECT
		count(DISTINCT COALESCE(NULLIF(person_id, ''), distinct_id)),
		count(*) FILTER (WHERE event = '$pageview' OR COALESCE(properties->>'$current_url', '') <> ''),
		count(DISTINCT CASE WHEN COALESCE(properties->>'$session_id', '') <> ''
			THEN distinct_id || ':' || (properties->>'$session_id')
			ELSE distinct_id || ':' || to_char(date_trunc('hour', ts), 'YYYY-MM-DD HH24') END)
		FROM telemetry_product_events WHERE project_id = $1 AND ts >= $2 AND ts <= $3`,
		project, start, end).Scan(&visitors, &pageviews, &sessions); err != nil {
		return AnalyticsOverview{}, fmt.Errorf("telemetry: analytics overview totals: %w", err)
	}
	out.Visitors = float64(visitors)
	out.Pageviews = float64(pageviews)
	out.Sessions = float64(sessions)

	var sessionTotal, bounced int64
	var avgSeconds float64
	if err := s.pool.QueryRow(qctx, `SELECT count(*), count(*) FILTER (WHERE pv = 1),
		COALESCE(avg(least(greatest(dur_s, 0), 14400)), 0)
		FROM (
			SELECT CASE WHEN COALESCE(properties->>'$session_id', '') <> ''
				THEN distinct_id || ':' || (properties->>'$session_id')
				ELSE distinct_id || ':' || to_char(date_trunc('hour', ts), 'YYYY-MM-DD HH24') END AS sk,
				count(*) FILTER (WHERE event = '$pageview' OR COALESCE(properties->>'$current_url', '') <> '') AS pv,
				extract(epoch from (max(ts) - min(ts))) AS dur_s
			FROM telemetry_product_events WHERE project_id = $1 AND ts >= $2 AND ts <= $3
			GROUP BY sk
		) s`, project, start, end).Scan(&sessionTotal, &bounced, &avgSeconds); err != nil {
		return AnalyticsOverview{}, fmt.Errorf("telemetry: analytics session stats: %w", err)
	}
	if sessionTotal > 0 {
		out.BounceRate = float64(bounced) / float64(sessionTotal) * 100
		out.AvgSessionSeconds = avgSeconds
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = analyticsBreakdownSize
	}
	pathExpr := `COALESCE(NULLIF(properties->>'$pathname', ''),
		NULLIF(substring(COALESCE(properties->>'$current_url', '') FROM '^[a-zA-Z][a-zA-Z0-9+.-]*://[^/]+(/[^?#]*)'), ''),
		CASE WHEN left(COALESCE(properties->>'$current_url', ''), 1) = '/'
			THEN regexp_replace(properties->>'$current_url', '[?#].*$', '') ELSE '' END)`
	var err error
	if out.TopPages, err = s.pgAnalyticsBreakdown(qctx, project, start, end, pathExpr,
		`(event = '$pageview' OR COALESCE(properties->>'$current_url', '') <> '')`, limit); err != nil {
		return AnalyticsOverview{}, err
	}
	refExpr := `COALESCE(NULLIF(properties->>'$referring_domain', ''), COALESCE(properties->>'$referrer', ''))`
	if out.TopReferrers, err = s.pgAnalyticsBreakdown(qctx, project, start, end, refExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	countryExpr := `COALESCE(NULLIF(properties->>'$geoip_country_code', ''), COALESCE(properties->>'country', ''))`
	if out.Countries, err = s.pgAnalyticsBreakdown(qctx, project, start, end, countryExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	deviceExpr := `COALESCE(NULLIF(properties->>'$device', ''), NULLIF(properties->>'$browser', ''),
		NULLIF(properties->>'device', ''), COALESCE(properties->>'browser', ''))`
	if out.Devices, err = s.pgAnalyticsBreakdown(qctx, project, start, end, deviceExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	if out.Vitals, err = s.pgAnalyticsVitals(qctx, project, start, end); err != nil {
		return AnalyticsOverview{}, err
	}
	return out, nil
}

func (s *PGStore) pgAnalyticsBreakdown(qctx context.Context, projectID string, start, end time.Time, valueExpr, extraWhere string, limit int) ([]AnalyticsBreakdownItem, error) {
	stmt := `SELECT (` + valueExpr + `) AS label, count(*) AS value
		FROM telemetry_product_events
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND (` + valueExpr + `) <> ''`
	if extraWhere != "" {
		stmt += ` AND (` + extraWhere + `)`
	}
	stmt += ` GROUP BY label ORDER BY value DESC, label ASC LIMIT $4`
	rows, err := s.pool.Query(qctx, stmt, projectID, start, end, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: analytics breakdown: %w", err)
	}
	defer rows.Close()
	out := []AnalyticsBreakdownItem{}
	for rows.Next() {
		var item AnalyticsBreakdownItem
		var value int64
		if err := rows.Scan(&item.Label, &value); err != nil {
			return nil, fmt.Errorf("telemetry: scan analytics breakdown: %w", err)
		}
		item.Value = float64(value)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *PGStore) pgAnalyticsVitals(qctx context.Context, projectID string, start, end time.Time) (WebVitalsSummary, error) {
	rows, err := s.pool.Query(qctx, `SELECT event, properties FROM telemetry_product_events
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3
		  AND (event = '$web_vitals'
		    OR COALESCE(properties->>'$web_vitals_lcp', '') <> ''
		    OR COALESCE(properties->>'$web_vitals_cls', '') <> ''
		    OR COALESCE(properties->>'$web_vitals_inp', '') <> ''
		    OR COALESCE(properties->>'$web_vitals_ttfb', '') <> '')
		LIMIT 5000`, projectID, start, end)
	if err != nil {
		return WebVitalsSummary{}, fmt.Errorf("telemetry: analytics vitals: %w", err)
	}
	defer rows.Close()
	var acc vitalAccumulator
	for rows.Next() {
		var event string
		var raw []byte
		if err := rows.Scan(&event, &raw); err != nil {
			return WebVitalsSummary{}, err
		}
		props := decodeStringMap(raw)
		if len(props) == 0 {
			continue
		}
		contributed := false
		if metric := props["metric"]; metric != "" {
			if value, ok := parseVitalValue(props["value"]); ok {
				acc.add(metric, value)
				contributed = true
			}
		}
		for _, d := range []struct{ key, metric string }{
			{"$web_vitals_lcp", "lcp"}, {"$web_vitals_cls", "cls"},
			{"$web_vitals_inp", "inp"}, {"$web_vitals_ttfb", "ttfb"},
		} {
			if rawVal, ok := props[d.key]; ok && strings.TrimSpace(rawVal) != "" {
				if value, ok := parseVitalValue(rawVal); ok {
					acc.add(d.metric, value)
					contributed = true
				}
			}
		}
		if contributed {
			acc.samples++
		}
	}
	return acc.summary(), rows.Err()
}

// AnalyticsTrends groups one event over time with optional breakdown.
func (s *PGStore) AnalyticsTrends(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsTrends, error) {
	if err := s.productReady(ctx, f.ProjectID); err != nil {
		return AnalyticsTrends{}, err
	}
	event := f.Event
	if event == "" {
		event = "$pageview"
	}
	label := rangeLabel(f.Start, f.End)
	interval := "day"
	bucketSec := int64(24 * 60 * 60)
	if label == "24h" {
		interval = "hour"
		bucketSec = 3600
	}
	out := AnalyticsTrends{Event: event, Range: label, Interval: interval, Series: []AnalyticsSeries{}}
	if !f.End.After(f.Start) {
		return out, nil
	}
	start, end := f.Start.UTC(), f.End.UTC()
	startBucket := floorUnix(start.Unix(), bucketSec)
	endBucket := floorUnix(end.Unix(), bucketSec)
	buckets := []int64{}
	for b := startBucket; b <= endBucket; b += bucketSec {
		buckets = append(buckets, b)
	}
	counts := map[string]map[int64]uint64{}
	add := func(label string, bucket int64, count uint64) {
		if counts[label] == nil {
			counts[label] = map[int64]uint64{}
		}
		counts[label][bucket] = count
	}
	qctx, cancel := context.WithTimeout(ctx, analyticsReadTimeout)
	defer cancel()
	if f.Breakdown == "" {
		rows, err := s.pool.Query(qctx, `SELECT (floor(extract(epoch from ts) / $1)::bigint * $1) AS b, count(*)
			FROM telemetry_product_events WHERE project_id = $2 AND event = $3 AND ts >= $4 AND ts <= $5
			GROUP BY b`, bucketSec, f.ProjectID, event, start, end)
		if err != nil {
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends: %w", err)
		}
		for rows.Next() {
			var b, cnt int64
			if err := rows.Scan(&b, &cnt); err != nil {
				rows.Close()
				return AnalyticsTrends{}, err
			}
			add("(all)", b, uint64(cnt))
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return AnalyticsTrends{}, err
		}
		rows.Close()
		if _, ok := counts["(all)"]; !ok {
			counts["(all)"] = map[int64]uint64{}
		}
	} else {
		rows, err := s.pool.Query(qctx, `SELECT (floor(extract(epoch from ts) / $1)::bigint * $1) AS b,
			COALESCE(NULLIF(properties->>$2, ''), '(none)') AS lbl, count(*)
			FROM telemetry_product_events WHERE project_id = $3 AND event = $4 AND ts >= $5 AND ts <= $6
			GROUP BY b, lbl`, bucketSec, f.Breakdown, f.ProjectID, event, start, end)
		if err != nil {
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends breakdown: %w", err)
		}
		for rows.Next() {
			var b, cnt int64
			var lbl string
			if err := rows.Scan(&b, &lbl, &cnt); err != nil {
				rows.Close()
				return AnalyticsTrends{}, err
			}
			add(lbl, b, uint64(cnt))
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return AnalyticsTrends{}, err
		}
		rows.Close()
	}
	type seriesTotal struct {
		label string
		total uint64
	}
	totals := make([]seriesTotal, 0, len(counts))
	for label, points := range counts {
		var total uint64
		for _, v := range points {
			total += v
		}
		totals = append(totals, seriesTotal{label: label, total: total})
	}
	sort.Slice(totals, func(i, j int) bool {
		if totals[i].total != totals[j].total {
			return totals[i].total > totals[j].total
		}
		return totals[i].label < totals[j].label
	})
	if len(totals) > 20 {
		totals = totals[:20]
	}
	for _, st := range totals {
		series := AnalyticsSeries{Label: st.label, Points: make([]AnalyticsPoint, 0, len(buckets))}
		for _, b := range buckets {
			series.Points = append(series.Points, AnalyticsPoint{T: time.Unix(b, 0).UTC(), Value: float64(counts[st.label][b])})
		}
		out.Series = append(out.Series, series)
	}
	return out, nil
}

// AnalyticsFunnels counts distinct persons reaching each ordered step.
func (s *PGStore) AnalyticsFunnels(ctx context.Context, projectID string, steps []string, start, end time.Time) (AnalyticsFunnels, error) {
	out := AnalyticsFunnels{Steps: []AnalyticsFunnelStep{}}
	if err := s.productReady(ctx, projectID); err != nil {
		return out, err
	}
	if len(steps) == 0 {
		return out, nil
	}
	zero := func() {
		out.Steps = make([]AnalyticsFunnelStep, 0, len(steps))
		for _, step := range steps {
			out.Steps = append(out.Steps, AnalyticsFunnelStep{Event: step})
		}
	}
	if !end.After(start) {
		zero()
		return out, nil
	}
	window := end.Sub(start)
	if window > 31*24*time.Hour {
		window = 31 * 24 * time.Hour
	}
	rows, err := s.pool.Query(ctx, `SELECT COALESCE(NULLIF(person_id, ''), distinct_id) AS uid, event, ts
		FROM telemetry_product_events
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND event = ANY($4)
		ORDER BY uid ASC, ts ASC`, projectID, start.UTC(), end.UTC(), steps)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics funnels: %w", err)
	}
	defer rows.Close()
	type progress struct {
		level int
		first time.Time
	}
	byUser := map[string]*progress{}
	for rows.Next() {
		var uid, event string
		var ts time.Time
		if err := rows.Scan(&uid, &event, &ts); err != nil {
			return out, err
		}
		p := byUser[uid]
		if p == nil {
			p = &progress{}
			byUser[uid] = p
		}
		if p.level >= len(steps) {
			continue
		}
		if event != steps[p.level] {
			continue
		}
		if p.level > 0 && ts.Sub(p.first) > window {
			continue
		}
		if p.level == 0 {
			p.first = ts
		}
		p.level++
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	levels := map[int]uint64{}
	levels[0] = uint64(len(byUser))
	for _, p := range byUser {
		levels[p.level]++
	}
	counts := make([]uint64, len(steps)+1)
	for level, users := range levels {
		if level > len(steps) {
			level = len(steps)
		}
		for i := 1; i <= level; i++ {
			counts[i] += users
		}
	}
	first := counts[1]
	for i, step := range steps {
		count := counts[i+1]
		rate := 0.0
		if first > 0 {
			rate = float64(count) / float64(first) * 100
		}
		out.Steps = append(out.Steps, AnalyticsFunnelStep{Event: step, Count: float64(count), ConversionRate: rate})
	}
	return out, nil
}

// AnalyticsRetention builds day cohorts from the start event and counts
// returning persons for the return event over 8 day periods.
func (s *PGStore) AnalyticsRetention(ctx context.Context, projectID, startEvent, returnEvent string, start, end time.Time) (AnalyticsRetention, error) {
	out := AnalyticsRetention{Periods: 8, Cohorts: []AnalyticsCohort{}}
	if err := s.productReady(ctx, projectID); err != nil {
		return out, err
	}
	if startEvent == "" {
		startEvent = "$pageview"
	}
	if returnEvent == "" {
		returnEvent = "$pageview"
	}
	if !end.After(start) {
		return out, nil
	}
	if end.Sub(start) > 60*24*time.Hour {
		start = end.Add(-60 * 24 * time.Hour)
	}
	startUTC, endUTC := start.UTC(), end.UTC()
	qctx, cancel := context.WithTimeout(ctx, analyticsReadTimeout)
	defer cancel()
	cohortRows, err := s.pool.Query(qctx, `SELECT day, count(*) FROM (
		SELECT COALESCE(NULLIF(person_id, ''), distinct_id) AS uid,
			floor(extract(epoch from min(ts)) / 86400)::bigint AS day
		FROM telemetry_product_events
		WHERE project_id = $1 AND event = $2 AND ts >= $3 AND ts <= $4
		GROUP BY uid
	) c GROUP BY day ORDER BY day ASC LIMIT 60`, projectID, startEvent, startUTC, endUTC)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics retention cohorts: %w", err)
	}
	cohortsByDay := map[int64]*AnalyticsCohort{}
	for cohortRows.Next() {
		var day, size int64
		if err := cohortRows.Scan(&day, &size); err != nil {
			cohortRows.Close()
			return out, err
		}
		cohortsByDay[day] = &AnalyticsCohort{Date: time.Unix(day*86400, 0).UTC(), Size: int(size), Values: make([]int, out.Periods)}
	}
	if err := cohortRows.Err(); err != nil {
		cohortRows.Close()
		return out, err
	}
	cohortRows.Close()
	retRows, err := s.pool.Query(qctx, `SELECT c.day,
		floor(extract(epoch from r.ts) / 86400)::bigint - c.day AS off,
		count(DISTINCT c.uid)
		FROM (
			SELECT COALESCE(NULLIF(person_id, ''), distinct_id) AS uid,
				floor(extract(epoch from min(ts)) / 86400)::bigint AS day
			FROM telemetry_product_events
			WHERE project_id = $1 AND event = $2 AND ts >= $3 AND ts <= $4
			GROUP BY uid
		) c
		JOIN telemetry_product_events r
		  ON r.project_id = $1
		 AND COALESCE(NULLIF(r.person_id, ''), r.distinct_id) = c.uid
		 AND r.event = $5 AND r.ts >= $3 AND r.ts <= $4
		WHERE (floor(extract(epoch from r.ts) / 86400)::bigint - c.day) >= 0
		  AND (floor(extract(epoch from r.ts) / 86400)::bigint - c.day) < 8
		GROUP BY c.day, off ORDER BY c.day, off`, projectID, startEvent, startUTC, endUTC, returnEvent)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics retention returns: %w", err)
	}
	for retRows.Next() {
		var day, off, users int64
		if err := retRows.Scan(&day, &off, &users); err != nil {
			retRows.Close()
			return out, err
		}
		if cohort := cohortsByDay[day]; cohort != nil && off >= 0 && off < int64(out.Periods) {
			cohort.Values[off] = int(users)
		}
	}
	if err := retRows.Err(); err != nil {
		retRows.Close()
		return out, err
	}
	retRows.Close()
	days := make([]int64, 0, len(cohortsByDay))
	for day := range cohortsByDay {
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })
	for _, day := range days {
		out.Cohorts = append(out.Cohorts, *cohortsByDay[day])
	}
	return out, nil
}

// AnalyticsPersons lists person profiles with optional search.
func (s *PGStore) AnalyticsPersons(ctx context.Context, projectID, search string, limit int) ([]AnalyticsPerson, error) {
	if err := s.productReady(ctx, projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = analyticsDefaultLimit
	}
	qctx, cancel := context.WithTimeout(ctx, analyticsReadTimeout)
	defer cancel()
	var count int64
	if err := s.pool.QueryRow(qctx, `SELECT count(*) FROM telemetry_persons WHERE project_id = $1`, projectID).Scan(&count); err != nil {
		return nil, fmt.Errorf("telemetry: count persons: %w", err)
	}
	if count == 0 {
		return s.pgPersonsFromEvents(qctx, projectID, search, limit)
	}
	rows, err := s.pool.Query(qctx, `SELECT person_id, properties, distinct_ids, first_seen_at, last_seen_at
		FROM telemetry_persons WHERE project_id = $1
		AND ($2 = '' OR distinct_ids::text ILIKE '%' || $2 || '%' OR properties::text ILIKE '%' || $2 || '%')
		ORDER BY last_seen_at DESC, person_id ASC LIMIT $3`, projectID, search, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list persons: %w", err)
	}
	defer rows.Close()
	type agg struct {
		events, errors int64
		lastEvent      string
	}
	aggs := map[string]agg{}
	aggRows, err := s.pool.Query(qctx, `SELECT COALESCE(NULLIF(person_id, ''), distinct_id) AS key,
		count(*), count(*) FILTER (WHERE event = '$exception'),
		(array_agg(event ORDER BY ts DESC))[1]
		FROM telemetry_product_events WHERE project_id = $1 GROUP BY key`, projectID)
	if err == nil {
		for aggRows.Next() {
			var key string
			var a agg
			if err := aggRows.Scan(&key, &a.events, &a.errors, &a.lastEvent); err == nil {
				aggs[key] = a
			}
		}
		aggRows.Close()
	}
	out := []AnalyticsPerson{}
	for rows.Next() {
		var pid string
		var propsRaw []byte
		var distincts []string
		var firstSeen, lastSeen time.Time
		if err := rows.Scan(&pid, &propsRaw, &distincts, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}
		a := aggs[pid]
		out = append(out, AnalyticsPerson{
			ID: pid, DistinctIDs: uniqueStrings(distincts),
			Properties:  mapStringStringToAny(decodeStringMap(propsRaw)),
			FirstSeenAt: firstSeen.UTC(), LastSeenAt: lastSeen.UTC(),
			EventCount: int(a.events), ErrorCount: int(a.errors), LastEvent: a.lastEvent,
		})
	}
	return out, rows.Err()
}

func (s *PGStore) pgPersonsFromEvents(qctx context.Context, projectID, search string, limit int) ([]AnalyticsPerson, error) {
	rows, err := s.pool.Query(qctx, `SELECT COALESCE(NULLIF(person_id, ''), distinct_id) AS key,
		(array_agg(properties ORDER BY ts DESC))[1] AS props,
		array_agg(DISTINCT distinct_id), min(ts), max(ts), count(*),
		count(*) FILTER (WHERE event = '$exception'),
		(array_agg(event ORDER BY ts DESC))[1] AS last_event
		FROM telemetry_product_events WHERE project_id = $1
		GROUP BY key ORDER BY max(ts) DESC, key ASC LIMIT 5000`, projectID)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list persons from events: %w", err)
	}
	defer rows.Close()
	needle := strings.ToLower(strings.TrimSpace(search))
	out := []AnalyticsPerson{}
	for rows.Next() {
		var key string
		var propsRaw []byte
		var distincts []string
		var firstSeen, lastSeen time.Time
		var eventCount, errorCount int64
		var lastEvent string
		if err := rows.Scan(&key, &propsRaw, &distincts, &firstSeen, &lastSeen, &eventCount, &errorCount, &lastEvent); err != nil {
			return nil, err
		}
		props := decodeStringMap(propsRaw)
		distincts = uniqueStrings(distincts)
		if needle != "" && !personMatchesSearch(props, distincts, needle) {
			continue
		}
		out = append(out, AnalyticsPerson{
			ID: key, DistinctIDs: distincts, Properties: mapStringStringToAny(props),
			FirstSeenAt: firstSeen.UTC(), LastSeenAt: lastSeen.UTC(),
			EventCount: int(eventCount), ErrorCount: int(errorCount), LastEvent: lastEvent,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// AnalyticsPersonDetail returns one person profile, recent events and sessions.
func (s *PGStore) AnalyticsPersonDetail(ctx context.Context, projectID, personID string, sessionLimit int) (AnalyticsPersonDetail, error) {
	out := AnalyticsPersonDetail{Events: []AnalyticsPersonEvent{}, Sessions: []ReplaySessionSummary{}}
	if err := s.productReady(ctx, projectID); err != nil {
		return out, err
	}
	if strings.TrimSpace(personID) == "" {
		return out, ErrPersonNotFound
	}
	qctx, cancel := context.WithTimeout(ctx, analyticsReadTimeout)
	defer cancel()
	pid := ""
	var direct int64
	if err := s.pool.QueryRow(qctx, `SELECT count(*) FROM telemetry_persons WHERE project_id = $1 AND person_id = $2`, projectID, personID).Scan(&direct); err != nil {
		return out, fmt.Errorf("telemetry: find person: %w", err)
	}
	if direct > 0 {
		pid = personID
	}
	if pid == "" {
		var mapped string
		_ = s.pool.QueryRow(qctx, `SELECT person_id FROM telemetry_person_distinct_ids WHERE project_id = $1 AND distinct_id = $2`, projectID, personID).Scan(&mapped)
		if mapped != "" {
			pid = mapped
		}
	}
	if pid == "" {
		var events int64
		if err := s.pool.QueryRow(qctx, `SELECT count(*) FROM telemetry_product_events WHERE project_id = $1 AND (person_id = $2 OR distinct_id = $2)`, projectID, personID).Scan(&events); err != nil {
			return out, fmt.Errorf("telemetry: find person events: %w", err)
		}
		if events > 0 {
			pid = personID
		}
	}
	if pid == "" {
		return out, ErrPersonNotFound
	}
	// Person row (may not exist for event-only identities).
	var propsRaw []byte
	var distincts []string
	var firstSeen, lastSeen time.Time
	havePerson := false
	if err := s.pool.QueryRow(qctx, `SELECT properties, distinct_ids, first_seen_at, last_seen_at FROM telemetry_persons
		WHERE project_id = $1 AND person_id = $2`, projectID, pid).Scan(&propsRaw, &distincts, &firstSeen, &lastSeen); err == nil {
		havePerson = true
	}
	// Identity mappings.
	mrows, err := s.pool.Query(qctx, `SELECT distinct_id, person_id FROM telemetry_person_distinct_ids
		WHERE project_id = $1 AND person_id = $2`, projectID, pid)
	if err != nil {
		return out, fmt.Errorf("telemetry: load person mappings: %w", err)
	}
	mappingDistincts := []string{}
	for mrows.Next() {
		var did, _pid string
		if err := mrows.Scan(&did, &_pid); err != nil {
			mrows.Close()
			return out, err
		}
		mappingDistincts = append(mappingDistincts, did)
	}
	mrows.Close()

	var eventCount, errorCount int64
	var lastEvent string
	var firstEvent, lastEventAt time.Time
	if err := s.pool.QueryRow(qctx, `SELECT count(*), count(*) FILTER (WHERE event = '$exception'),
		(array_agg(event ORDER BY ts DESC))[1], min(ts), max(ts)
		FROM telemetry_product_events WHERE project_id = $1 AND COALESCE(NULLIF(person_id, ''), distinct_id) = $2`,
		projectID, pid).Scan(&eventCount, &errorCount, &lastEvent, &firstEvent, &lastEventAt); err != nil {
		return out, fmt.Errorf("telemetry: person event aggregate: %w", err)
	}
	erows, err := s.pool.Query(qctx, `SELECT event_id, event, ts, properties FROM telemetry_product_events
		WHERE project_id = $1 AND COALESCE(NULLIF(person_id, ''), distinct_id) = $2
		ORDER BY ts DESC LIMIT 100`, projectID, pid)
	if err != nil {
		return out, fmt.Errorf("telemetry: person events: %w", err)
	}
	eventDistincts := []string{}
	firstEventProps := map[string]string{}
	for erows.Next() {
		var id, event string
		var ts time.Time
		var raw []byte
		if err := erows.Scan(&id, &event, &ts, &raw); err != nil {
			erows.Close()
			return out, err
		}
		props := decodeStringMap(raw)
		if len(out.Events) == 0 {
			firstEventProps = props
		}
		out.Events = append(out.Events, AnalyticsPersonEvent{
			ID: id, Event: event, Timestamp: ts.UTC(), Properties: mapStringStringToAny(props),
		})
	}
	erows.Close()
	drows, err := s.pool.Query(qctx, `SELECT DISTINCT distinct_id FROM telemetry_product_events
		WHERE project_id = $1 AND COALESCE(NULLIF(person_id, ''), distinct_id) = $2`, projectID, pid)
	if err == nil {
		for drows.Next() {
			var did string
			if err := drows.Scan(&did); err == nil {
				eventDistincts = append(eventDistincts, did)
			}
		}
		drows.Close()
	}
	personProps := map[string]string{}
	if havePerson {
		personProps = decodeStringMap(propsRaw)
	} else if len(out.Events) > 0 {
		personProps = firstEventProps
	}
	if firstSeen.IsZero() || (!firstEvent.IsZero() && firstEvent.Before(firstSeen)) {
		firstSeen = firstEvent
	}
	if lastEventAt.After(lastSeen) {
		lastSeen = lastEventAt
	}
	out.Person = AnalyticsPerson{
		ID: pid, DistinctIDs: uniqueStrings(distincts, mappingDistincts, eventDistincts, []string{personID}),
		Properties:  mapStringStringToAny(personProps),
		FirstSeenAt: firstSeen.UTC(), LastSeenAt: lastSeen.UTC(),
		EventCount: int(eventCount), ErrorCount: int(errorCount), LastEvent: lastEvent,
	}
	if sessionLimit <= 0 || sessionLimit > 200 {
		sessionLimit = 50
	}
	pids := []string{pid}
	for _, id := range out.Person.DistinctIDs {
		pids = append(pids, PersonID(projectID, id))
	}
	pids = uniqueStrings(pids)
	args := []any{projectID}
	pred := pgIdentityPredicate(pids, out.Person.DistinctIDs, &args)
	stmt := pgRebind(`SELECT ` + pgReplaySessionColumns + ` FROM telemetry_sessions
		WHERE project_id = ? AND ` + pred + ` ORDER BY ended_at DESC, session_id ASC LIMIT ?`)
	args = append(args, sessionLimit)
	srows, err := s.pool.Query(qctx, stmt, args...)
	if err != nil {
		return out, fmt.Errorf("telemetry: list person sessions: %w", err)
	}
	sessions, err := scanReplaySessions(srows)
	srows.Close()
	if err != nil {
		return out, err
	}
	out.Sessions = sessions
	return out, nil
}

// DeleteProductPerson deletes product events, person rows and identity mappings
// for a distinct ID and its resolved aliases.
func (s *PGStore) DeleteProductPerson(ctx context.Context, projectID, distinctID string) (ProductDeleteCounts, error) {
	out := ProductDeleteCounts{}
	if err := s.productReady(ctx, projectID); err != nil {
		return out, err
	}
	if distinctID == "" {
		return out, fmt.Errorf("%w: distinct id is required", ErrBadQuery)
	}
	pids, distincts, err := s.resolvePGIdentity(ctx, projectID, distinctID)
	if err != nil {
		return out, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	args := []any{projectID}
	pred := pgIdentityPredicate(pids, distincts, &args)
	tag, err := tx.Exec(ctx, pgRebind(`DELETE FROM telemetry_product_events WHERE project_id = ? AND `+pred), args...)
	if err != nil {
		return out, fmt.Errorf("telemetry: delete product events: %w", err)
	}
	out.Events = tag.RowsAffected()
	pargs := []any{projectID}
	pidPred := pgIdentityPredicate(pids, nil, &pargs)
	tag, err = tx.Exec(ctx, pgRebind(`DELETE FROM telemetry_persons WHERE project_id = ? AND `+pidPred), pargs...)
	if err != nil {
		return out, fmt.Errorf("telemetry: delete persons: %w", err)
	}
	out.Persons = tag.RowsAffected()
	if _, err := tx.Exec(ctx, pgRebind(`DELETE FROM telemetry_person_distinct_ids WHERE project_id = ? AND `+pred), args...); err != nil {
		return out, fmt.Errorf("telemetry: delete person mappings: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

// ProductBucketCounts groups product events into fixed time buckets.
func (s *PGStore) ProductBucketCounts(ctx context.Context, projectID, event string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	if !end.After(start) {
		return []TimeCount{}, nil
	}
	if step < time.Second {
		step = time.Minute
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	stepSec := int64(step / time.Second)
	if stepSec < 1 {
		stepSec = 1
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	rows, err := s.pool.Query(qctx, `SELECT floor((extract(epoch from ts) - $1) / $2)::bigint AS bucket, count(*)
		FROM telemetry_product_events
		WHERE project_id = $3 AND ts >= $4 AND ts < $5 AND ($6 = '' OR event = $6)
		GROUP BY bucket ORDER BY bucket LIMIT 2048`, float64(start.Unix()), stepSec, projectID, start.UTC(), end.UTC(), event)
	if err != nil {
		return nil, fmt.Errorf("telemetry: product bucket counts: %w", err)
	}
	defer rows.Close()
	out := []TimeCount{}
	for rows.Next() {
		var bucket, count int64
		if err := rows.Scan(&bucket, &count); err != nil {
			return nil, fmt.Errorf("telemetry: scan product bucket: %w", err)
		}
		out = append(out, TimeCount{Time: start.UTC().Add(time.Duration(bucket) * step), Count: uint64(count)})
	}
	return out, rows.Err()
}

var _ = json.Marshal
