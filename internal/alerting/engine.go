package alerting

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/Dvorinka/crowsnest/internal/metrics"
)

const (
	PreviewWindow = 24 * time.Hour
	PreviewStep   = 30 * time.Minute

	defaultProductMinSamples = 10
)

// DomainExpiration is one non-archived domain's earliest known expiry.
type DomainExpiration struct {
	DomainID  string
	Name      string
	Tags      []string
	ExpiresAt time.Time
}

// DataSource is the narrow store surface the evaluator needs. *store.Store
// implements it without the alerting package importing store.
type DataSource interface {
	CountErrorEventsBetween(ctx context.Context, since, until time.Time) (int64, error)
	CountDownChecks(ctx context.Context, since, until time.Time) (int64, error)
	ListDomainExpirations(ctx context.Context) ([]DomainExpiration, error)
	CountProductEvents(ctx context.Context, name string, since, until time.Time) (int64, error)
	ProductVitalsValue(ctx context.Context, metric string, since, until time.Time) (float64, error)
}

// productRangeCounter is an optional increment for stores that count product
// events with an exclusive upper bound. The store implements it; simple test
// doubles can still implement only CountProductEvents.
type productRangeCounter interface {
	CountProductEventsInRange(ctx context.Context, name string, since, until time.Time) (int64, error)
}

// productVitalsSampler is an optional increment on DataSource for stores that
// can report sample counts for vitals. Keeping it optional lets simple test
// doubles implement only ProductVitalsValue while the Postgres store still
// guards low-traffic vitals baselines with min_samples.
type productVitalsSampler interface {
	CountProductVitalsSamples(ctx context.Context, metric string, since, until time.Time) (int64, error)
}

// MetricsSource is the embedded TSDB surface used by promql rules.
type MetricsSource interface {
	InstantQuery(ctx context.Context, projectID, query string, ts time.Time) (*promql.Result, error)
	RangeQueryPayload(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) (metrics.QueryPayload, error)
}

// TelemetrySource is the optional ClickHouse query surface for query rules.
type TelemetrySource interface {
	Available(ctx context.Context) bool
	CountQuery(ctx context.Context, projectID, signal, input string, start, end time.Time, timeout time.Duration) (int64, error)
}

// Sources groups the read-only dependencies of live evaluation and preview.
type Sources struct {
	Store     DataSource
	Metrics   MetricsSource
	Telemetry TelemetrySource
}

// Sample is one evaluated point in time. OK is false when the signal could not
// be read (for example ClickHouse is unavailable); live evaluation keeps the
// previous rule state on such errors instead of resolving. HasData is false
// when the query succeeded but returned no matching data.
type Sample struct {
	Value       float64
	HasData     bool
	OK          bool
	Error       string
	Fingerprint string
	Labels      map[string]string
}

// RuleState is the persisted state machine fields of a rule.
type RuleState struct {
	State        string
	PendingSince *time.Time
	FiringSince  *time.Time
}

// StateOf extracts the state fields from a rule.
func StateOf(r AlertRule) RuleState {
	return RuleState{State: r.State, PendingSince: r.PendingSince, FiringSince: r.FiringSince}
}

// ApplyState writes a state machine result back onto a rule.
func ApplyState(r *AlertRule, st RuleState) {
	r.State = st.State
	r.PendingSince = st.PendingSince
	r.FiringSince = st.FiringSince
}

// Advance moves the inactive -> pending -> firing -> inactive state machine one
// step. It returns the next state and the transition event ("firing" or
// "resolved"), or an empty event when no transition happened.
func Advance(prev RuleState, matched bool, at time.Time, forSeconds int) (RuleState, string) {
	at = at.UTC()
	if prev.State == "" {
		prev.State = StateInactive
	}
	if matched {
		if prev.State == StateFiring {
			return prev, ""
		}
		if forSeconds <= 0 {
			next := prev
			next.State = StateFiring
			firingSince := at
			next.FiringSince = &firingSince
			return next, "firing"
		}
		start := at
		if prev.PendingSince != nil {
			start = *prev.PendingSince
		}
		pendingSince := start
		next := prev
		next.PendingSince = &pendingSince
		if at.Sub(start) >= time.Duration(forSeconds)*time.Second {
			next.State = StateFiring
			firingSince := at
			next.FiringSince = &firingSince
			return next, "firing"
		}
		next.State = StatePending
		next.FiringSince = nil
		return next, ""
	}
	event := ""
	if prev.State == StateFiring {
		event = "resolved"
	}
	return RuleState{State: StateInactive}, event
}

// ConditionMatches evaluates the rule condition against a numeric sample.
func ConditionMatches(rule AlertRule, value float64) bool {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	switch rule.Kind {
	case KindPromQL:
		switch rule.Condition {
		case ">":
			return value > rule.Threshold
		case ">=":
			return value >= rule.Threshold
		case "<":
			return value < rule.Threshold
		case "<=":
			return value <= rule.Threshold
		case "==":
			return value == rule.Threshold
		case "!=":
			return value != rule.Threshold
		}
	case KindDomain:
		return value <= rule.Threshold
	case KindProduct:
		if !validProductCondition(rule.Condition) {
			return false
		}
		return value > 0 && value >= productThresholdPercent(rule.Threshold)
	case KindQuery, KindErrors, KindUptime:
		switch rule.Condition {
		case "count_above":
			return value > rule.Threshold
		case "count_below":
			return value < rule.Threshold
		case "absence":
			return value == 0
		}
	}
	return false
}

func productThresholdPercent(threshold float64) float64 {
	if threshold > 0 && threshold < 1 {
		return threshold * 100
	}
	return threshold
}

func validProductCondition(condition string) bool {
	switch strings.ToLower(strings.TrimSpace(condition)) {
	case "traffic_drop", "conversion_drop", "vitals_regression":
		return true
	}
	return false
}

// ProductVitalsMetric reads labels.metric for vitals_regression rules and
// defaults to lcp. The store matches the metric case-insensitively.
func ProductVitalsMetric(rule AlertRule) string {
	metric := strings.ToLower(strings.TrimSpace(LabelString(rule.Labels, "metric")))
	if metric == "" {
		return "lcp"
	}
	return metric
}

// SampleMatches applies the rule condition to an evaluated sample. A PromQL
// expression that is already a comparison filter fires whenever it returns a
// sample under the default ">" / 0 threshold pair, so migrated boolean
// expressions keep their presence semantics.
func SampleMatches(rule AlertRule, sample Sample) bool {
	if !sample.HasData {
		return false
	}
	if rule.Kind == KindPromQL && rule.Condition == ">" && rule.Threshold == 0 && promQLComparison(rule.Expr) {
		return true
	}
	return ConditionMatches(rule, sample.Value)
}

func promQLComparison(expr string) bool {
	parsed, err := metrics.ParseExpr(expr)
	if err != nil {
		return false
	}
	binary, ok := parsed.(*parser.BinaryExpr)
	if !ok {
		return false
	}
	switch binary.Op {
	case parser.EQLC, parser.NEQ, parser.LSS, parser.LTE, parser.GTR, parser.GTE:
		return true
	}
	return false
}

func productMinSamples(rule AlertRule) int64 {
	raw := LabelString(rule.Labels, "min_samples")
	if raw == "" {
		return defaultProductMinSamples
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return defaultProductMinSamples
	}
	return n
}

func ruleWindow(rule AlertRule) time.Duration {
	seconds := rule.WindowSeconds
	if seconds <= 0 {
		seconds = DefaultWindowSeconds
	}
	return time.Duration(seconds) * time.Second
}

// EvaluateAt evaluates one rule at a single instant. It performs no writes.
func EvaluateAt(ctx context.Context, projectID string, rule AlertRule, src Sources, at time.Time) Sample {
	at = at.UTC()
	window := ruleWindow(rule)
	start := at.Add(-window)
	switch rule.Kind {
	case KindPromQL:
		return evaluatePromQL(ctx, projectID, rule, src, at)
	case KindQuery:
		return evaluateQuery(ctx, projectID, rule, src, start, at)
	case KindErrors:
		return evaluateErrors(ctx, rule, src, start, at)
	case KindUptime:
		return evaluateUptime(ctx, rule, src, start, at)
	case KindDomain:
		if src.Store == nil {
			return Sample{OK: false, Error: "store is unavailable", Fingerprint: "default"}
		}
		exps, err := src.Store.ListDomainExpirations(ctx)
		if err != nil {
			return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
		}
		return domainSample(rule, exps, at)
	case KindProduct:
		return evaluateProduct(ctx, rule, src, start.Add(-window), at)
	default:
		return Sample{OK: false, Error: "unknown rule kind", Fingerprint: "default"}
	}
}

func evaluatePromQL(ctx context.Context, projectID string, rule AlertRule, src Sources, at time.Time) Sample {
	if src.Metrics == nil {
		return Sample{OK: false, Error: "metrics store is unavailable", Fingerprint: "default"}
	}
	res, err := src.Metrics.InstantQuery(ctx, projectID, rule.Expr, at)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	if res == nil {
		return Sample{OK: false, Error: "metrics query returned no result", Fingerprint: "default"}
	}
	if res.Err != nil {
		return Sample{OK: false, Error: res.Err.Error(), Fingerprint: "default"}
	}
	switch v := res.Value.(type) {
	case promql.Vector:
		type candidate struct {
			value  float64
			labels map[string]string
			fp     string
		}
		var best *candidate
		for _, sample := range v {
			if math.IsNaN(sample.F) || math.IsInf(sample.F, 0) {
				continue
			}
			labels := map[string]string{}
			if m := sample.Metric.Map(); m != nil {
				labels = m
			}
			fp := Fingerprint(labels)
			cand := candidate{value: sample.F, labels: labels, fp: fp}
			if best == nil || betterSample(rule.Condition, cand.value, best.value) ||
				(cand.value == best.value && cand.fp < best.fp) {
				c := cand
				best = &c
			}
		}
		if best == nil {
			return Sample{OK: true, HasData: false, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
		}
		return Sample{OK: true, HasData: true, Value: best.value, Fingerprint: best.fp, Labels: best.labels}
	case promql.Scalar:
		if math.IsNaN(v.V) || math.IsInf(v.V, 0) {
			return Sample{OK: true, HasData: false, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
		}
		return Sample{OK: true, HasData: true, Value: v.V, Fingerprint: "default", Labels: map[string]string{}}
	default:
		return Sample{OK: true, HasData: false, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
	}
}

func betterSample(condition string, cand, cur float64) bool {
	switch condition {
	case "<", "<=":
		return cand < cur
	default:
		return cand > cur
	}
}

func evaluateQuery(ctx context.Context, projectID string, rule AlertRule, src Sources, start, end time.Time) Sample {
	if src.Telemetry == nil || !src.Telemetry.Available(ctx) {
		return Sample{OK: false, Error: "ClickHouse telemetry plane is unavailable", Fingerprint: "default"}
	}
	count, err := src.Telemetry.CountQuery(ctx, projectID, QuerySignal(rule), rule.Expr, start, end, 2*time.Second)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	return Sample{OK: true, HasData: true, Value: float64(count), Fingerprint: "default", Labels: map[string]string{}}
}

func evaluateErrors(ctx context.Context, rule AlertRule, src Sources, start, end time.Time) Sample {
	if src.Store == nil {
		return Sample{OK: false, Error: "store is unavailable", Fingerprint: "default"}
	}
	count, err := src.Store.CountErrorEventsBetween(ctx, start, end)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	return Sample{OK: true, HasData: true, Value: float64(count), Fingerprint: "default", Labels: map[string]string{}}
}

func evaluateUptime(ctx context.Context, rule AlertRule, src Sources, start, end time.Time) Sample {
	if src.Store == nil {
		return Sample{OK: false, Error: "store is unavailable", Fingerprint: "default"}
	}
	count, err := src.Store.CountDownChecks(ctx, start, end)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	return Sample{OK: true, HasData: true, Value: float64(count), Fingerprint: "default", Labels: map[string]string{}}
}

func evaluateProduct(ctx context.Context, rule AlertRule, src Sources, prevStart, currentEnd time.Time) Sample {
	if src.Store == nil {
		return Sample{OK: false, Error: "store is unavailable", Fingerprint: "default"}
	}
	window := ruleWindow(rule)
	mid := currentEnd.Add(-window)
	switch strings.ToLower(strings.TrimSpace(rule.Condition)) {
	case "traffic_drop":
		// An empty expression counts every product event in the project.
		return evaluateProductCountDrop(ctx, rule, src, prevStart, mid, currentEnd, strings.TrimSpace(rule.Expr))
	case "conversion_drop":
		// Conversion defaults to pageviews when the rule omits an event name.
		name := strings.TrimSpace(rule.Expr)
		if name == "" {
			name = "$pageview"
		}
		return evaluateProductCountDrop(ctx, rule, src, prevStart, mid, currentEnd, name)
	case "vitals_regression":
		return evaluateProductVitals(ctx, rule, src, prevStart, mid, currentEnd)
	default:
		return Sample{OK: false, Error: "unknown product rule condition", Fingerprint: "default"}
	}
}

func countProductEvents(ctx context.Context, src Sources, name string, since, until time.Time) (int64, error) {
	if counter, ok := src.Store.(productRangeCounter); ok {
		return counter.CountProductEventsInRange(ctx, name, since, until)
	}
	return src.Store.CountProductEvents(ctx, name, since, until)
}

func evaluateProductCountDrop(ctx context.Context, rule AlertRule, src Sources, prevStart, mid, currentEnd time.Time, name string) Sample {
	prev, err := countProductEvents(ctx, src, name, prevStart, mid)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	cur, err := countProductEvents(ctx, src, name, mid, currentEnd)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	drop := productDropPercent(prev, cur, productMinSamples(rule))
	return Sample{OK: true, HasData: true, Value: drop, Fingerprint: "default", Labels: map[string]string{}}
}

func evaluateProductVitals(ctx context.Context, rule AlertRule, src Sources, prevStart, mid, currentEnd time.Time) Sample {
	metric := ProductVitalsMetric(rule)
	prev, err := src.Store.ProductVitalsValue(ctx, metric, prevStart, mid)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	cur, err := src.Store.ProductVitalsValue(ctx, metric, mid, currentEnd)
	if err != nil {
		return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
	}
	if sampler, ok := src.Store.(productVitalsSampler); ok {
		prevSamples, err := sampler.CountProductVitalsSamples(ctx, metric, prevStart, mid)
		if err != nil {
			return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
		}
		curSamples, err := sampler.CountProductVitalsSamples(ctx, metric, mid, currentEnd)
		if err != nil {
			return Sample{OK: false, Error: err.Error(), Fingerprint: "default"}
		}
		if prevSamples < productMinSamples(rule) || curSamples <= 0 {
			return Sample{OK: true, HasData: true, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
		}
	}
	value := productVitalsRegressionPercent(prev, cur)
	return Sample{OK: true, HasData: true, Value: value, Fingerprint: "default", Labels: map[string]string{}}
}

func productDropPercent(prev, cur, minSamples int64) float64 {
	if prev < minSamples || prev <= 0 {
		return 0
	}
	return (float64(prev-cur) / float64(prev)) * 100
}

func productVitalsRegressionPercent(prev, cur float64) float64 {
	if prev <= 0 || cur <= 0 || math.IsNaN(prev) || math.IsNaN(cur) || math.IsInf(prev, 0) || math.IsInf(cur, 0) {
		return 0
	}
	pct := ((cur - prev) / prev) * 100
	if math.IsNaN(pct) || math.IsInf(pct, 0) {
		return 0
	}
	return pct
}

func domainSample(rule AlertRule, exps []DomainExpiration, at time.Time) Sample {
	filter := domainFilter(rule)
	var earliest *time.Time
	var chosen DomainExpiration
	found := false
	for _, exp := range exps {
		if filter != "" && !domainMatchesFilter(exp, filter) {
			continue
		}
		if exp.ExpiresAt.IsZero() {
			continue
		}
		if earliest == nil || exp.ExpiresAt.Before(*earliest) {
			t := exp.ExpiresAt
			earliest = &t
			chosen = exp
			found = true
		}
	}
	if !found || earliest == nil {
		return Sample{OK: true, HasData: false, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
	}
	days := earliest.Sub(at).Hours() / 24
	return Sample{OK: true, HasData: true, Value: days, Fingerprint: "default", Labels: map[string]string{
		"domain": chosen.Name, "domain_id": chosen.DomainID,
	}}
}

func domainFilter(rule AlertRule) string {
	return strings.TrimSpace(rule.Expr)
}

func domainMatchesFilter(exp DomainExpiration, filter string) bool {
	lower := strings.ToLower(filter)
	for _, part := range strings.Split(lower, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if token == "*" {
			return true
		}
		name := strings.ToLower(exp.Name)
		if name == token {
			return true
		}
		if tag, ok := strings.CutPrefix(token, "tag:"); ok {
			for _, t := range exp.Tags {
				if strings.ToLower(t) == tag {
					return true
				}
			}
			continue
		}
		for _, t := range exp.Tags {
			if strings.ToLower(t) == token {
				return true
			}
		}
	}
	return false
}

// PreviewPoint is one point in the 24-hour would-have-fired preview.
type PreviewPoint struct {
	At        time.Time `json:"at"`
	Value     float64   `json:"value"`
	WouldFire bool      `json:"wouldFire"`
}

// Preview is the alert rule would-have-fired replay response.
type Preview struct {
	RuleID         string         `json:"ruleId,omitempty"`
	Kind           string         `json:"kind"`
	WindowsChecked int            `json:"windowsChecked"`
	WouldFireCount int            `json:"wouldFireCount"`
	FirstAt        *time.Time     `json:"firstAt,omitempty"`
	LastAt         *time.Time     `json:"lastAt,omitempty"`
	Points         []PreviewPoint `json:"points"`
}

// PreviewRule replays the same condition and state machine logic as live
// evaluation over the last 24 hours in bounded steps. It never writes state or
// alert rows.
func PreviewRule(ctx context.Context, projectID string, rule AlertRule, src Sources, now time.Time) Preview {
	end := now.UTC()
	start := end.Add(-PreviewWindow)

	times := make([]time.Time, 0, 49)
	for t := start; !t.After(end); t = t.Add(PreviewStep) {
		times = append(times, t)
	}

	out := Preview{
		Kind:   rule.Kind,
		Points: make([]PreviewPoint, 0, len(times)),
	}

	var rangeByTime map[int64][]promqlRangePoint
	rangeFailed := false
	if rule.Kind == KindPromQL {
		if src.Metrics == nil {
			rangeFailed = true
		} else {
			payload, err := src.Metrics.RangeQueryPayload(ctx, projectID, rule.Expr, start, end, PreviewStep)
			if err != nil {
				rangeFailed = true
			} else {
				rangeByTime = parseRangePayload(payload, rule.Condition)
			}
		}
	}

	var domainExps []DomainExpiration
	domainFailed := false
	if rule.Kind == KindDomain {
		if src.Store == nil {
			domainFailed = true
		} else {
			exps, err := src.Store.ListDomainExpirations(ctx)
			if err != nil {
				domainFailed = true
			} else {
				domainExps = exps
			}
		}
	}

	queryUnavailable := false
	if rule.Kind == KindQuery {
		if src.Telemetry == nil || !src.Telemetry.Available(ctx) {
			queryUnavailable = true
		}
	}

	state := RuleState{State: StateInactive}
	for _, at := range times {
		var sample Sample
		switch rule.Kind {
		case KindPromQL:
			if rangeFailed {
				sample = Sample{OK: false, Error: "metrics range query unavailable", Fingerprint: "default"}
			} else {
				sample = rangeSample(rule, rangeByTime, at)
			}
		case KindDomain:
			if domainFailed {
				sample = Sample{OK: false, Error: "store is unavailable", Fingerprint: "default"}
			} else {
				sample = domainSample(rule, domainExps, at)
			}
		case KindQuery:
			if queryUnavailable {
				sample = Sample{OK: false, Error: "ClickHouse telemetry plane is unavailable", Fingerprint: "default"}
			} else {
				window := ruleWindow(rule)
				sample = evaluateQuery(ctx, projectID, rule, src, at.Add(-window), at)
			}
		default:
			sample = EvaluateAt(ctx, projectID, rule, src, at)
		}

		value := sample.Value
		if !sample.OK || sample.Error != "" || math.IsNaN(value) || math.IsInf(value, 0) {
			value = 0
		} else {
			matched := SampleMatches(rule, sample)
			state, _ = Advance(state, matched, at, rule.ForSeconds)
		}
		wouldFire := state.State == StateFiring
		if wouldFire {
			out.WouldFireCount++
			t := at
			if out.FirstAt == nil {
				out.FirstAt = &t
			}
			last := at
			out.LastAt = &last
		}
		out.Points = append(out.Points, PreviewPoint{At: at, Value: value, WouldFire: wouldFire})
	}
	out.WindowsChecked = len(out.Points)
	return out
}

type promqlRangePoint struct {
	value  float64
	labels map[string]string
	fp     string
}

func rangeSample(rule AlertRule, byTime map[int64][]promqlRangePoint, at time.Time) Sample {
	items := byTime[at.UTC().UnixMilli()]
	if len(items) == 0 {
		return Sample{OK: true, HasData: false, Value: 0, Fingerprint: "default", Labels: map[string]string{}}
	}
	best := items[0]
	for _, item := range items[1:] {
		if betterSample(rule.Condition, item.value, best.value) ||
			(item.value == best.value && item.fp < best.fp) {
			best = item
		}
	}
	labels := best.labels
	if labels == nil {
		labels = map[string]string{}
	}
	fp := best.fp
	if fp == "" {
		fp = Fingerprint(labels)
	}
	return Sample{OK: true, HasData: true, Value: best.value, Fingerprint: fp, Labels: labels}
}

func parseRangePayload(payload metrics.QueryPayload, condition string) map[int64][]promqlRangePoint {
	out := map[int64][]promqlRangePoint{}
	add := func(tsMillis int64, value float64, labels map[string]string) {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return
		}
		out[tsMillis] = append(out[tsMillis], promqlRangePoint{value: value, labels: labels, fp: Fingerprint(labels)})
	}
	if payload.Result == nil {
		return out
	}
	raw, err := json.Marshal(payload.Result)
	if err != nil {
		return out
	}
	switch payload.ResultType {
	case "matrix", "":
		var series []struct {
			Metric map[string]string `json:"metric"`
			Values [][]any           `json:"values"`
		}
		if err := json.Unmarshal(raw, &series); err != nil {
			return out
		}
		for _, s := range series {
			labels := s.Metric
			if labels == nil {
				labels = map[string]string{}
			}
			for _, pair := range s.Values {
				if len(pair) < 2 {
					continue
				}
				ts, ok := anyFloat(pair[0])
				if !ok {
					continue
				}
				val, ok := anyFloat(pair[1])
				if !ok {
					continue
				}
				add(int64(math.Round(ts*1000)), val, labels)
			}
		}
	case "vector":
		var vector []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
		}
		if err := json.Unmarshal(raw, &vector); err != nil {
			return out
		}
		for _, s := range vector {
			if len(s.Value) < 2 {
				continue
			}
			ts, ok := anyFloat(s.Value[0])
			if !ok {
				continue
			}
			val, ok := anyFloat(s.Value[1])
			if !ok {
				continue
			}
			add(int64(math.Round(ts*1000)), val, s.Metric)
		}
	case "scalar":
		var scalar []any
		if err := json.Unmarshal(raw, &scalar); err != nil || len(scalar) < 2 {
			return out
		}
		ts, ok := anyFloat(scalar[0])
		if !ok {
			return out
		}
		val, ok := anyFloat(scalar[1])
		if !ok {
			return out
		}
		add(int64(math.Round(ts*1000)), val, map[string]string{})
	}
	return out
}

func anyFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		switch s {
		case "NaN", "+Inf", "-Inf", "Inf":
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// SortedKeys returns a stable sorted copy of map keys.
func SortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
