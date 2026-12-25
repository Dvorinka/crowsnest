package alerting

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/prometheus/prometheus/promql"

	"github.com/Dvorinka/crowsnest/internal/metrics"
)

type fakeStore struct {
	errors   int64
	down     int64
	exps     []DomainExpiration
	prevProd int64
	curProd  int64
}

func (f *fakeStore) CountErrorEventsBetween(ctx context.Context, since, until time.Time) (int64, error) {
	return f.errors, nil
}

func (f *fakeStore) CountDownChecks(ctx context.Context, since, until time.Time) (int64, error) {
	return f.down, nil
}

func (f *fakeStore) ListDomainExpirations(ctx context.Context) ([]DomainExpiration, error) {
	return f.exps, nil
}

func (f *fakeStore) CountProductEvents(ctx context.Context, name string, since, until time.Time) (int64, error) {
	if until.Sub(since) <= 0 {
		return 0, nil
	}
	// First (older) window is the baseline, the newer window is current.
	now := time.Now().UTC()
	if until.Before(now.Add(-15 * time.Minute)) {
		return f.prevProd, nil
	}
	return f.curProd, nil
}

type fakeMetrics struct {
	result  *promql.Result
	payload metrics.QueryPayload
}

func (f *fakeMetrics) InstantQuery(ctx context.Context, projectID, query string, ts time.Time) (*promql.Result, error) {
	return f.result, nil
}

func (f *fakeMetrics) RangeQueryPayload(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) (metrics.QueryPayload, error) {
	return f.payload, nil
}

type fakeTelemetry struct {
	available bool
	count     int64
}

func (f *fakeTelemetry) Available(ctx context.Context) bool { return f.available }

func (f *fakeTelemetry) CountQuery(ctx context.Context, projectID, signal, input string, start, end time.Time, timeout time.Duration) (int64, error) {
	return f.count, nil
}

func TestAlertRuleNormalizationAndValidation(t *testing.T) {
	rule := AlertRule{Name: "  Queue high  ", Kind: "PROMQL", Expr: "queue_depth > 50", Severity: "warning"}
	if err := NormalizeRule(&rule); err != nil {
		t.Fatalf("normalize promql: %v", err)
	}
	if rule.Name != "Queue high" || rule.Kind != KindPromQL || rule.Condition != ">" || rule.WindowSeconds != 300 || rule.Severity != SeverityWarn {
		t.Fatalf("normalized promql rule = %+v", rule)
	}
	if rule.Labels == nil || rule.Annotations == nil {
		t.Fatalf("expected non-nil labels and annotations")
	}

	defaults := []struct {
		kind string
		want string
	}{
		{KindQuery, "count_above"}, {KindErrors, "count_above"}, {KindUptime, "count_above"},
		{KindDomain, "expiry_days"}, {KindProduct, "traffic_drop"},
	}
	for _, tc := range defaults {
		r := AlertRule{Name: "Rule", Kind: tc.kind}
		switch tc.kind {
		case KindQuery:
			r.Expr = "level:error"
			r.Labels = map[string]any{"signal": "logs"}
		case KindDomain:
			r.Threshold = 14
		}
		if err := NormalizeRule(&r); err != nil {
			t.Fatalf("normalize %s: %v", tc.kind, err)
		}
		if r.Condition != tc.want {
			t.Fatalf("%s default condition = %q, want %q", tc.kind, r.Condition, tc.want)
		}
		if r.Severity != SeverityWarn || r.WindowSeconds != 300 {
			t.Fatalf("%s defaults = severity %q window %d", tc.kind, r.Severity, r.WindowSeconds)
		}
	}

	if got, ok := NormalizeSeverity("warning"); !ok || got != "warn" {
		t.Fatalf("legacy warning severity = %q ok=%v", got, ok)
	} else if got, ok := NormalizeSeverity("critical"); !ok || got != "critical" {
		t.Fatalf("critical severity = %q ok=%v", got, ok)
	} else if _, ok := NormalizeSeverity("loud"); ok {
		t.Fatalf("accepted unknown severity")
	}

	badCases := []struct {
		name string
		rule AlertRule
		code string
	}{
		{"empty name", AlertRule{Name: " ", Kind: KindErrors}, "invalid_name"},
		{"bad kind", AlertRule{Name: "A", Kind: "bogus"}, "invalid_kind"},
		{"promql expr", AlertRule{Name: "A", Kind: KindPromQL, Expr: "foo("}, "invalid_expr"},
		{"query expr", AlertRule{Name: "A", Kind: KindQuery, Expr: ""}, "invalid_expr"},
		{"query signal", AlertRule{Name: "A", Kind: KindQuery, Expr: "x", Labels: map[string]any{"signal": "metrics"}}, "invalid_signal"},
		{"bad condition", AlertRule{Name: "A", Kind: KindErrors, Condition: "explode"}, "invalid_condition"},
		{"bad window", AlertRule{Name: "A", Kind: KindErrors, WindowSeconds: 10}, "invalid_window"},
		{"bad for", AlertRule{Name: "A", Kind: KindErrors, ForSeconds: -1}, "invalid_for"},
		{"bad severity", AlertRule{Name: "A", Kind: KindErrors, Severity: "page"}, "invalid_severity"},
		{"bad threshold", AlertRule{Name: "A", Kind: KindErrors, Threshold: -1}, "invalid_threshold"},
		{"nan threshold", AlertRule{Name: "A", Kind: KindPromQL, Expr: "up", Threshold: math.NaN()}, "invalid_threshold"},
		{"product range", AlertRule{Name: "A", Kind: KindProduct, Threshold: 101}, "invalid_threshold"},
	}
	for _, tc := range badCases {
		err := NormalizeRule(&tc.rule)
		if err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
		re, ok := err.(*RuleError)
		if !ok || re.Code != tc.code {
			t.Fatalf("%s: error = %v, want code %s", tc.name, err, tc.code)
		}
	}
}

func TestAdvanceStateMachine(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	// Immediate firing with for=0, no duplicate firing event while firing.
	next, event := Advance(RuleState{State: StateInactive}, true, t0, 0)
	if next.State != StateFiring || event != "firing" || next.FiringSince == nil || !next.FiringSince.Equal(t0) {
		t.Fatalf("inactive -> firing = %+v event=%q", next, event)
	}
	next2, event := Advance(next, true, t0.Add(time.Minute), 0)
	if next2.State != StateFiring || event != "" {
		t.Fatalf("firing -> firing event = %+v %q", next2, event)
	}
	resolved, event := Advance(next2, false, t0.Add(2*time.Minute), 0)
	if resolved.State != StateInactive || event != "resolved" {
		t.Fatalf("firing -> inactive = %+v event=%q", resolved, event)
	}

	// Pending lasts for_seconds before firing.
	pending, event := Advance(RuleState{State: StateInactive}, true, t0, 120)
	if pending.State != StatePending || event != "" || pending.PendingSince == nil || !pending.PendingSince.Equal(t0) {
		t.Fatalf("inactive -> pending = %+v event=%q", pending, event)
	}
	still, event := Advance(pending, true, t0.Add(time.Minute), 120)
	if still.State != StatePending || event != "" {
		t.Fatalf("pending before for = %+v event=%q", still, event)
	}
	fired, event := Advance(still, true, t0.Add(2*time.Minute), 120)
	if fired.State != StateFiring || event != "firing" || fired.FiringSince == nil {
		t.Fatalf("pending -> firing = %+v event=%q", fired, event)
	}
	cleared, event := Advance(pending, false, t0.Add(30*time.Second), 120)
	if cleared.State != StateInactive || event != "" || cleared.PendingSince != nil {
		t.Fatalf("pending -> inactive = %+v event=%q", cleared, event)
	}
}

func TestConditionMatchesAllKinds(t *testing.T) {
	if !ConditionMatches(AlertRule{Kind: KindPromQL, Condition: ">", Threshold: 50}, 51) {
		t.Fatal("promql > should match")
	}
	if ConditionMatches(AlertRule{Kind: KindPromQL, Condition: ">", Threshold: 50}, 50) {
		t.Fatal("promql > matched equal value")
	}
	if !ConditionMatches(AlertRule{Kind: KindPromQL, Condition: "<=", Threshold: 5}, 5) {
		t.Fatal("promql <= should match")
	}
	if !ConditionMatches(AlertRule{Kind: KindErrors, Condition: "count_above", Threshold: 2}, 3) {
		t.Fatal("count_above should match")
	}
	if !ConditionMatches(AlertRule{Kind: KindQuery, Condition: "absence", Threshold: 0}, 0) {
		t.Fatal("absence should match zero")
	}
	if !ConditionMatches(AlertRule{Kind: KindDomain, Condition: "expiry_days", Threshold: 14}, 10) {
		t.Fatal("expiry_days should match inside threshold")
	}
	if ConditionMatches(AlertRule{Kind: KindDomain, Condition: "expiry_days", Threshold: 14}, 20) {
		t.Fatal("expiry_days matched outside threshold")
	}
	if !ConditionMatches(AlertRule{Kind: KindProduct, Condition: "traffic_drop", Threshold: 50}, 60) {
		t.Fatal("traffic_drop should match 60 percent drop")
	}
	if ConditionMatches(AlertRule{Kind: KindProduct, Condition: "traffic_drop", Threshold: 50}, 20) {
		t.Fatal("traffic_drop matched 20 percent drop")
	}
}

func TestEvaluateAtAllKindsAndUnavailableTelemetry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	// PromQL scalar.
	ms := &fakeMetrics{result: &promql.Result{Value: promql.Scalar{V: 75}}}
	sample := EvaluateAt(ctx, "p", AlertRule{Kind: KindPromQL, Expr: "queue_depth", Condition: ">", Threshold: 50, WindowSeconds: 300}, Sources{Metrics: ms}, now)
	if !sample.OK || !sample.HasData || sample.Value != 75 {
		t.Fatalf("promql scalar sample = %+v", sample)
	}

	// Metrics unavailable is a soft error, not a panic.
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindPromQL, Expr: "up"}, Sources{}, now)
	if sample.OK || sample.Error == "" {
		t.Fatalf("missing metrics should be unavailable: %+v", sample)
	}

	// Query with available telemetry.
	tel := &fakeTelemetry{available: true, count: 7}
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindQuery, Expr: "level:error", Labels: map[string]any{"signal": "logs"}, WindowSeconds: 300}, Sources{Telemetry: tel}, now)
	if !sample.OK || sample.Value != 7 {
		t.Fatalf("query sample = %+v", sample)
	}

	// Query without ClickHouse reports unavailable and never fires.
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindQuery, Expr: "level:error", WindowSeconds: 300}, Sources{}, now)
	if sample.OK || sample.Error == "" {
		t.Fatalf("missing telemetry should be unavailable: %+v", sample)
	}

	// Errors, uptime, domain and product store reads.
	fs := &fakeStore{
		errors: 4,
		down:   2,
		exps:   []DomainExpiration{{DomainID: "d1", Name: "example.test", ExpiresAt: now.Add(10 * 24 * time.Hour)}},
	}
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindErrors, WindowSeconds: 300}, Sources{Store: fs}, now)
	if !sample.OK || sample.Value != 4 {
		t.Fatalf("errors sample = %+v", sample)
	}
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindUptime, WindowSeconds: 300}, Sources{Store: fs}, now)
	if !sample.OK || sample.Value != 2 {
		t.Fatalf("uptime sample = %+v", sample)
	}
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindDomain, Condition: "expiry_days", Threshold: 14, WindowSeconds: 300}, Sources{Store: fs}, now)
	if !sample.OK || !sample.HasData || math.Round(sample.Value) != 10 {
		t.Fatalf("domain sample = %+v", sample)
	}

	// Empty project domain list does not fire.
	sample = EvaluateAt(ctx, "p", AlertRule{Kind: KindDomain, Condition: "expiry_days", Threshold: 14, WindowSeconds: 300}, Sources{Store: &fakeStore{}}, now)
	if !sample.OK || sample.HasData {
		t.Fatalf("empty domain sample = %+v", sample)
	}
}

func TestPreviewReplaysConditionWithoutWrites(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-12 * time.Hour)
	fs := &countingErrorStore{cutoff: cutoff}
	rule := AlertRule{Name: "Errors spike", Kind: KindErrors, Condition: "count_above", Threshold: 2, WindowSeconds: 300}
	if err := NormalizeRule(&rule); err != nil {
		t.Fatal(err)
	}
	preview := PreviewRule(ctx, "p", rule, Sources{Store: fs}, now)
	if len(preview.Points) < 48 || preview.WindowsChecked != len(preview.Points) {
		t.Fatalf("preview points = %d checked = %d", len(preview.Points), preview.WindowsChecked)
	}
	if preview.WouldFireCount == 0 || preview.FirstAt == nil || preview.LastAt == nil {
		t.Fatalf("preview should fire after cutoff: count=%d first=%v last=%v", preview.WouldFireCount, preview.FirstAt, preview.LastAt)
	}
	if preview.FirstAt.Before(cutoff) || !preview.Points[len(preview.Points)-1].WouldFire {
		t.Fatalf("unexpected first fire %v last point %+v", preview.FirstAt, preview.Points[len(preview.Points)-1])
	}
	if fs.writes != 0 {
		t.Fatalf("preview performed writes: %d", fs.writes)
	}

	// Same condition at the last point evaluates true under live EvaluateAt.
	live := EvaluateAt(ctx, "p", rule, Sources{Store: fs}, now)
	if !live.OK || !ConditionMatches(rule, live.Value) {
		t.Fatalf("live evaluation did not match replay: %+v", live)
	}
}

type countingErrorStore struct {
	cutoff time.Time
	writes int
}

func (c *countingErrorStore) CountErrorEventsBetween(ctx context.Context, since, until time.Time) (int64, error) {
	if !until.After(c.cutoff) {
		return 0, nil
	}
	return 5, nil
}

func (c *countingErrorStore) CountDownChecks(ctx context.Context, since, until time.Time) (int64, error) {
	return 0, nil
}

func (c *countingErrorStore) ListDomainExpirations(ctx context.Context) ([]DomainExpiration, error) {
	return nil, nil
}

func (c *countingErrorStore) CountProductEvents(ctx context.Context, name string, since, until time.Time) (int64, error) {
	return 0, nil
}

func TestPreviewPromQLRangePayload(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 12, 0, 0, 500_000_000, time.UTC)
	start := now.UTC().Add(-PreviewWindow)
	values := [][]any{}
	for i := 0; i < 4; i++ {
		at := start.Add(time.Duration(i) * PreviewStep)
		values = append(values, []any{float64(at.UnixMilli()) / 1000.0, "100"})
	}
	ms := &fakeMetrics{payload: metrics.QueryPayload{
		ResultType: "matrix",
		Result: []map[string]any{{
			"metric": map[string]string{"job": "api"},
			"values": values,
		}},
	}}
	rule := AlertRule{Name: "Queue high", Kind: KindPromQL, Expr: "queue_depth", Condition: ">", Threshold: 50, WindowSeconds: 300}
	if err := NormalizeRule(&rule); err != nil {
		t.Fatal(err)
	}
	preview := PreviewRule(ctx, "p", rule, Sources{Metrics: ms}, now)
	if preview.WouldFireCount != 4 || preview.FirstAt == nil || preview.LastAt == nil {
		t.Fatalf("promql preview = count %d first %v last %v", preview.WouldFireCount, preview.FirstAt, preview.LastAt)
	}
	if preview.Points[0].Value != 100 || !preview.Points[0].WouldFire {
		t.Fatalf("first promql point = %+v", preview.Points[0])
	}
	if preview.Points[len(preview.Points)-1].WouldFire {
		t.Fatalf("missing range points must not fire")
	}
}

func TestPreviewQueryUnavailableReportsZeroPoints(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	rule := AlertRule{Name: "Trace errors", Kind: KindQuery, Expr: "level:error", Labels: map[string]any{"signal": "traces"}, WindowSeconds: 300}
	if err := NormalizeRule(&rule); err != nil {
		t.Fatal(err)
	}
	preview := PreviewRule(ctx, "p", rule, Sources{}, now)
	if len(preview.Points) < 48 || preview.WouldFireCount != 0 || preview.FirstAt != nil {
		t.Fatalf("unavailable query preview = %+v", preview)
	}
	for _, p := range preview.Points {
		if p.Value != 0 || p.WouldFire {
			t.Fatalf("unavailable query point = %+v", p)
		}
	}
}

func TestProductTrafficDrop(t *testing.T) {
	rule := AlertRule{Name: "Traffic drop", Kind: KindProduct, Condition: "traffic_drop", Threshold: 50}
	if err := NormalizeRule(&rule); err != nil {
		t.Fatal(err)
	}
	fs := &productStore{prev: 100, cur: 20}
	sample := EvaluateAt(context.Background(), "p", rule, Sources{Store: fs}, time.Now().UTC())
	if !sample.OK || math.Round(sample.Value) != 80 || !ConditionMatches(rule, sample.Value) {
		t.Fatalf("traffic drop sample = %+v", sample)
	}
	fs.cur = 90
	sample = EvaluateAt(context.Background(), "p", rule, Sources{Store: fs}, time.Now().UTC())
	if ConditionMatches(rule, sample.Value) {
		t.Fatalf("small drop should not match: %+v", sample)
	}
	fs.prev = 2
	fs.cur = 0
	sample = EvaluateAt(context.Background(), "p", rule, Sources{Store: fs}, time.Now().UTC())
	if sample.Value != 0 || ConditionMatches(rule, sample.Value) {
		t.Fatalf("low traffic baseline must not page: %+v", sample)
	}
}

type productStore struct {
	prev, cur int64
	calls     int
}

func (p *productStore) CountErrorEventsBetween(ctx context.Context, since, until time.Time) (int64, error) {
	return 0, nil
}

func (p *productStore) CountDownChecks(ctx context.Context, since, until time.Time) (int64, error) {
	return 0, nil
}

func (p *productStore) ListDomainExpirations(ctx context.Context) ([]DomainExpiration, error) {
	return nil, nil
}

func (p *productStore) CountProductEvents(ctx context.Context, name string, since, until time.Time) (int64, error) {
	p.calls++
	if p.calls%2 == 1 {
		return p.prev, nil
	}
	return p.cur, nil
}
