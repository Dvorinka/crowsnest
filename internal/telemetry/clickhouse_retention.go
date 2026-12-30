package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DropBefore removes ClickHouse telemetry rows older than before. Persons and
// distinct-ID identity tables keep their lifetime rows.
func (s *Service) DropBefore(ctx context.Context, before time.Time) (RetentionResult, error) {
	out := RetentionResult{}
	if s == nil || !s.Enabled() {
		return out, ErrDisabled
	}
	if !s.Available(ctx) {
		return out, s.Err()
	}
	cut := before.UTC()
	deleteRows := func(table, column string) (int64, error) {
		var count uint64
		if err := s.write.QueryRow(ctx, `SELECT count() FROM `+table+` WHERE `+column+` < ?`, cut).Scan(&count); err != nil {
			// A missing optional table is treated as empty.
			if strings.Contains(err.Error(), "doesn't exist") {
				return 0, nil
			}
			return 0, fmt.Errorf("telemetry: count %s rows: %w", table, err)
		}
		if err := s.write.Exec(ctx, `ALTER TABLE `+table+` DELETE WHERE `+column+` < ? SETTINGS mutations_sync = 2`, cut); err != nil {
			if strings.Contains(err.Error(), "doesn't exist") {
				return 0, nil
			}
			return 0, fmt.Errorf("telemetry: delete %s rows: %w", table, err)
		}
		return int64(count), nil
	}
	var err error
	if out.Logs, err = deleteRows("otel_logs", "Timestamp"); err != nil {
		return out, err
	}
	if out.Traces, err = deleteRows("otel_traces", "Timestamp"); err != nil {
		return out, err
	}
	if out.Events, err = deleteRows("product_events", "Timestamp"); err != nil {
		return out, err
	}
	if out.Sessions, err = deleteRows("session_replay_events", "EndedAt"); err != nil {
		return out, err
	}
	out.TotalDeleted = out.Logs + out.Traces + out.Events + out.Sessions
	return out, nil
}

// DiskUsage reports ClickHouse table sizes and row counts for telemetry tables.
func (s *Service) DiskUsage(ctx context.Context) (DiskUsage, error) {
	out := DiskUsage{Backend: "clickhouse", Tables: []TableUsage{}}
	if s == nil || !s.Enabled() {
		return out, ErrDisabled
	}
	if !s.Available(ctx) {
		return out, s.Err()
	}
	rows, err := s.read.Query(ctx, `SELECT table, toInt64(sum(rows)), toInt64(sum(bytes_on_disk))
		FROM system.parts
		WHERE database = currentDatabase() AND active
		  AND table IN ('otel_logs', 'otel_traces', 'product_events', 'persons', 'person_distinct_ids', 'session_replay_events')
		GROUP BY table ORDER BY table`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TableUsage
		if err := rows.Scan(&t.Table, &t.Rows, &t.BytesOnDisk); err != nil {
			return out, err
		}
		out.Tables = append(out.Tables, t)
		out.TotalRows += t.Rows
		out.TotalBytes += t.BytesOnDisk
	}
	return out, rows.Err()
}
