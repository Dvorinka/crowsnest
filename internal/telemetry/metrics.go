package telemetry

import (
	"context"
	"fmt"
	"time"
)

// ServiceMetric is one whole-range service RED row from span_metrics_1m.
type ServiceMetric struct {
	ServiceName  string  `json:"serviceName"`
	RequestCount uint64  `json:"requestCount"`
	ErrorCount   uint64  `json:"errorCount"`
	DurationSum  uint64  `json:"durationSum"`
	P50          float64 `json:"p50"`
	P95          float64 `json:"p95"`
	P99          float64 `json:"p99"`
}

// DependencyMetric is one whole-range external dependency RED row from
// dependency_metrics_1m.
type DependencyMetric struct {
	ServiceName      string  `json:"serviceName"`
	DependencyType   string  `json:"dependencyType"`
	DependencySystem string  `json:"dependencySystem"`
	DependencyTarget string  `json:"dependencyTarget"`
	DependencyEntity string  `json:"dependencyEntityId"`
	CallCount        uint64  `json:"callCount"`
	ErrorCount       uint64  `json:"errorCount"`
	DurationSum      uint64  `json:"durationSum"`
	P50              float64 `json:"p50"`
	P95              float64 `json:"p95"`
	P99              float64 `json:"p99"`
}

// ServiceMetrics aggregates span_metrics_1m for services in the selected
// range. Entry spans only are already filtered by the materialized view.
func (s *Service) ServiceMetrics(ctx context.Context, projectID string, start, end time.Time) ([]ServiceMetric, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	rows, err := s.read.Query(ctx, `
		SELECT ServiceName,
			sum(RequestCount) AS RequestCount,
			sum(ErrorCount) AS ErrorCount,
			sum(DurationSum) AS DurationSum,
			quantilesMerge(0.5, 0.95, 0.99)(DurationQuantiles) AS q
		FROM span_metrics_1m
		WHERE ProjectId = ? AND Minute >= ? AND Minute <= ?
		GROUP BY ServiceName
		ORDER BY RequestCount DESC, ServiceName
		LIMIT 500`, projectID, start.Truncate(time.Minute), end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceMetric{}
	for rows.Next() {
		var row ServiceMetric
		var q []float64
		if err := rows.Scan(&row.ServiceName, &row.RequestCount, &row.ErrorCount, &row.DurationSum, &q); err != nil {
			return nil, err
		}
		fillQuantiles(q, &row.P50, &row.P95, &row.P99)
		out = append(out, row)
	}
	return out, rows.Err()
}

// DependencyMetrics aggregates dependency_metrics_1m per calling service and
// dependency entity/target in the selected range.
func (s *Service) DependencyMetrics(ctx context.Context, projectID string, start, end time.Time) ([]DependencyMetric, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	rows, err := s.read.Query(ctx, `
		SELECT ServiceName, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId,
			sum(CallCount) AS CallCount,
			sum(ErrorCount) AS ErrorCount,
			sum(DurationSum) AS DurationSum,
			quantilesMerge(0.5, 0.95, 0.99)(DurationQuantiles) AS q
		FROM dependency_metrics_1m
		WHERE ProjectId = ? AND Minute >= ? AND Minute <= ?
		GROUP BY ServiceName, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId
		ORDER BY CallCount DESC
		LIMIT 2000`, projectID, start.Truncate(time.Minute), end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DependencyMetric{}
	for rows.Next() {
		var row DependencyMetric
		var q []float64
		if err := rows.Scan(&row.ServiceName, &row.DependencyType, &row.DependencySystem, &row.DependencyTarget, &row.DependencyEntity, &row.CallCount, &row.ErrorCount, &row.DurationSum, &q); err != nil {
			return nil, err
		}
		fillQuantiles(q, &row.P50, &row.P95, &row.P99)
		out = append(out, row)
	}
	return out, rows.Err()
}

func fillQuantiles(q []float64, p50, p95, p99 *float64) {
	if len(q) > 0 {
		*p50 = q[0]
	}
	if len(q) > 1 {
		*p95 = q[1]
	}
	if len(q) > 2 {
		*p99 = q[2]
	}
}

// Health summary for status endpoints.
func (s *Service) Summary(ctx context.Context, projectID string, start, end time.Time) (map[string]any, error) {
	services, err := s.ServiceMetrics(ctx, projectID, start, end)
	if err != nil {
		return nil, err
	}
	deps, err := s.DependencyMetrics(ctx, projectID, start, end)
	if err != nil {
		return nil, err
	}
	return map[string]any{"services": services, "dependencies": deps, "range": fmt.Sprintf("%s..%s", start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))}, nil
}
