package telemetry

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrPersonNotFound is returned when a person or replay session is missing.
var ErrPersonNotFound = errors.New("telemetry: person not found")

// AnalyticsPoint is one time bucket value in an analytics series.
type AnalyticsPoint struct {
	T     time.Time `json:"t"`
	Value float64   `json:"value"`
}

// AnalyticsSeries is one labeled trend series.
type AnalyticsSeries struct {
	Label  string           `json:"label"`
	Points []AnalyticsPoint `json:"points"`
}

// AnalyticsBreakdownItem is one breakdown label and its aggregated count.
type AnalyticsBreakdownItem struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// WebVitalsSummary is the averaged web vitals snapshot for a range.
type WebVitalsSummary struct {
	LCPMs   float64 `json:"lcpMs"`
	CLS     float64 `json:"cls"`
	INPMs   float64 `json:"inpMs"`
	TTFBMs  float64 `json:"ttfbMs"`
	Samples int     `json:"samples"`
}

// AnalyticsOverview is the overview payload for GET /analytics/overview.
type AnalyticsOverview struct {
	Range             string                   `json:"range"`
	Visitors          float64                  `json:"visitors"`
	Pageviews         float64                  `json:"pageviews"`
	Sessions          float64                  `json:"sessions"`
	BounceRate        float64                  `json:"bounceRate"`
	AvgSessionSeconds float64                  `json:"avgSessionSeconds"`
	TopPages          []AnalyticsBreakdownItem `json:"topPages"`
	TopReferrers      []AnalyticsBreakdownItem `json:"topReferrers"`
	Countries         []AnalyticsBreakdownItem `json:"countries"`
	Devices           []AnalyticsBreakdownItem `json:"devices"`
	Vitals            WebVitalsSummary         `json:"vitals"`
}

// AnalyticsTrends is the trends payload for GET /analytics/trends.
type AnalyticsTrends struct {
	Event    string            `json:"event"`
	Range    string            `json:"range"`
	Interval string            `json:"interval"`
	Series   []AnalyticsSeries `json:"series"`
}

// AnalyticsFunnelStep is one ordered step in a funnel result.
type AnalyticsFunnelStep struct {
	Event          string  `json:"event"`
	Count          float64 `json:"count"`
	ConversionRate float64 `json:"conversionRate"`
}

// AnalyticsFunnels is the funnel payload for GET /analytics/funnels.
type AnalyticsFunnels struct {
	Steps []AnalyticsFunnelStep `json:"steps"`
}

// AnalyticsCohort is one first-seen day cohort and its return counts per period.
type AnalyticsCohort struct {
	Date   time.Time `json:"date"`
	Size   int       `json:"size"`
	Values []int     `json:"values"`
}

// AnalyticsRetention is the retention payload for GET /analytics/retention.
type AnalyticsRetention struct {
	Periods int               `json:"periods"`
	Cohorts []AnalyticsCohort `json:"cohorts"`
}

// AnalyticsPerson is one aggregated person profile.
type AnalyticsPerson struct {
	ID          string         `json:"id"`
	DistinctIDs []string       `json:"distinctIds"`
	Properties  map[string]any `json:"properties"`
	FirstSeenAt time.Time      `json:"firstSeenAt"`
	LastSeenAt  time.Time      `json:"lastSeenAt"`
	EventCount  int            `json:"eventCount"`
	ErrorCount  int            `json:"errorCount"`
	LastEvent   string         `json:"lastEvent"`
}

// AnalyticsPersonEvent is one recent event shown on a person profile.
type AnalyticsPersonEvent struct {
	ID         string         `json:"id"`
	Event      string         `json:"event"`
	Timestamp  time.Time      `json:"timestamp"`
	Properties map[string]any `json:"properties"`
}

// AnalyticsPersonDetail is the person profile payload with recent events and
// replay sessions.
type AnalyticsPersonDetail struct {
	Person   AnalyticsPerson        `json:"person"`
	Events   []AnalyticsPersonEvent `json:"events"`
	Sessions []ReplaySessionSummary `json:"sessions"`
}

// ProductAnalyticsFilter filters overview and trend queries.
type ProductAnalyticsFilter struct {
	ProjectID string
	Event     string
	Breakdown string
	Search    string
	Start     time.Time
	End       time.Time
	Limit     int
}

// ProductDeleteCounts reports rows deleted by product person deletion.
type ProductDeleteCounts struct {
	Events   int64
	Persons  int64
	Sessions int64
}

const (
	analyticsReadTimeout   = 10 * time.Second
	analyticsDefaultLimit  = 50
	analyticsBreakdownSize = 10
)

func (s *Service) requireProductRead(ctx context.Context) error {
	if s == nil || !s.Enabled() || s.read == nil {
		return ErrDisabled
	}
	if !s.Available(ctx) {
		return s.Err()
	}
	return nil
}

func rangeLabel(start, end time.Time) string {
	d := end.Sub(start)
	switch {
	case d <= 24*time.Hour+time.Minute:
		return "24h"
	case d <= 7*24*time.Hour+time.Hour:
		return "7d"
	case d <= 30*24*time.Hour+6*time.Hour:
		return "30d"
	case d <= 90*24*time.Hour+12*time.Hour:
		return "90d"
	default:
		days := int(math.Ceil(d.Hours() / 24))
		if days < 1 {
			days = 1
		}
		return fmt.Sprintf("%dd", days)
	}
}

func mapPropExpr(key string) string {
	escaped := strings.ReplaceAll(key, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "Properties['" + escaped + "']"
}

func mapStringStringToAny(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func uniqueStrings(groups ...[]string) []string {
	out := []string{}
	seen := map[string]struct{}{}
	for _, group := range groups {
		for _, v := range group {
			if v == "" {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}

// AnalyticsOverview computes web analytics KPIs, breakdowns and web vitals.
func (s *Service) AnalyticsOverview(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsOverview, error) {
	if err := s.requireProductRead(ctx); err != nil {
		return AnalyticsOverview{}, err
	}
	if strings.TrimSpace(f.ProjectID) == "" {
		return AnalyticsOverview{}, errors.New("telemetry: project id is required")
	}
	label := rangeLabel(f.Start, f.End)
	out := AnalyticsOverview{
		Range: label, TopPages: []AnalyticsBreakdownItem{}, TopReferrers: []AnalyticsBreakdownItem{},
		Countries: []AnalyticsBreakdownItem{}, Devices: []AnalyticsBreakdownItem{},
	}
	if !f.End.After(f.Start) {
		return out, nil
	}
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()
	start, end := f.Start.UTC(), f.End.UTC()
	project := f.ProjectID

	var visitors, pageviews, sessions uint64
	if err := s.read.QueryRow(qctx, `SELECT
		uniqExact(if(PersonId != '', PersonId, DistinctId)) AS Visitors,
		countIf(Event = '$pageview' OR Properties['$current_url'] != '') AS Pageviews,
		uniqExact(if(Properties['$session_id'] != '', concat(DistinctId, ':', Properties['$session_id']), concat(DistinctId, ':', toString(toStartOfHour(Timestamp))))) AS Sessions
	FROM product_events
	WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?`, project, start, end).Scan(&visitors, &pageviews, &sessions); err != nil {
		return AnalyticsOverview{}, fmt.Errorf("telemetry: analytics overview totals: %w", err)
	}
	out.Visitors = float64(visitors)
	out.Pageviews = float64(pageviews)
	out.Sessions = float64(sessions)

	var sessionTotal, bounced uint64
	var avgSeconds float64
	if err := s.read.QueryRow(qctx, `SELECT
		count() AS total,
		countIf(pageviews = 1) AS bounced,
		if(count() = 0, 0, sum(least(greatest(duration_s, 0), 14400)) / count()) AS avg_seconds
	FROM (
		SELECT
			if(Properties['$session_id'] != '', concat(DistinctId, ':', Properties['$session_id']), concat(DistinctId, ':', toString(toStartOfHour(Timestamp)))) AS sk,
			countIf(Event = '$pageview' OR Properties['$current_url'] != '') AS pageviews,
			dateDiff('second', min(Timestamp), max(Timestamp)) AS duration_s
		FROM product_events
		WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?
		GROUP BY sk
	)`, project, start, end).Scan(&sessionTotal, &bounced, &avgSeconds); err != nil {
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

	pathExpr := `if(Properties['$pathname'] != '', Properties['$pathname'], if(Properties['$current_url'] != '', if(extract(Properties['$current_url'], '^[a-zA-Z][a-zA-Z0-9+.-]*://[^/]+(/[^?#]*)') != '', extract(Properties['$current_url'], '^[a-zA-Z][a-zA-Z0-9+.-]*://[^/]+(/[^?#]*)'), if(startsWith(Properties['$current_url'], '/'), replaceRegexpOne(Properties['$current_url'], '[?#].*$', ''), '/')), ''))`
	var err error
	if out.TopPages, err = s.analyticsBreakdown(qctx, project, start, end, pathExpr, `(Event = '$pageview' OR Properties['$current_url'] != '')`, limit); err != nil {
		return AnalyticsOverview{}, err
	}
	refExpr := `if(Properties['$referring_domain'] != '', Properties['$referring_domain'], Properties['$referrer'])`
	if out.TopReferrers, err = s.analyticsBreakdown(qctx, project, start, end, refExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	countryExpr := `if(Properties['$geoip_country_code'] != '', Properties['$geoip_country_code'], Properties['country'])`
	if out.Countries, err = s.analyticsBreakdown(qctx, project, start, end, countryExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	deviceExpr := `if(Properties['$device'] != '', Properties['$device'], if(Properties['$browser'] != '', Properties['$browser'], if(Properties['device'] != '', Properties['device'], Properties['browser'])))`
	if out.Devices, err = s.analyticsBreakdown(qctx, project, start, end, deviceExpr, "", limit); err != nil {
		return AnalyticsOverview{}, err
	}
	if out.Vitals, err = s.analyticsVitals(qctx, project, start, end); err != nil {
		return AnalyticsOverview{}, err
	}
	return out, nil
}

func (s *Service) analyticsBreakdown(qctx context.Context, projectID string, start, end time.Time, valueExpr, extraWhere string, limit int) ([]AnalyticsBreakdownItem, error) {
	query := `SELECT (` + valueExpr + `) AS label, count() AS value
	FROM product_events
	WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ? AND (` + valueExpr + `) != ''`
	if extraWhere != "" {
		query += ` AND (` + extraWhere + `)`
	}
	query += ` GROUP BY label ORDER BY value DESC, label ASC LIMIT ?`
	rows, err := s.read.Query(qctx, query, projectID, start, end, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: analytics breakdown: %w", err)
	}
	defer rows.Close()
	out := []AnalyticsBreakdownItem{}
	for rows.Next() {
		var item AnalyticsBreakdownItem
		var value uint64
		if err := rows.Scan(&item.Label, &value); err != nil {
			return nil, fmt.Errorf("telemetry: scan analytics breakdown: %w", err)
		}
		item.Value = float64(value)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: analytics breakdown rows: %w", err)
	}
	return out, nil
}

type vitalRow struct {
	Event      string            `ch:"Event"`
	Properties map[string]string `ch:"Properties"`
}

type vitalAccumulator struct {
	lcpSum, clsSum, inpSum, ttfbSum float64
	lcpN, clsN, inpN, ttfbN         int
	samples                         int
}

func (a *vitalAccumulator) add(metric string, value float64) {
	m := strings.ToLower(strings.TrimSpace(metric))
	switch {
	case strings.Contains(m, "lcp") || strings.Contains(m, "largest_contentful_paint"):
		a.lcpSum += value
		a.lcpN++
	case strings.Contains(m, "cls") || strings.Contains(m, "layout_shift"):
		a.clsSum += value
		a.clsN++
	case strings.Contains(m, "inp") || strings.Contains(m, "interaction"):
		a.inpSum += value
		a.inpN++
	case strings.Contains(m, "ttfb") || strings.Contains(m, "first_byte"):
		a.ttfbSum += value
		a.ttfbN++
	}
}

func (a *vitalAccumulator) summary() WebVitalsSummary {
	out := WebVitalsSummary{Samples: a.samples}
	if a.lcpN > 0 {
		out.LCPMs = a.lcpSum / float64(a.lcpN)
	}
	if a.clsN > 0 {
		out.CLS = a.clsSum / float64(a.clsN)
	}
	if a.inpN > 0 {
		out.INPMs = a.inpSum / float64(a.inpN)
	}
	if a.ttfbN > 0 {
		out.TTFBMs = a.ttfbSum / float64(a.ttfbN)
	}
	return out
}

func parseVitalValue(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func (s *Service) analyticsVitals(qctx context.Context, projectID string, start, end time.Time) (WebVitalsSummary, error) {
	query := `SELECT Event, Properties FROM product_events
	WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?
	  AND (Event = '$web_vitals'
	    OR Properties['$web_vitals_lcp'] != ''
	    OR Properties['$web_vitals_cls'] != ''
	    OR Properties['$web_vitals_inp'] != ''
	    OR Properties['$web_vitals_ttfb'] != '')
	LIMIT 5000`
	var rows []vitalRow
	if err := s.read.Select(qctx, &rows, query, projectID, start, end); err != nil {
		return WebVitalsSummary{}, fmt.Errorf("telemetry: analytics vitals: %w", err)
	}
	var acc vitalAccumulator
	for _, row := range rows {
		props := row.Properties
		if props == nil {
			continue
		}
		contributed := false
		if metric := props["metric"]; metric != "" {
			if value, ok := parseVitalValue(props["value"]); ok {
				acc.add(metric, value)
				contributed = true
			}
		}
		direct := []struct{ key, metric string }{
			{"$web_vitals_lcp", "lcp"},
			{"$web_vitals_cls", "cls"},
			{"$web_vitals_inp", "inp"},
			{"$web_vitals_ttfb", "ttfb"},
		}
		for _, d := range direct {
			if raw, ok := props[d.key]; ok && strings.TrimSpace(raw) != "" {
				if value, ok := parseVitalValue(raw); ok {
					acc.add(d.metric, value)
					contributed = true
				}
			}
		}
		if contributed {
			acc.samples++
		}
	}
	return acc.summary(), nil
}

// AnalyticsTrends groups one event over time with an optional property
// breakdown. Hour buckets are used for 24h ranges and day buckets otherwise.
func (s *Service) AnalyticsTrends(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsTrends, error) {
	if err := s.requireProductRead(ctx); err != nil {
		return AnalyticsTrends{}, err
	}
	if strings.TrimSpace(f.ProjectID) == "" {
		return AnalyticsTrends{}, errors.New("telemetry: project id is required")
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
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()
	start, end := f.Start.UTC(), f.End.UTC()

	startBucket := floorUnix(start.Unix(), bucketSec)
	endBucket := floorUnix(end.Unix(), bucketSec)
	buckets := make([]int64, 0)
	for b := startBucket; b <= endBucket; b += bucketSec {
		buckets = append(buckets, b)
	}
	counts := map[string]map[int64]uint64{}
	addSeries := func(seriesLabel string, bucket int64, count uint64) {
		if counts[seriesLabel] == nil {
			counts[seriesLabel] = map[int64]uint64{}
		}
		counts[seriesLabel][bucket] = count
	}

	if f.Breakdown == "" {
		rows, err := s.read.Query(qctx, `SELECT intDiv(toUnixTimestamp(Timestamp), ?) AS b, count() AS cnt
			FROM product_events
			WHERE ProjectId = ? AND Event = ? AND Timestamp >= ? AND Timestamp <= ?
			GROUP BY b`, bucketSec, f.ProjectID, event, start, end)
		if err != nil {
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends: %w", err)
		}
		for rows.Next() {
			var b uint32
			var cnt uint64
			if err := rows.Scan(&b, &cnt); err != nil {
				rows.Close()
				return AnalyticsTrends{}, fmt.Errorf("telemetry: scan analytics trends: %w", err)
			}
			addSeries("(all)", int64(b)*bucketSec, cnt)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends rows: %w", err)
		}
		rows.Close()
		if _, ok := counts["(all)"]; !ok {
			counts["(all)"] = map[int64]uint64{}
		}
	} else {
		prop := mapPropExpr(f.Breakdown)
		query := `SELECT intDiv(toUnixTimestamp(Timestamp), ?) AS b,
			if(` + prop + ` != '', ` + prop + `, '(none)') AS lbl,
			count() AS cnt
			FROM product_events
			WHERE ProjectId = ? AND Event = ? AND Timestamp >= ? AND Timestamp <= ?
			GROUP BY b, lbl`
		rows, err := s.read.Query(qctx, query, bucketSec, f.ProjectID, event, start, end)
		if err != nil {
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends breakdown: %w", err)
		}
		for rows.Next() {
			var b uint32
			var cnt uint64
			var seriesLabel string
			if err := rows.Scan(&b, &seriesLabel, &cnt); err != nil {
				rows.Close()
				return AnalyticsTrends{}, fmt.Errorf("telemetry: scan analytics trends breakdown: %w", err)
			}
			addSeries(seriesLabel, int64(b)*bucketSec, cnt)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return AnalyticsTrends{}, fmt.Errorf("telemetry: analytics trends breakdown rows: %w", err)
		}
		rows.Close()
	}

	type seriesTotal struct {
		label string
		total uint64
	}
	totals := make([]seriesTotal, 0, len(counts))
	for seriesLabel, points := range counts {
		var total uint64
		for _, v := range points {
			total += v
		}
		totals = append(totals, seriesTotal{label: seriesLabel, total: total})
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

func floorUnix(sec, step int64) int64 {
	if sec >= 0 {
		return (sec / step) * step
	}
	return -(((-sec + step - 1) / step) * step)
}

// AnalyticsFunnels counts distinct persons reaching each ordered step within
// the range using ClickHouse windowFunnel.
func (s *Service) AnalyticsFunnels(ctx context.Context, projectID string, steps []string, start, end time.Time) (AnalyticsFunnels, error) {
	out := AnalyticsFunnels{Steps: []AnalyticsFunnelStep{}}
	if err := s.requireProductRead(ctx); err != nil {
		return out, err
	}
	if strings.TrimSpace(projectID) == "" {
		return out, errors.New("telemetry: project id is required")
	}
	if len(steps) == 0 {
		return out, nil
	}
	zeroSteps := func() []AnalyticsFunnelStep {
		list := make([]AnalyticsFunnelStep, 0, len(steps))
		for _, step := range steps {
			list = append(list, AnalyticsFunnelStep{Event: step})
		}
		return list
	}
	if !end.After(start) {
		out.Steps = zeroSteps()
		return out, nil
	}
	windowSec := int64(end.Sub(start).Seconds())
	if windowSec < 1 {
		windowSec = 1
	}
	if windowSec > 31*24*60*60 {
		windowSec = 31 * 24 * 60 * 60
	}
	conditions := make([]string, len(steps))
	args := make([]any, 0, len(steps)+3)
	for i, step := range steps {
		conditions[i] = "Event = ?"
		args = append(args, step)
	}
	args = append(args, projectID, start.UTC(), end.UTC())
	query := `SELECT level, count() AS users FROM (
		SELECT if(PersonId != '', PersonId, DistinctId) AS uid,
			windowFunnel(` + strconv.FormatInt(windowSec, 10) + `)(toDateTime(Timestamp), ` + strings.Join(conditions, ", ") + `) AS level
		FROM product_events
		WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?
		GROUP BY uid
	) GROUP BY level`
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()
	rows, err := s.read.Query(qctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics funnels: %w", err)
	}
	defer rows.Close()
	byLevel := map[int]uint64{}
	for rows.Next() {
		var level uint8
		var users uint64
		if err := rows.Scan(&level, &users); err != nil {
			return out, fmt.Errorf("telemetry: scan analytics funnel: %w", err)
		}
		byLevel[int(level)] = users
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("telemetry: analytics funnel rows: %w", err)
	}
	counts := make([]uint64, len(steps)+1)
	for level, users := range byLevel {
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

// AnalyticsRetention builds day cohorts from the first occurrence of
// startEvent and counts returning persons for returnEvent over 8 day periods.
func (s *Service) AnalyticsRetention(ctx context.Context, projectID, startEvent, returnEvent string, start, end time.Time) (AnalyticsRetention, error) {
	out := AnalyticsRetention{Periods: 8, Cohorts: []AnalyticsCohort{}}
	if err := s.requireProductRead(ctx); err != nil {
		return out, err
	}
	if strings.TrimSpace(projectID) == "" {
		return out, errors.New("telemetry: project id is required")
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
	// Bound the cohort window to at most 60 days.
	if end.Sub(start) > 60*24*time.Hour {
		start = end.Add(-60 * 24 * time.Hour)
	}
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()
	startUTC, endUTC := start.UTC(), end.UTC()

	cohortRows, err := s.read.Query(qctx, `SELECT toInt64(cohort_day) AS CohortDay, count() AS Size FROM (
		SELECT if(PersonId != '', PersonId, DistinctId) AS uid,
			toInt64(intDiv(toUnixTimestamp(min(Timestamp)), 86400)) AS cohort_day
		FROM product_events
		WHERE ProjectId = ? AND Event = ? AND Timestamp >= ? AND Timestamp <= ?
		GROUP BY uid
	) GROUP BY cohort_day ORDER BY cohort_day ASC LIMIT 60`, projectID, startEvent, startUTC, endUTC)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics retention cohorts: %w", err)
	}
	cohortsByDay := map[int64]*AnalyticsCohort{}
	for cohortRows.Next() {
		var day int64
		var size uint64
		if err := cohortRows.Scan(&day, &size); err != nil {
			cohortRows.Close()
			return out, fmt.Errorf("telemetry: scan analytics retention cohort: %w", err)
		}
		cohortsByDay[day] = &AnalyticsCohort{
			Date: time.Unix(day*86400, 0).UTC(), Size: int(size), Values: make([]int, out.Periods),
		}
	}
	if err := cohortRows.Err(); err != nil {
		cohortRows.Close()
		return out, fmt.Errorf("telemetry: analytics retention cohort rows: %w", err)
	}
	cohortRows.Close()

	retRows, err := s.read.Query(qctx, `SELECT
		toInt64(c.cohort_day) AS cd,
		toInt64(intDiv(toUnixTimestamp(r.Timestamp), 86400)) - toInt64(c.cohort_day) AS off,
		uniqExact(c.uid) AS users
	FROM (
		SELECT if(PersonId != '', PersonId, DistinctId) AS uid,
			toInt64(intDiv(toUnixTimestamp(min(Timestamp)), 86400)) AS cohort_day
		FROM product_events
		WHERE ProjectId = ? AND Event = ? AND Timestamp >= ? AND Timestamp <= ?
		GROUP BY uid
	) AS c
	INNER JOIN (
		SELECT if(PersonId != '', PersonId, DistinctId) AS uid, Timestamp
		FROM product_events
		WHERE ProjectId = ? AND Event = ? AND Timestamp >= ? AND Timestamp <= ?
	) AS r ON c.uid = r.uid
	WHERE (toInt64(intDiv(toUnixTimestamp(r.Timestamp), 86400)) - toInt64(c.cohort_day)) >= 0
	  AND (toInt64(intDiv(toUnixTimestamp(r.Timestamp), 86400)) - toInt64(c.cohort_day)) < 8
	GROUP BY cd, off
	ORDER BY cd, off`, projectID, startEvent, startUTC, endUTC, projectID, returnEvent, startUTC, endUTC)
	if err != nil {
		return out, fmt.Errorf("telemetry: analytics retention returns: %w", err)
	}
	for retRows.Next() {
		var day, offset int64
		var users uint64
		if err := retRows.Scan(&day, &offset, &users); err != nil {
			retRows.Close()
			return out, fmt.Errorf("telemetry: scan analytics retention return: %w", err)
		}
		if cohort := cohortsByDay[day]; cohort != nil && offset >= 0 && offset < int64(out.Periods) {
			cohort.Values[offset] = int(users)
		}
	}
	if err := retRows.Err(); err != nil {
		retRows.Close()
		return out, fmt.Errorf("telemetry: analytics retention return rows: %w", err)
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

type personListRow struct {
	PersonID    string            `ch:"PersonId"`
	Properties  map[string]string `ch:"Props"`
	DistinctIDs []string          `ch:"DistinctIdsList"`
	FirstSeenAt time.Time         `ch:"FirstSeen"`
	LastSeenAt  time.Time         `ch:"LastSeen"`
}

type personListMapRow struct {
	PersonID    string   `ch:"PersonId"`
	DistinctIDs []string `ch:"DistinctIds"`
}

type personEventAggRow struct {
	PersonID   string `ch:"PersonKey"`
	EventCount uint64 `ch:"EventCount"`
	ErrorCount uint64 `ch:"ErrorCount"`
	LastEvent  string `ch:"LastEvent"`
}

type personFallbackRow struct {
	PersonID    string            `ch:"PersonKey"`
	Properties  map[string]string `ch:"Props"`
	DistinctIDs []string          `ch:"DistinctIds"`
	FirstSeenAt time.Time         `ch:"FirstSeenAt"`
	LastSeenAt  time.Time         `ch:"LastSeenAt"`
	EventCount  uint64            `ch:"EventCount"`
	ErrorCount  uint64            `ch:"ErrorCount"`
	LastEvent   string            `ch:"LastEvent"`
}

// AnalyticsPersons lists person profiles with optional case-insensitive search
// over distinct IDs and property keys/values. When the persons table has no
// rows for the project it falls back to product_events.
func (s *Service) AnalyticsPersons(ctx context.Context, projectID, search string, limit int) ([]AnalyticsPerson, error) {
	if err := s.requireProductRead(ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, errors.New("telemetry: project id is required")
	}
	if limit <= 0 || limit > 200 {
		limit = analyticsDefaultLimit
	}
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()

	var personCount uint64
	if err := s.read.QueryRow(qctx, `SELECT count() FROM persons WHERE ProjectId = ?`, projectID).Scan(&personCount); err != nil {
		return nil, fmt.Errorf("telemetry: count persons: %w", err)
	}
	if personCount == 0 {
		return s.analyticsPersonsFromEvents(qctx, projectID, search, limit)
	}

	query := `SELECT PersonId,
		argMax(Properties, LastSeenAt) AS Props,
		argMax(DistinctIds, LastSeenAt) AS DistinctIdsList,
		min(FirstSeenAt) AS FirstSeen,
		max(LastSeenAt) AS LastSeen
	FROM persons
	WHERE ProjectId = ?
	GROUP BY PersonId`
	args := []any{projectID}
	if strings.TrimSpace(search) != "" {
		needle := search
		query += ` HAVING arrayExists(x -> positionCaseInsensitiveUTF8(x, ?) > 0, argMax(DistinctIds, LastSeenAt))
			OR arrayExists(k -> positionCaseInsensitiveUTF8(k, ?) > 0, mapKeys(argMax(Properties, LastSeenAt)))
			OR arrayExists(v -> positionCaseInsensitiveUTF8(v, ?) > 0, mapValues(argMax(Properties, LastSeenAt)))`
		args = append(args, needle, needle, needle)
	}
	query += ` ORDER BY LastSeen DESC, PersonId ASC LIMIT ?`
	args = append(args, limit)
	var rows []personListRow
	if err := s.read.Select(qctx, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("telemetry: list persons: %w", err)
	}
	if len(rows) == 0 {
		return []AnalyticsPerson{}, nil
	}
	pids := make([]string, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.PersonID)
	}
	mappingByPerson := map[string][]string{}
	pidArgs := make([]any, 0, len(pids)+1)
	pidArgs = append(pidArgs, projectID)
	for _, pid := range pids {
		pidArgs = append(pidArgs, pid)
	}
	var mapRows []personListMapRow
	mapQuery := `SELECT ResolvedPersonId AS PersonId, groupUniqArray(DistinctId) AS DistinctIds FROM (
		SELECT DistinctId, argMax(PersonId, LastSeenAt) AS ResolvedPersonId
		FROM person_distinct_ids
		WHERE ProjectId = ?
		GROUP BY DistinctId
	) WHERE ResolvedPersonId IN (` + sqlPlaceholders(len(pids)) + `) GROUP BY ResolvedPersonId`
	if err := s.read.Select(qctx, &mapRows, mapQuery, pidArgs...); err != nil {
		return nil, fmt.Errorf("telemetry: list person mappings: %w", err)
	}
	for _, r := range mapRows {
		mappingByPerson[r.PersonID] = r.DistinctIDs
	}
	aggByPerson := map[string]personEventAggRow{}
	var aggRows []personEventAggRow
	aggQuery := `SELECT if(PersonId != '', PersonId, DistinctId) AS PersonKey,
		count() AS EventCount,
		countIf(Event = '$exception') AS ErrorCount,
		argMax(Event, Timestamp) AS LastEvent
	FROM product_events
	WHERE ProjectId = ? AND if(PersonId != '', PersonId, DistinctId) IN (` + sqlPlaceholders(len(pids)) + `)
	GROUP BY PersonKey`
	if err := s.read.Select(qctx, &aggRows, aggQuery, pidArgs...); err != nil {
		return nil, fmt.Errorf("telemetry: list person events: %w", err)
	}
	for _, r := range aggRows {
		aggByPerson[r.PersonID] = r
	}
	out := make([]AnalyticsPerson, 0, len(rows))
	for _, r := range rows {
		agg := aggByPerson[r.PersonID]
		out = append(out, AnalyticsPerson{
			ID:          r.PersonID,
			DistinctIDs: uniqueStrings(r.DistinctIDs, mappingByPerson[r.PersonID]),
			Properties:  mapStringStringToAny(r.Properties),
			FirstSeenAt: r.FirstSeenAt.UTC(),
			LastSeenAt:  r.LastSeenAt.UTC(),
			EventCount:  int(agg.EventCount),
			ErrorCount:  int(agg.ErrorCount),
			LastEvent:   agg.LastEvent,
		})
	}
	return out, nil
}

func (s *Service) analyticsPersonsFromEvents(qctx context.Context, projectID, search string, limit int) ([]AnalyticsPerson, error) {
	query := `SELECT if(PersonId != '', PersonId, DistinctId) AS PersonKey,
		argMax(Properties, Timestamp) AS Props,
		groupUniqArray(DistinctId) AS DistinctIds,
		min(Timestamp) AS FirstSeenAt,
		max(Timestamp) AS LastSeenAt,
		count() AS EventCount,
		countIf(Event = '$exception') AS ErrorCount,
		argMax(Event, Timestamp) AS LastEvent
	FROM product_events
	WHERE ProjectId = ?
	GROUP BY PersonKey
	ORDER BY LastSeenAt DESC, PersonKey ASC
	LIMIT 5000`
	var rows []personFallbackRow
	if err := s.read.Select(qctx, &rows, query, projectID); err != nil {
		return nil, fmt.Errorf("telemetry: list persons from events: %w", err)
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	out := make([]AnalyticsPerson, 0, len(rows))
	for _, r := range rows {
		distincts := uniqueStrings(r.DistinctIDs)
		if needle != "" && !personMatchesSearch(r.Properties, distincts, needle) {
			continue
		}
		out = append(out, AnalyticsPerson{
			ID:          r.PersonID,
			DistinctIDs: distincts,
			Properties:  mapStringStringToAny(r.Properties),
			FirstSeenAt: r.FirstSeenAt.UTC(),
			LastSeenAt:  r.LastSeenAt.UTC(),
			EventCount:  int(r.EventCount),
			ErrorCount:  int(r.ErrorCount),
			LastEvent:   r.LastEvent,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func personMatchesSearch(props map[string]string, distincts []string, lowerNeedle string) bool {
	for _, id := range distincts {
		if strings.Contains(strings.ToLower(id), lowerNeedle) {
			return true
		}
	}
	for k, v := range props {
		if strings.Contains(strings.ToLower(k), lowerNeedle) || strings.Contains(strings.ToLower(v), lowerNeedle) {
			return true
		}
	}
	return false
}

type personMappingRow struct {
	DistinctID  string    `ch:"DistinctId"`
	FirstSeenAt time.Time `ch:"FirstSeenAt"`
	LastSeenAt  time.Time `ch:"LastSeenAt"`
}

func (s *Service) loadPersonMappings(qctx context.Context, projectID, pid string) ([]personMappingRow, error) {
	query := `SELECT DistinctId, FirstSeen AS FirstSeenAt, LastSeen AS LastSeenAt FROM (
		SELECT DistinctId,
			argMax(PersonId, LastSeenAt) AS ResolvedPersonId,
			min(FirstSeenAt) AS FirstSeen,
			max(LastSeenAt) AS LastSeen
		FROM person_distinct_ids
		WHERE ProjectId = ?
		GROUP BY DistinctId
	) WHERE ResolvedPersonId = ?`
	var rows []personMappingRow
	if err := s.read.Select(qctx, &rows, query, projectID, pid); err != nil {
		return nil, fmt.Errorf("telemetry: load person mappings: %w", err)
	}
	return rows, nil
}

type personProfileAggRow struct {
	EventCount  uint64    `ch:"EventCount"`
	ErrorCount  uint64    `ch:"ErrorCount"`
	LastEvent   string    `ch:"LastEvent"`
	FirstEvent  time.Time `ch:"FirstEventAt"`
	LastEventAt time.Time `ch:"LastEventAt"`
}

type personProfileEventRow struct {
	ID         string            `ch:"ID"`
	Event      string            `ch:"Event"`
	Timestamp  time.Time         `ch:"Timestamp"`
	Properties map[string]string `ch:"Properties"`
}

// AnalyticsPersonDetail returns one person profile, their last 100 events and
// up to sessionLimit replay sessions. personID may be a person ID or a
// distinct ID.
func (s *Service) AnalyticsPersonDetail(ctx context.Context, projectID, personID string, sessionLimit int) (AnalyticsPersonDetail, error) {
	out := AnalyticsPersonDetail{Events: []AnalyticsPersonEvent{}, Sessions: []ReplaySessionSummary{}}
	if err := s.requireProductRead(ctx); err != nil {
		return out, err
	}
	if strings.TrimSpace(projectID) == "" {
		return out, errors.New("telemetry: project id is required")
	}
	if strings.TrimSpace(personID) == "" {
		return out, ErrPersonNotFound
	}
	qctx, cancel := s.readContext(ctx, analyticsReadTimeout)
	defer cancel()

	pid := ""
	var direct uint64
	if err := s.read.QueryRow(qctx, `SELECT count() FROM persons WHERE ProjectId = ? AND PersonId = ?`, projectID, personID).Scan(&direct); err != nil {
		return out, fmt.Errorf("telemetry: find person: %w", err)
	}
	if direct > 0 {
		pid = personID
	}
	if pid == "" {
		var mapped string
		if err := s.read.QueryRow(qctx, `SELECT argMax(PersonId, LastSeenAt) FROM person_distinct_ids WHERE ProjectId = ? AND DistinctId = ?`, projectID, personID).Scan(&mapped); err != nil {
			return out, fmt.Errorf("telemetry: resolve person distinct id: %w", err)
		}
		if mapped != "" {
			pid = mapped
		}
	}
	if pid == "" {
		var events uint64
		if err := s.read.QueryRow(qctx, `SELECT count() FROM product_events WHERE ProjectId = ? AND (PersonId = ? OR DistinctId = ?)`, projectID, personID, personID).Scan(&events); err != nil {
			return out, fmt.Errorf("telemetry: find person events: %w", err)
		}
		if events > 0 {
			pid = personID
		}
	}
	if pid == "" {
		return out, ErrPersonNotFound
	}

	var personRows []personListRow
	if err := s.read.Select(qctx, &personRows, `SELECT PersonId,
		argMax(Properties, LastSeenAt) AS Props,
		argMax(DistinctIds, LastSeenAt) AS DistinctIdsList,
		min(FirstSeenAt) AS FirstSeen,
		max(LastSeenAt) AS LastSeen
	FROM persons
	WHERE ProjectId = ? AND PersonId = ?
	GROUP BY PersonId`, projectID, pid); err != nil {
		return out, fmt.Errorf("telemetry: load person profile: %w", err)
	}
	mappings, err := s.loadPersonMappings(qctx, projectID, pid)
	if err != nil {
		return out, err
	}
	mappingDistincts := make([]string, 0, len(mappings))
	var mappingFirst, mappingLast time.Time
	for _, m := range mappings {
		mappingDistincts = append(mappingDistincts, m.DistinctID)
		if !m.FirstSeenAt.IsZero() && (mappingFirst.IsZero() || m.FirstSeenAt.Before(mappingFirst)) {
			mappingFirst = m.FirstSeenAt
		}
		if m.LastSeenAt.After(mappingLast) {
			mappingLast = m.LastSeenAt
		}
	}

	var profileAgg personProfileAggRow
	if err := s.read.QueryRow(qctx, `SELECT
		count() AS EventCount,
		countIf(Event = '$exception') AS ErrorCount,
		argMax(Event, Timestamp) AS LastEvent,
		min(Timestamp) AS FirstEventAt,
		max(Timestamp) AS LastEventAt
	FROM product_events
	WHERE ProjectId = ? AND if(PersonId != '', PersonId, DistinctId) = ?`, projectID, pid).Scan(&profileAgg.EventCount, &profileAgg.ErrorCount, &profileAgg.LastEvent, &profileAgg.FirstEvent, &profileAgg.LastEventAt); err != nil {
		return out, fmt.Errorf("telemetry: person event aggregate: %w", err)
	}

	var eventRows []personProfileEventRow
	if err := s.read.Select(qctx, &eventRows, `SELECT EventId AS ID, Event, Timestamp, Properties
	FROM product_events
	WHERE ProjectId = ? AND if(PersonId != '', PersonId, DistinctId) = ?
	ORDER BY Timestamp DESC
	LIMIT 100`, projectID, pid); err != nil {
		return out, fmt.Errorf("telemetry: person events: %w", err)
	}
	for _, r := range eventRows {
		out.Events = append(out.Events, AnalyticsPersonEvent{
			ID: r.ID, Event: r.Event, Timestamp: r.Timestamp.UTC(), Properties: mapStringStringToAny(r.Properties),
		})
	}

	var person personListRow
	havePerson := len(personRows) > 0
	if havePerson {
		person = personRows[0]
	} else {
		person = personListRow{PersonID: pid}
	}
	var eventDistincts []string
	if !havePerson {
		var rows []struct {
			DistinctIDs []string `ch:"DistinctIds"`
		}
		if err := s.read.Select(qctx, &rows, `SELECT groupUniqArray(DistinctId) AS DistinctIds
			FROM product_events
			WHERE ProjectId = ? AND if(PersonId != '', PersonId, DistinctId) = ?`, projectID, pid); err == nil && len(rows) > 0 {
			eventDistincts = rows[0].DistinctIDs
		}
	}
	distincts := uniqueStrings(person.DistinctIDs, mappingDistincts, eventDistincts, []string{personID})
	if !havePerson && len(out.Events) > 0 {
		person.Properties = map[string]string{}
		for k, v := range out.Events[0].Properties {
			if s, ok := v.(string); ok {
				person.Properties[k] = s
			}
		}
	}
	firstSeen := person.FirstSeenAt
	lastSeen := person.LastSeenAt
	if profileAgg.EventCount > 0 {
		if firstSeen.IsZero() || profileAgg.FirstEvent.Before(firstSeen) {
			firstSeen = profileAgg.FirstEvent
		}
		if profileAgg.LastEventAt.After(lastSeen) {
			lastSeen = profileAgg.LastEventAt
		}
	}
	if firstSeen.IsZero() {
		firstSeen = mappingFirst
	}
	if lastSeen.IsZero() {
		lastSeen = mappingLast
	}
	out.Person = AnalyticsPerson{
		ID:          pid,
		DistinctIDs: distincts,
		Properties:  mapStringStringToAny(person.Properties),
		FirstSeenAt: firstSeen.UTC(),
		LastSeenAt:  lastSeen.UTC(),
		EventCount:  int(profileAgg.EventCount),
		ErrorCount:  int(profileAgg.ErrorCount),
		LastEvent:   profileAgg.LastEvent,
	}

	pids := []string{pid}
	for _, id := range distincts {
		pids = append(pids, PersonID(projectID, id))
	}
	pids = uniqueStrings(pids)
	sessions, err := s.listReplaySessionsForIdentity(ctx, projectID, pids, distincts, sessionLimit)
	if err != nil {
		return out, err
	}
	out.Sessions = sessions
	return out, nil
}

// DeleteProductPerson deletes all product analytics and replay index rows for a
// distinct ID and its resolved person/aliases across ClickHouse tables.
func (s *Service) DeleteProductPerson(ctx context.Context, projectID, distinctID string) (ProductDeleteCounts, error) {
	out := ProductDeleteCounts{}
	if s == nil || !s.Enabled() {
		return out, ErrDisabled
	}
	if !s.Available(ctx) {
		return out, s.Err()
	}
	if strings.TrimSpace(projectID) == "" || distinctID == "" {
		return out, errors.New("telemetry: project id and distinct id are required")
	}
	pids, distincts, err := s.resolveProjectIdentity(ctx, s.write, projectID, distinctID)
	if err != nil {
		return out, err
	}
	wctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	deleteRows := func(table, where string, args []any) (int64, error) {
		var count uint64
		if err := s.write.QueryRow(wctx, `SELECT count() FROM `+table+` WHERE `+where, args...).Scan(&count); err != nil {
			return 0, fmt.Errorf("telemetry: count %s rows: %w", table, err)
		}
		if err := s.write.Exec(wctx, `ALTER TABLE `+table+` DELETE WHERE `+where+` SETTINGS mutations_sync = 2`, args...); err != nil {
			return 0, fmt.Errorf("telemetry: delete %s rows: %w", table, err)
		}
		return int64(count), nil
	}

	identityArgs := func() []any {
		args := []any{projectID}
		identityPredicate(pids, distincts, &args)
		return args
	}
	pred := identityPredicate(pids, distincts, &[]any{})

	events, err := deleteRows("product_events", `ProjectId = ? AND `+pred, identityArgs())
	if err != nil {
		return out, err
	}
	out.Events = events

	personArgs := []any{projectID}
	for _, pid := range pids {
		personArgs = append(personArgs, pid)
	}
	personsDeleted, err := deleteRows("persons", `ProjectId = ? AND PersonId IN (`+sqlPlaceholders(len(pids))+`)`, personArgs)
	if err != nil {
		return out, err
	}
	out.Persons = personsDeleted

	if _, err := deleteRows("person_distinct_ids", `ProjectId = ? AND `+pred, identityArgs()); err != nil {
		return out, err
	}

	sessionsDeleted, err := deleteRows("session_replay_events", `ProjectId = ? AND `+pred, identityArgs())
	if err != nil {
		return out, err
	}
	out.Sessions = sessionsDeleted
	return out, nil
}
