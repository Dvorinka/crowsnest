package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// TimeCount is one bounded time bucket used by Sightline baselines and
// timeline charts.
type TimeCount struct {
	Time  time.Time
	Count uint64
}

// BucketCounts returns error log lines (signal "logs_error") or error spans
// (signal "traces_error") grouped into fixed buckets within [start, end).
// The query is project-scoped, bounded by a row limit and executed through the
// configured read-only ClickHouse connection.
func (s *Service) BucketCounts(ctx context.Context, projectID, signal string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error) {
	if !s.Enabled() || s.read == nil {
		return nil, ErrDisabled
	}
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	if projectID == "" {
		return nil, errors.New("telemetry: project id is required")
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
	var sqlText string
	switch signal {
	case "logs_error":
		sqlText = `SELECT intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bucket, count()
			FROM otel_logs
			WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp < ? AND lower(SeverityText) LIKE '%err%'
			GROUP BY bucket ORDER BY bucket LIMIT 2048 SETTINGS max_execution_time = ?`
	case "traces_error":
		sqlText = `SELECT intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bucket, count()
			FROM otel_traces
			WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp < ? AND StatusCode = 'error'
			GROUP BY bucket ORDER BY bucket LIMIT 2048 SETTINGS max_execution_time = ?`
	case "logs":
		sqlText = `SELECT intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bucket, count()
			FROM otel_logs
			WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp < ?
			GROUP BY bucket ORDER BY bucket LIMIT 2048 SETTINGS max_execution_time = ?`
	case "traces":
		sqlText = `SELECT intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bucket, count()
			FROM otel_traces
			WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp < ?
			GROUP BY bucket ORDER BY bucket LIMIT 2048 SETTINGS max_execution_time = ?`
	default:
		return nil, fmt.Errorf("telemetry: unsupported bucket signal %q", signal)
	}
	timeoutSec := int64(timeout / time.Second)
	if timeoutSec < 1 {
		timeoutSec = 1
	}
	args := []any{start.Unix(), stepSec, projectID, start, end, timeoutSec}
	prepared, metaArgs := s.prepareReadSQL(sqlText, args)
	qctx, cancel := s.readContext(ctx, timeout)
	defer cancel()
	rows, err := s.read.Query(qctx, prepared, metaArgs...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: bucket counts: %w", err)
	}
	defer rows.Close()
	out := []TimeCount{}
	for rows.Next() {
		var bucket int64
		var count uint64
		if err := rows.Scan(&bucket, &count); err != nil {
			return nil, fmt.Errorf("telemetry: scan bucket: %w", err)
		}
		out = append(out, TimeCount{Time: start.UTC().Add(time.Duration(bucket) * step), Count: count})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: bucket rows: %w", err)
	}
	return out, nil
}
