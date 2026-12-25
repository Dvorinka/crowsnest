package store

import (
	"context"
	"time"
)

type TimeBucket struct {
	Time  time.Time
	Count float64
}

// SightlineErrorBuckets counts error events in fixed-width buckets over the
// incident correlation window. It is scoped to the caller's project.
func (s *Store) SightlineErrorBuckets(ctx context.Context, start, end time.Time, step time.Duration) ([]TimeBucket, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if !end.After(start) || step <= 0 {
		return []TimeBucket{}, nil
	}
	stepSec := int64(step / time.Second)
	if stepSec < 1 {
		stepSec = 1
	}
	rows, err := s.db.Query(ctx, `
		SELECT to_timestamp(floor(extract(epoch FROM received_at) / $4) * $4) AS bucket, count(*)
		FROM error_events
		WHERE project_id = $1 AND received_at >= $2 AND received_at < $3
		GROUP BY bucket ORDER BY bucket LIMIT 512`, projectID, start.UTC(), end.UTC(), stepSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TimeBucket{}
	for rows.Next() {
		var t time.Time
		var count int64
		if err := rows.Scan(&t, &count); err != nil {
			return nil, err
		}
		out = append(out, TimeBucket{Time: t.UTC(), Count: float64(count)})
	}
	return out, rows.Err()
}
