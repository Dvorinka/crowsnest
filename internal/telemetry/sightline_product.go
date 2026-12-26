package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ProductBucketCounts counts product events (optionally one exact event name)
// grouped into fixed buckets for the Sightline product layer and baselines.
func (s *Service) ProductBucketCounts(ctx context.Context, projectID, event string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error) {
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
	timeoutSec := int64(timeout / time.Second)
	if timeoutSec < 1 {
		timeoutSec = 1
	}
	qctx, cancel := s.readContext(ctx, timeout)
	defer cancel()
	prepared, args := s.prepareReadSQL(`SELECT intDiv(toUnixTimestamp(Timestamp) - ?, ?) AS bucket, count()
		FROM product_events
		WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp < ? AND (? = '' OR Event = ?)
		GROUP BY bucket ORDER BY bucket LIMIT 2048 SETTINGS max_execution_time = ?`,
		[]any{start.Unix(), stepSec, projectID, start, end, event, event, timeoutSec})
	rows, err := s.read.Query(qctx, prepared, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: product bucket counts: %w", err)
	}
	defer rows.Close()
	out := []TimeCount{}
	for rows.Next() {
		var bucket int64
		var count uint64
		if err := rows.Scan(&bucket, &count); err != nil {
			return nil, fmt.Errorf("telemetry: scan product bucket: %w", err)
		}
		out = append(out, TimeCount{Time: start.UTC().Add(time.Duration(bucket) * step), Count: count})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: product bucket rows: %w", err)
	}
	return out, nil
}
