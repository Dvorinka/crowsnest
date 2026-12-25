package telemetry

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const LogHistBins = 60

// LogBucket counts log records by level for one histogram bin.
type LogBucket struct {
	Time  time.Time `json:"time"`
	Error uint64    `json:"error"`
	Warn  uint64    `json:"warn"`
	Info  uint64    `json:"info"`
	Debug uint64    `json:"debug"`
}

// FacetCount is one facet value and its count.
type FacetCount struct {
	Value string `json:"value"`
	Count uint64 `json:"count"`
}

// LogQueryResult is the payload of GET /api/v1/logs.
type LogQueryResult struct {
	Logs      []LogRecord             `json:"logs"`
	Histogram []LogBucket             `json:"histogram"`
	Facets    map[string][]FacetCount `json:"facets"`
	Total     uint64                  `json:"total"`
	Range     map[string]any          `json:"range"`
}

// QueryLogs searches otel_logs with internal/query and computes stacked level
// histogram bins and facets scoped strictly to projectID.
func (s *Service) QueryLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) (LogQueryResult, error) {
	if !s.Available(ctx) {
		return LogQueryResult{}, s.Err()
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	whereSQL, whereArgs, timeoutSec, err := compileWhereClause(LogSchema, projectID, input, start, end, timeout)
	if err != nil {
		return LogQueryResult{}, err
	}

	qctx, cancel := s.readContext(ctx, timeout)
	defer cancel()

	var total uint64
	countSQL, countArgs := s.prepareReadSQL(`SELECT count() FROM otel_logs WHERE `+whereSQL+` SETTINGS max_execution_time = ?`, append(append([]any(nil), whereArgs...), timeoutSec))
	if err := s.read.QueryRow(qctx, countSQL, countArgs...).Scan(&total); err != nil {
		return LogQueryResult{}, err
	}

	// Build 60-bin stacked level histogram.
	windowSec := end.Sub(start).Seconds()
	if windowSec < 60 {
		windowSec = 60
	}
	stepSec := windowSec / LogHistBins
	if stepSec < 1 {
		stepSec = 1
	}
	histArgsRaw := make([]any, 0, len(whereArgs)+3)
	histArgsRaw = append(histArgsRaw, start.Unix(), int64(stepSec))
	histArgsRaw = append(histArgsRaw, whereArgs...)
	histArgsRaw = append(histArgsRaw, timeoutSec)
	bins := make([]LogBucket, LogHistBins)
	for i := range bins {
		bins[i].Time = start.Add(time.Duration(float64(i)*stepSec) * time.Second).UTC()
	}
	histSQL, histArgs := s.prepareReadSQL(`SELECT
		intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bin,
		lower(SeverityText) AS lvl,
		count()
	FROM otel_logs
	WHERE `+whereSQL+`
	GROUP BY bin, lvl
	ORDER BY bin SETTINGS max_execution_time = ?`, histArgsRaw)
	hRows, err := s.read.Query(qctx, histSQL, histArgs...)
	if err != nil {
		return LogQueryResult{}, err
	}
	for hRows.Next() {
		var bin int64
		var lvl string
		var cnt uint64
		if err := hRows.Scan(&bin, &lvl, &cnt); err != nil {
			hRows.Close()
			return LogQueryResult{}, err
		}
		if bin < 0 {
			bin = 0
		}
		if bin >= LogHistBins {
			bin = LogHistBins - 1
		}
		switch {
		case strings.Contains(lvl, "err") || strings.Contains(lvl, "fatal") || strings.Contains(lvl, "crit"):
			bins[bin].Error += cnt
		case strings.Contains(lvl, "warn"):
			bins[bin].Warn += cnt
		case strings.Contains(lvl, "debug") || strings.Contains(lvl, "trace"):
			bins[bin].Debug += cnt
		default:
			bins[bin].Info += cnt
		}
	}
	hRows.Close()

	facets := map[string][]FacetCount{}
	facetSpecs := []struct {
		key  string
		expr string
	}{
		{"level", "if(SeverityText = '', 'INFO', upper(SeverityText))"},
		{"service", "ServiceName"},
		{"host", "ResourceAttributes['host.name']"},
		{"container", "ResourceAttributes['container.name']"},
		{"environment", "ResourceAttributes['deployment.environment']"},
	}
	for _, fs := range facetSpecs {
		fSQL, fArgs := s.prepareReadSQL(`SELECT `+fs.expr+` AS val, count() AS cnt
		FROM otel_logs
		WHERE `+whereSQL+` AND `+fs.expr+` != ''
		GROUP BY val
		ORDER BY cnt DESC, val ASC
		LIMIT 20 SETTINGS max_execution_time = ?`, append(append([]any(nil), whereArgs...), timeoutSec))
		fRows, err := s.read.Query(qctx, fSQL, fArgs...)
		if err != nil {
			return LogQueryResult{}, err
		}
		var list []FacetCount
		for fRows.Next() {
			var fc FacetCount
			if err := fRows.Scan(&fc.Value, &fc.Count); err != nil {
				fRows.Close()
				return LogQueryResult{}, err
			}
			list = append(list, fc)
		}
		fRows.Close()
		if list == nil {
			list = []FacetCount{}
		}
		facets[fs.key] = list
	}

	listSQL := `SELECT Timestamp, TraceId, SpanId, TraceFlags, SeverityText, SeverityNumber, ServiceName, Body,
		ResourceSchemaUrl, ResourceAttributes, ScopeSchemaUrl, ScopeName, ScopeVersion, ScopeAttributes,
		LogAttributes, ProjectId, WorkspaceId, EntityIds, IngestDedupeToken
	FROM otel_logs
	WHERE ` + whereSQL + `
	ORDER BY Timestamp DESC
	LIMIT ? SETTINGS max_execution_time = ?`
	listArgs := make([]any, 0, len(whereArgs)+2)
	listArgs = append(listArgs, whereArgs...)
	listArgs = append(listArgs, limit, timeoutSec)
	listSQL, listArgs = s.prepareReadSQL(listSQL, listArgs)
	var rows []LogRow
	if err := s.read.Select(qctx, &rows, listSQL, listArgs...); err != nil {
		return LogQueryResult{}, err
	}
	logs := make([]LogRecord, 0, len(rows))
	for _, r := range rows {
		logs = append(logs, LogRecord{
			Timestamp: r.Timestamp, TraceID: r.TraceID, SpanID: r.SpanID, TraceFlags: r.TraceFlags,
			SeverityText: r.SeverityText, SeverityNumber: r.SeverityNumber, ServiceName: r.ServiceName,
			Body: r.Body, ResourceSchemaURL: r.ResourceSchemaURL, ResourceAttributes: r.ResourceAttributes,
			ScopeSchemaURL: r.ScopeSchemaURL, ScopeName: r.ScopeName, ScopeVersion: r.ScopeVersion,
			ScopeAttributes: r.ScopeAttributes, LogAttributes: r.Attributes, ProjectID: r.ProjectID,
			WorkspaceID: r.WorkspaceID, EntityIDs: r.EntityIDs, IngestDedupeToken: r.IngestDedupeToken,
		})
	}
	return LogQueryResult{
		Logs: logs, Histogram: bins, Facets: facets, Total: total,
		Range: map[string]any{"from": start.UTC().Format(time.RFC3339), "to": end.UTC().Format(time.RFC3339)},
	}, nil
}

// LogTailSub is one bounded live-tail subscription. Slow consumers drop
// excess records instead of blocking publishers or growing memory.
type LogTailSub struct {
	C       <-chan LogRecord
	dropped atomic.Uint64
	cancel  func()
}

// Dropped returns how many log lines were dropped because the client was slow.
func (sub *LogTailSub) Dropped() uint64 {
	return sub.dropped.Load()
}

// Close unsubscribes and releases the channel registration.
func (sub *LogTailSub) Close() {
	if sub.cancel != nil {
		sub.cancel()
	}
}

type tailEntry struct {
	ch      chan LogRecord
	dropped *atomic.Uint64
	closed  atomic.Bool
}

// LogTailHub is an in-process per-project fan-out with strictly bounded queues.
type LogTailHub struct {
	mu      sync.RWMutex
	bufSize int
	subs    map[string]map[*tailEntry]struct{}
}

// NewLogTailHub creates a hub with bounded per-subscriber buffer capacity.
func NewLogTailHub(bufSize int) *LogTailHub {
	if bufSize <= 0 || bufSize > 1024 {
		bufSize = 128
	}
	return &LogTailHub{bufSize: bufSize, subs: map[string]map[*tailEntry]struct{}{}}
}

// Subscribe registers a bounded subscriber for projectID.
func (h *LogTailHub) Subscribe(projectID string) *LogTailSub {
	ch := make(chan LogRecord, h.bufSize)
	sub := &LogTailSub{C: ch}
	entry := &tailEntry{ch: ch, dropped: &sub.dropped}
	h.mu.Lock()
	if h.subs[projectID] == nil {
		h.subs[projectID] = map[*tailEntry]struct{}{}
	}
	h.subs[projectID][entry] = struct{}{}
	h.mu.Unlock()
	sub.cancel = func() {
		if !entry.closed.CompareAndSwap(false, true) {
			return
		}
		h.mu.Lock()
		if group := h.subs[projectID]; group != nil {
			delete(group, entry)
			if len(group) == 0 {
				delete(h.subs, projectID)
			}
		}
		h.mu.Unlock()
	}
	return sub
}

// Publish broadcasts accepted log lines without ever blocking.
func (h *LogTailHub) Publish(projectID string, logs []LogRecord) {
	if h == nil || len(logs) == 0 {
		return
	}
	h.mu.RLock()
	group := h.subs[projectID]
	if len(group) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*tailEntry, 0, len(group))
	for e := range group {
		targets = append(targets, e)
	}
	h.mu.RUnlock()
	for _, e := range targets {
		if e.closed.Load() {
			continue
		}
		for i := range logs {
			select {
			case e.ch <- logs[i]:
			default:
				e.dropped.Add(1)
			}
		}
	}
}
