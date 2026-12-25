package telemetry

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/query"
)

const (
	TraceHistBuckets = 24
	MaxTraceSpans    = 5000
)

// TraceSummary is one row in GET /api/v1/traces.
type TraceSummary struct {
	TraceID       string    `json:"traceId"`
	RootSpanName  string    `json:"rootSpanName"`
	RootService   string    `json:"rootService"`
	Services      []string  `json:"services"`
	StartTime     time.Time `json:"startTime"`
	DurationNS    int64     `json:"durationNs"`
	SpanCount     uint64    `json:"spanCount"`
	ErrorCount    uint64    `json:"errorCount"`
	Status        string    `json:"status"`
	TopDependency string    `json:"topDependency,omitempty"`
}

// TraceListOptions filters GET /api/v1/traces.
type TraceListOptions struct {
	ProjectID string
	Query     string
	Start     time.Time
	End       time.Time
	MinDurNS  int64
	MaxDurNS  int64
	Service   string
	Status    string
	Sort      string // "slow" or "new"
	Limit     int
	Timeout   time.Duration
}

// TraceListResult contains summarized traces and the 24-bucket log-scale
// duration histogram (10 ms to 10 s, 8 buckets per decade).
type TraceListResult struct {
	Traces    []TraceSummary `json:"traces"`
	Histogram []uint64       `json:"histogram"`
	Total     uint64         `json:"total"`
	Range     map[string]any `json:"range"`
}

// TraceDetailResult is the payload of GET /api/v1/traces/:traceId.
type TraceDetailResult struct {
	TraceID   string        `json:"traceId"`
	Spans     []TraceDetail `json:"spans"`
	Truncated bool          `json:"truncated"`
	LogCount  uint64        `json:"logCount"`
}

// TraceDetail extends TraceRow with nested span events and links.
type TraceDetail struct {
	Timestamp          time.Time         `json:"timestamp"`
	TraceID            string            `json:"traceId"`
	SpanID             string            `json:"spanId"`
	ParentSpanID       string            `json:"parentSpanId,omitempty"`
	TraceState         string            `json:"traceState,omitempty"`
	SpanName           string            `json:"spanName"`
	SpanKind           string            `json:"spanKind"`
	EffectiveKind      string            `json:"effectiveKind"`
	ServiceName        string            `json:"serviceName"`
	ResourceAttributes map[string]string `json:"resourceAttributes,omitempty"`
	ScopeName          string            `json:"scopeName,omitempty"`
	ScopeVersion       string            `json:"scopeVersion,omitempty"`
	SpanAttributes     map[string]string `json:"spanAttributes,omitempty"`
	Duration           int64             `json:"duration"`
	StatusCode         string            `json:"statusCode"`
	StatusMessage      string            `json:"statusMessage,omitempty"`
	EntityIDs          []string          `json:"entityIds,omitempty"`
	DependencyType     string            `json:"dependencyType,omitempty"`
	DependencySystem   string            `json:"dependencySystem,omitempty"`
	DependencyTarget   string            `json:"dependencyTarget,omitempty"`
	DependencyEntityID string            `json:"dependencyEntityId,omitempty"`
	Events             []SpanEvent       `json:"events,omitempty"`
	Links              []SpanLink        `json:"links,omitempty"`
}

func compileWhereClause(schema query.Schema, projectID, input string, start, end time.Time, timeout time.Duration) (string, []any, int64, error) {
	compiled, err := query.Compile(input, query.Options{
		Schema: schema, ProjectID: projectID, Start: start, End: end, Limit: 100, Timeout: timeout,
	})
	if err != nil {
		return "", nil, 0, err
	}
	prefix := "SELECT * FROM " + schema.Table + " WHERE "
	suffix := " ORDER BY " + schema.TimeColumn + " DESC LIMIT ? SETTINGS max_execution_time = ?"
	if !strings.HasPrefix(compiled.SQL, prefix) || !strings.HasSuffix(compiled.SQL, suffix) {
		return "", nil, 0, fmt.Errorf("telemetry: unexpected compiled query shape")
	}
	whereSQL := strings.TrimSuffix(strings.TrimPrefix(compiled.SQL, prefix), suffix)
	args := searchArgs(compiled)
	timeoutSec, _ := args[len(args)-1].(int64)
	if timeoutSec < 1 {
		timeoutSec = 5
	}
	return whereSQL, args[:len(args)-2], timeoutSec, nil
}

// DurationBucket maps nanoseconds to 0..23 (8 buckets/decade from 10ms to 10s).
func DurationBucket(durNS int64) int {
	ms := float64(durNS) / 1e6
	if ms < 10 {
		return 0
	}
	b := int(math.Floor(math.Log10(ms/10.0) * 8.0))
	if b < 0 {
		return 0
	}
	if b >= TraceHistBuckets {
		return TraceHistBuckets - 1
	}
	return b
}

// ListTraces returns aggregated traces and a 24-bucket duration histogram.
func (s *Service) ListTraces(ctx context.Context, opts TraceListOptions) (TraceListResult, error) {
	if !s.Available(ctx) {
		return TraceListResult{}, s.Err()
	}
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 50
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	whereSQL, whereArgs, timeoutSec, err := compileWhereClause(TraceSchema, opts.ProjectID, opts.Query, opts.Start, opts.End, opts.Timeout)
	if err != nil {
		return TraceListResult{}, err
	}
	if svc := strings.TrimSpace(opts.Service); svc != "" {
		whereSQL += " AND ServiceName = ?"
		whereArgs = append(whereArgs, svc)
	}
	var having []string
	var havingArgs []any
	if opts.Status == "error" {
		having = append(having, "countIf(StatusCode = 'error') > 0")
	} else if opts.Status == "ok" {
		having = append(having, "countIf(StatusCode = 'error') = 0")
	}
	if opts.MinDurNS > 0 {
		having = append(having, "DurationNs >= ?")
		havingArgs = append(havingArgs, opts.MinDurNS)
	}
	if opts.MaxDurNS > 0 {
		having = append(having, "DurationNs <= ?")
		havingArgs = append(havingArgs, opts.MaxDurNS)
	}
	orderBy := "StartTime DESC"
	if opts.Sort == "slow" {
		orderBy = "DurationNs DESC, StartTime DESC"
	}

	qctx, cancel := s.readContext(ctx, opts.Timeout)
	defer cancel()

	// Histogram spans the whole filtered range before duration brush bounds.
	hist := make([]uint64, TraceHistBuckets)
	histSQL, histArgs := s.prepareReadSQL(`SELECT DurationNs, count() FROM (
		SELECT TraceId, max(Duration) AS DurationNs
		FROM otel_traces
		WHERE `+whereSQL+`
		GROUP BY TraceId
	) GROUP BY DurationNs LIMIT 20000 SETTINGS max_execution_time = ?`, append(append([]any(nil), whereArgs...), timeoutSec))
	hRows, err := s.read.Query(qctx, histSQL, histArgs...)
	if err != nil {
		return TraceListResult{}, err
	}
	var total uint64
	for hRows.Next() {
		var dur int64
		var cnt uint64
		if err := hRows.Scan(&dur, &cnt); err != nil {
			hRows.Close()
			return TraceListResult{}, err
		}
		hist[DurationBucket(dur)] += cnt
		total += cnt
	}
	if err := hRows.Err(); err != nil {
		hRows.Close()
		return TraceListResult{}, err
	}
	hRows.Close()

	havingSQL := ""
	if len(having) > 0 {
		havingSQL = " HAVING " + strings.Join(having, " AND ")
	}
	listSQL := `SELECT
		TraceId,
		argMin(SpanName, if(ParentSpanId = '', 0, 1)) AS RootSpanName,
		argMin(ServiceName, if(ParentSpanId = '', 0, 1)) AS RootService,
		groupUniqArray(20)(ServiceName) AS Services,
		min(Timestamp) AS StartTime,
		max(Duration) AS DurationNs,
		count() AS SpanCount,
		countIf(StatusCode = 'error') AS ErrorCount,
		anyIf(DependencyTarget, DependencyTarget != '') AS TopDependency
	FROM otel_traces
	WHERE ` + whereSQL + `
	GROUP BY TraceId` + havingSQL + `
	ORDER BY ` + orderBy + `
	LIMIT ? SETTINGS max_execution_time = ?`

	listArgs := make([]any, 0, len(whereArgs)+len(havingArgs)+2)
	listArgs = append(listArgs, whereArgs...)
	listArgs = append(listArgs, havingArgs...)
	listArgs = append(listArgs, opts.Limit, timeoutSec)
	listSQL, listArgs = s.prepareReadSQL(listSQL, listArgs)

	rows, err := s.read.Query(qctx, listSQL, listArgs...)
	if err != nil {
		return TraceListResult{}, err
	}
	defer rows.Close()
	traces := []TraceSummary{}
	for rows.Next() {
		var t TraceSummary
		if err := rows.Scan(&t.TraceID, &t.RootSpanName, &t.RootService, &t.Services, &t.StartTime, &t.DurationNS, &t.SpanCount, &t.ErrorCount, &t.TopDependency); err != nil {
			return TraceListResult{}, err
		}
		if t.Services == nil {
			t.Services = []string{}
		}
		if t.ErrorCount > 0 {
			t.Status = "error"
		} else {
			t.Status = "ok"
		}
		traces = append(traces, t)
	}
	if err := rows.Err(); err != nil {
		return TraceListResult{}, err
	}
	return TraceListResult{
		Traces:    traces,
		Histogram: hist,
		Total:     total,
		Range: map[string]any{
			"from": opts.Start.UTC().Format(time.RFC3339),
			"to":   opts.End.UTC().Format(time.RFC3339),
		},
	}, nil
}

// GetTrace fetches all spans for one trace inside a project (hard cap 5000)
// along with nested Events/Links and the count of correlated log rows.
func (s *Service) GetTrace(ctx context.Context, projectID, traceID string, limit int) (TraceDetailResult, error) {
	if !s.Available(ctx) {
		return TraceDetailResult{}, s.Err()
	}
	if limit <= 0 || limit > MaxTraceSpans {
		limit = MaxTraceSpans
	}
	sqlText := `SELECT
		Timestamp, TraceId, SpanId, ParentSpanId, TraceState, SpanName, SpanKind, EffectiveKind,
		ServiceName, ResourceAttributes, ScopeName, ScopeVersion, SpanAttributes,
		Duration, StatusCode, StatusMessage, EntityIds,
		DependencyType, DependencySystem, DependencyTarget, DependencyEntityId,
		Events.Name, Events.TimeUnixNano, Events.Attributes,
		Links.TraceId, Links.SpanId, Links.TraceState, Links.Attributes
	FROM otel_traces
	WHERE ProjectId = ? AND TraceId = ?
	ORDER BY Timestamp ASC, SpanId ASC
	LIMIT ?`
	rows, err := s.read.Query(ctx, sqlText, projectID, traceID, limit+1)
	if err != nil {
		return TraceDetailResult{}, err
	}
	defer rows.Close()
	spans := []TraceDetail{}
	truncated := false
	for rows.Next() {
		var sp TraceDetail
		var evNames []string
		var evTimes []uint64
		var evAttrs []map[string]string
		var lkTraces []string
		var lkSpans []string
		var lkStates []string
		var lkAttrs []map[string]string
		if err := rows.Scan(
			&sp.Timestamp, &sp.TraceID, &sp.SpanID, &sp.ParentSpanID, &sp.TraceState, &sp.SpanName,
			&sp.SpanKind, &sp.EffectiveKind, &sp.ServiceName, &sp.ResourceAttributes, &sp.ScopeName,
			&sp.ScopeVersion, &sp.SpanAttributes, &sp.Duration, &sp.StatusCode, &sp.StatusMessage,
			&sp.EntityIDs, &sp.DependencyType, &sp.DependencySystem, &sp.DependencyTarget, &sp.DependencyEntityID,
			&evNames, &evTimes, &evAttrs, &lkTraces, &lkSpans, &lkStates, &lkAttrs,
		); err != nil {
			return TraceDetailResult{}, err
		}
		if len(spans) >= limit {
			truncated = true
			break
		}
		for i := range evNames {
			ev := SpanEvent{Name: evNames[i]}
			if i < len(evTimes) {
				ev.TimeUnixNano = evTimes[i]
			}
			if i < len(evAttrs) {
				ev.Attributes = evAttrs[i]
			}
			sp.Events = append(sp.Events, ev)
		}
		for i := range lkTraces {
			lk := SpanLink{TraceID: lkTraces[i]}
			if i < len(lkSpans) {
				lk.SpanID = lkSpans[i]
			}
			if i < len(lkStates) {
				lk.TraceState = lkStates[i]
			}
			if i < len(lkAttrs) {
				lk.Attributes = lkAttrs[i]
			}
			sp.Links = append(sp.Links, lk)
		}
		if sp.StatusCode == "" {
			sp.StatusCode = "unset"
		}
		spans = append(spans, sp)
	}
	if err := rows.Err(); err != nil {
		return TraceDetailResult{}, err
	}
	var logCount uint64
	_ = s.read.QueryRow(ctx, `SELECT count() FROM otel_logs WHERE ProjectId = ? AND TraceId = ?`, projectID, traceID).Scan(&logCount)
	return TraceDetailResult{TraceID: traceID, Spans: spans, Truncated: truncated, LogCount: logCount}, nil
}
