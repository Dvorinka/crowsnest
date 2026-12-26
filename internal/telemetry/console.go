package telemetry

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// ConsoleColumn describes one result column from the read-only SQL console.
type ConsoleColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ConsoleResult is the bounded result returned by ExecuteReadOnlySQL.
type ConsoleResult struct {
	Columns                []ConsoleColumn `json:"columns"`
	Rows                   [][]any         `json:"rows"`
	RowCount               int             `json:"rowCount"`
	Truncated              bool            `json:"truncated"`
	ElapsedMS              int64           `json:"elapsedMs"`
	ReadOnlyUserConfigured bool            `json:"readOnlyUserConfigured"`
}

// TableStat reports disk size, row count and configured TTL for one ClickHouse table.
type TableStat struct {
	Table         string `json:"table"`
	Rows          uint64 `json:"rows"`
	BytesOnDisk   uint64 `json:"bytesOnDisk"`
	RetentionDays int    `json:"retentionDays"`
}

// ReadOnlyUserConfigured reports whether a dedicated read-only URL was configured.
func (s *Service) ReadOnlyUserConfigured() bool {
	return s != nil && s.ownRead
}

// CountQuery compiles a crowsnest search query via internal/query and counts
// matching rows for alert evaluation strictly inside projectID.
func (s *Service) CountQuery(ctx context.Context, projectID, signal, input string, start, end time.Time, timeout time.Duration) (int64, error) {
	if !s.Available(ctx) {
		return 0, s.Err()
	}
	schema := LogSchema
	if signal == "traces" {
		schema = TraceSchema
	}
	whereSQL, whereArgs, timeoutSec, err := compileWhereClause(schema, projectID, input, start, end, timeout)
	if err != nil {
		return 0, err
	}
	qctx, cancel := s.readContext(ctx, timeout)
	defer cancel()
	sqlText, args := s.prepareReadSQL("SELECT count() FROM "+schema.Table+" WHERE "+whereSQL+" SETTINGS max_execution_time = ?", append(append([]any(nil), whereArgs...), timeoutSec))
	var count uint64
	if err := s.read.QueryRow(qctx, sqlText, args...).Scan(&count); err != nil {
		return 0, err
	}
	return int64(count), nil
}

// ExecuteReadOnlySQL runs one read-only ClickHouse query.
// Enforcement relies on ClickHouse itself: when CROWSNEST_CLICKHOUSE_READ_URL
// is configured, queries run through that read-only DB user with zero client
// settings overrides; otherwise a dedicated connection enforces readonly=1.
// String checks below are secondary UX guardrails only.
func (s *Service) ExecuteReadOnlySQL(ctx context.Context, rawSQL string, maxRows int, timeout time.Duration) (ConsoleResult, error) {
	if !s.Available(ctx) {
		return ConsoleResult{}, s.Err()
	}
	sqlText := strings.TrimSpace(rawSQL)
	if sqlText == "" {
		return ConsoleResult{}, errors.New("enter a SELECT query")
	}
	sqlText = strings.TrimSuffix(sqlText, ";")
	sqlText = strings.TrimSpace(sqlText)
	if strings.Contains(sqlText, ";") {
		return ConsoleResult{}, errors.New("only a single SQL statement is allowed")
	}
	upper := strings.ToUpper(sqlText)
	if !(strings.HasPrefix(upper, "SELECT ") || strings.HasPrefix(upper, "WITH ") || strings.HasPrefix(upper, "DESCRIBE ") || strings.HasPrefix(upper, "SHOW ")) {
		return ConsoleResult{}, errors.New("only read queries (SELECT, WITH, SHOW, DESCRIBE) are allowed")
	}
	if maxRows <= 0 || maxRows > 1000 {
		maxRows = 200
	}
	if timeout <= 0 || timeout > 15*time.Second {
		timeout = 10 * time.Second
	}
	conn, cleanup, err := s.consoleConn()
	if err != nil {
		return ConsoleResult{}, err
	}
	if cleanup != nil {
		defer cleanup()
	}
	qctx, cancel := s.readContext(ctx, timeout)
	defer cancel()
	started := time.Now()
	rows, err := conn.Query(qctx, sqlText)
	if err != nil {
		return ConsoleResult{}, err
	}
	defer rows.Close()

	colTypes := rows.ColumnTypes()
	cols := make([]ConsoleColumn, len(colTypes))
	for i, ct := range colTypes {
		cols[i] = ConsoleColumn{Name: ct.Name(), Type: ct.DatabaseTypeName()}
	}
	outRows := make([][]any, 0, min(maxRows, 64))
	truncated := false
	for rows.Next() {
		if len(outRows) >= maxRows {
			truncated = true
			break
		}
		vals := make([]any, len(colTypes))
		ptrs := make([]any, len(colTypes))
		for i, ct := range colTypes {
			rt := ct.ScanType()
			if rt == nil {
				var v any
				ptrs[i] = &v
				continue
			}
			v := reflect.New(rt)
			vals[i] = v
			ptrs[i] = v.Interface()
		}
		if err := rows.Scan(ptrs...); err != nil {
			return ConsoleResult{}, err
		}
		row := make([]any, len(colTypes))
		for i, p := range ptrs {
			row[i] = normalizeCell(reflect.ValueOf(p).Elem().Interface())
		}
		outRows = append(outRows, row)
	}
	if err := rows.Err(); err != nil {
		return ConsoleResult{}, err
	}
	return ConsoleResult{
		Columns:                cols,
		Rows:                   outRows,
		RowCount:               len(outRows),
		Truncated:              truncated,
		ElapsedMS:              time.Since(started).Milliseconds(),
		ReadOnlyUserConfigured: s.ownRead,
	}, nil
}

// consoleConn returns the dedicated read-only user connection when configured.
// When only a single URL is configured, it opens a readonly=1 connection so
// ClickHouse itself still refuses writes and SETTINGS overrides.
func (s *Service) consoleConn() (driver.Conn, func(), error) {
	if s.ownRead {
		return s.read, nil, nil
	}
	opts, err := parseConn(s.readURL)
	if err != nil {
		return nil, nil, err
	}
	opts.Settings = clickhouse.Settings{
		"readonly":             1,
		"max_execution_time":   10,
		"max_result_rows":      1000,
		"result_overflow_mode": "break",
	}
	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, nil, fmt.Errorf("open readonly console connection: %w", err)
	}
	return conn, func() { _ = conn.Close() }, nil
}

func normalizeCell(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case []byte:
		return string(x)
	case uint64:
		return x
	case int64:
		return x
	default:
		if v == nil {
			return nil
		}
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Ptr {
			if rv.IsNil() {
				return nil
			}
			return normalizeCell(rv.Elem().Interface())
		}
		return v
	}
}

var tableRetentionDefaults = map[string]int{
	"otel_traces":           14,
	"otel_logs":             14,
	"span_metrics_1m":       90,
	"dependency_metrics_1m": 90,
	"product_events":        180,
	"persons":               365,
	"person_distinct_ids":   365,
	"session_replay_events": 30,
}

// StoreStats reads active table rows and disk bytes from system.parts using
// the writer connection so a restricted read-only console user does not need
// system table access.
func (s *Service) StoreStats(ctx context.Context) ([]TableStat, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	rows, err := s.write.Query(ctx, `
		SELECT table, sum(rows) AS rows, sum(bytes_on_disk) AS bytes
		FROM system.parts
		WHERE database = currentDatabase() AND active = 1
		GROUP BY table
		ORDER BY table`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byTable := map[string]TableStat{}
	for rows.Next() {
		var st TableStat
		if err := rows.Scan(&st.Table, &st.Rows, &st.BytesOnDisk); err != nil {
			return nil, err
		}
		st.RetentionDays = tableRetentionDefaults[st.Table]
		byTable[st.Table] = st
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TableStat, 0, len(tableRetentionDefaults))
	for _, name := range []string{"otel_traces", "otel_logs", "span_metrics_1m", "dependency_metrics_1m", "product_events", "persons", "person_distinct_ids", "session_replay_events"} {
		st, ok := byTable[name]
		if !ok {
			st = TableStat{Table: name, RetentionDays: tableRetentionDefaults[name]}
		}
		out = append(out, st)
	}
	return out, nil
}
