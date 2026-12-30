package telemetry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CopySignals lists the logical telemetry signals copied from PostgreSQL to
// ClickHouse, in dependency order. Persons and identity mappings are copied
// separately so a resume never loses identity links.
var CopySignals = []string{"logs", "traces", "events", "persons", "distinct_ids", "sessions"}

// CopyOptions controls a PostgreSQL -> ClickHouse copy run.
type CopyOptions struct {
	// ProjectID is required. The copy is scoped to one project and fails
	// closed when empty.
	ProjectID string
	// DryRun counts rows without writing to ClickHouse or moving checkpoints.
	DryRun bool
	// BatchSize is the number of rows per source page (1..5000, default 500).
	BatchSize int
	// LimitBatches stops after this many write batches per signal (0 = all).
	// A resumed run continues from the persisted checkpoint.
	LimitBatches int
}

// CopySignalResult reports progress for one logical signal.
type CopySignalResult struct {
	Signal     string    `json:"signal"`
	Rows       int64     `json:"rows"`
	Batches    int       `json:"batches"`
	Remaining  int64     `json:"remaining"`
	CursorTS   time.Time `json:"cursorTs,omitempty"`
	CursorA    string    `json:"cursorA,omitempty"`
	CursorB    string    `json:"cursorB,omitempty"`
	Checkpoint bool      `json:"checkpoint"`
}

// CopyResult is the outcome of one copy or dry-run preview.
type CopyResult struct {
	DryRun     bool               `json:"dryRun"`
	Target     string             `json:"target"`
	ProjectID  string             `json:"projectId"`
	Signals    []CopySignalResult `json:"signals"`
	TotalRows  int64              `json:"totalRows"`
	StartedAt  time.Time          `json:"startedAt"`
	FinishedAt time.Time          `json:"finishedAt"`
}

// PersonRecord is a project-scoped identity profile copied to ClickHouse.
type PersonRecord struct {
	ProjectID   string
	PersonID    string
	Properties  map[string]string
	DistinctIDs []string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

// PersonDistinctRecord is one distinct ID -> person mapping copied to ClickHouse.
type PersonDistinctRecord struct {
	ProjectID   string
	DistinctID  string
	PersonID    string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

type copyCursor struct {
	TS time.Time
	A  string
	B  string
}

type logExportRow struct {
	Record LogRecord
	ID     int64
}

type traceExportRow struct {
	Record TraceRecord
}

type eventExportRow struct {
	Record ProductEvent
}

type sessionExportRow struct {
	Record ReplaySessionSummary
}

type personExportRow struct {
	Record PersonRecord
}

type distinctExportRow struct {
	Record PersonDistinctRecord
}

// copyTarget is the narrow write contract the copier needs. *Service implements
// it; tests use an in-memory fake.
type copyTarget interface {
	InsertLogs(ctx context.Context, rows []LogRecord, token string) error
	InsertTraces(ctx context.Context, rows []TraceRecord, token string) error
	InsertProductEvents(ctx context.Context, events []ProductEvent) error
	UpsertReplaySession(ctx context.Context, rec ReplaySessionSummary) error
	insertCopyPersons(ctx context.Context, persons []PersonRecord, distincts []PersonDistinctRecord) error
}

const (
	copyTargetClickHouse  = "clickhouse"
	defaultCopyBatchSize  = 500
	maxCopyBatchSize      = 5000
	copyCheckpointDefault = "1970-01-01T00:00:00Z"
)

// CopyPostgresToClickHouse copies telemetry rows from the PostgreSQL store to
// the configured ClickHouse service for one project. It is never destructive:
// checkpoints only advance after a successful write, and a rerun resumes from
// the last persisted cursor.
func CopyPostgresToClickHouse(ctx context.Context, pool *pgxpool.Pool, source *PGStore, target *Service, opts CopyOptions) (CopyResult, error) {
	if source == nil || !source.Enabled() {
		return CopyResult{}, ErrDisabled
	}
	if target == nil || !target.Enabled() {
		return CopyResult{}, fmt.Errorf("%w: ClickHouse is not configured", ErrDisabled)
	}
	if !target.Available(ctx) {
		return CopyResult{}, fmt.Errorf("%w: ClickHouse is not reachable", ErrUnavailable)
	}
	if err := source.requireAvailable(ctx); err != nil {
		return CopyResult{}, err
	}
	return copyFromPostgres(ctx, pool, source, target, opts)
}

func copyFromPostgres(ctx context.Context, pool *pgxpool.Pool, source *PGStore, target copyTarget, opts CopyOptions) (CopyResult, error) {
	if pool == nil {
		return CopyResult{}, fmt.Errorf("%w: PostgreSQL pool is required", ErrBadQuery)
	}
	projectID := strings.TrimSpace(opts.ProjectID)
	if projectID == "" {
		return CopyResult{}, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = defaultCopyBatchSize
	}
	if batchSize > maxCopyBatchSize {
		batchSize = maxCopyBatchSize
	}
	if opts.LimitBatches < 0 {
		return CopyResult{}, fmt.Errorf("%w: limitBatches must be non-negative", ErrBadQuery)
	}
	now := time.Now().UTC()
	out := CopyResult{DryRun: opts.DryRun, Target: copyTargetClickHouse, ProjectID: projectID, StartedAt: now, Signals: []CopySignalResult{}}
	for _, signal := range CopySignals {
		cp, rows, batches, err := loadCopyCheckpoint(ctx, pool, copyTargetClickHouse, projectID, signal)
		if err != nil {
			out.FinishedAt = time.Now().UTC()
			return out, err
		}
		res := CopySignalResult{Signal: signal, CursorTS: cp.TS, CursorA: cp.A, CursorB: cp.B}
		if opts.DryRun {
			total, remaining, err := countCopySignal(ctx, source, projectID, signal, cp)
			if err != nil {
				out.FinishedAt = time.Now().UTC()
				return out, err
			}
			res.Rows = total
			res.Remaining = remaining
			out.TotalRows += total
			out.Signals = append(out.Signals, res)
			continue
		}
		startRows, startBatches := rows, batches
		cur := cp
		runBatches := 0
		for {
			if opts.LimitBatches > 0 && runBatches >= opts.LimitBatches {
				break
			}
			batch, next, err := copyOneBatch(ctx, source, target, projectID, signal, cur, batchSize)
			if err != nil {
				_ = saveCopyCheckpointError(ctx, pool, copyTargetClickHouse, projectID, signal, cur, rows, batches, err)
				out.FinishedAt = time.Now().UTC()
				return out, err
			}
			if batch == 0 {
				break
			}
			cur = next
			rows += int64(batch)
			batches++
			runBatches++
			if err := saveCopyCheckpoint(ctx, pool, copyTargetClickHouse, projectID, signal, cur, rows, batches); err != nil {
				out.FinishedAt = time.Now().UTC()
				return out, err
			}
			if batch < batchSize {
				break
			}
		}
		remaining := int64(0)
		if opts.LimitBatches > 0 {
			_, remaining, _ = countCopySignal(ctx, source, projectID, signal, cur)
		}
		res.Rows = rows - startRows
		res.Batches = batches - startBatches
		res.Remaining = remaining
		res.CursorTS = cur.TS
		res.CursorA = cur.A
		res.CursorB = cur.B
		res.Checkpoint = true
		out.TotalRows += res.Rows
		out.Signals = append(out.Signals, res)
	}
	out.FinishedAt = time.Now().UTC()
	return out, nil
}

func copyOneBatch(ctx context.Context, source *PGStore, target copyTarget, projectID, signal string, cur copyCursor, limit int) (int, copyCursor, error) {
	switch signal {
	case "logs":
		rows, err := source.exportCopyLogs(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		out := make([]LogRecord, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Record)
		}
		token := copyInsertToken(projectID, signal, cur)
		if err := target.InsertLogs(ctx, out, token); err != nil {
			return 0, cur, err
		}
		last := rows[len(rows)-1]
		return len(rows), copyCursor{TS: last.Record.Timestamp.UTC(), A: strconv.FormatInt(last.ID, 10)}, nil
	case "traces":
		rows, err := source.exportCopyTraces(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		out := make([]TraceRecord, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Record)
		}
		token := copyInsertToken(projectID, signal, cur)
		if err := target.InsertTraces(ctx, out, token); err != nil {
			return 0, cur, err
		}
		last := rows[len(rows)-1].Record
		return len(rows), copyCursor{TS: last.Timestamp.UTC(), A: last.TraceID, B: last.SpanID}, nil
	case "events":
		rows, err := source.exportCopyEvents(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		out := make([]ProductEvent, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Record)
		}
		if err := target.InsertProductEvents(ctx, out); err != nil {
			return 0, cur, err
		}
		last := rows[len(rows)-1].Record
		return len(rows), copyCursor{TS: last.Timestamp.UTC(), A: last.EventID}, nil
	case "persons":
		rows, err := source.exportCopyPersons(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		persons := make([]PersonRecord, 0, len(rows))
		for _, r := range rows {
			persons = append(persons, r.Record)
		}
		if err := target.insertCopyPersons(ctx, persons, nil); err != nil {
			return 0, cur, err
		}
		last := rows[len(rows)-1].Record
		return len(rows), copyCursor{TS: last.LastSeenAt.UTC(), A: last.PersonID}, nil
	case "distinct_ids":
		rows, err := source.exportCopyDistinctIDs(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		distincts := make([]PersonDistinctRecord, 0, len(rows))
		for _, r := range rows {
			distincts = append(distincts, r.Record)
		}
		if err := target.insertCopyPersons(ctx, nil, distincts); err != nil {
			return 0, cur, err
		}
		last := rows[len(rows)-1].Record
		return len(rows), copyCursor{TS: last.LastSeenAt.UTC(), A: last.DistinctID}, nil
	case "sessions":
		rows, err := source.exportCopySessions(ctx, projectID, cur, limit)
		if err != nil || len(rows) == 0 {
			return 0, cur, err
		}
		for _, r := range rows {
			if err := target.UpsertReplaySession(ctx, r.Record); err != nil {
				return 0, cur, err
			}
		}
		last := rows[len(rows)-1].Record
		return len(rows), copyCursor{TS: last.StartedAt.UTC(), A: last.SessionID}, nil
	default:
		return 0, cur, fmt.Errorf("%w: unknown copy signal %q", ErrBadQuery, signal)
	}
}

func copyInsertToken(projectID, signal string, cur copyCursor) string {
	return fmt.Sprintf("copy:%s:%s:%d:%s:%s", projectID, signal, cur.TS.UTC().UnixNano(), cur.A, cur.B)
}

func countCopySignal(ctx context.Context, source *PGStore, projectID, signal string, cur copyCursor) (int64, int64, error) {
	return source.countCopyRows(ctx, projectID, signal, cur)
}

func loadCopyCheckpoint(ctx context.Context, pool *pgxpool.Pool, target, projectID, signal string) (copyCursor, int64, int, error) {
	cur := copyCursor{}
	var rows int64
	var batches int
	err := pool.QueryRow(ctx, `SELECT cursor_ts, cursor_a, cursor_b, rows_copied, batches
		FROM telemetry_copy_checkpoints WHERE target = $1 AND project_id = $2 AND signal = $3`,
		target, projectID, signal).Scan(&cur.TS, &cur.A, &cur.B, &rows, &batches)
	if errors.Is(err, pgx.ErrNoRows) {
		return cur, 0, 0, nil
	}
	if err != nil {
		return cur, 0, 0, fmt.Errorf("telemetry: load copy checkpoint: %w", err)
	}
	return cur, rows, batches, nil
}

func saveCopyCheckpoint(ctx context.Context, pool *pgxpool.Pool, target, projectID, signal string, cur copyCursor, rows int64, batches int) error {
	_, err := pool.Exec(ctx, `INSERT INTO telemetry_copy_checkpoints
		(target, project_id, signal, cursor_ts, cursor_a, cursor_b, rows_copied, batches, last_error, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'',now())
		ON CONFLICT (target, project_id, signal) DO UPDATE SET
			cursor_ts = EXCLUDED.cursor_ts,
			cursor_a = EXCLUDED.cursor_a,
			cursor_b = EXCLUDED.cursor_b,
			rows_copied = EXCLUDED.rows_copied,
			batches = EXCLUDED.batches,
			last_error = '',
			updated_at = now()`,
		target, projectID, signal, cur.TS.UTC(), cur.A, cur.B, rows, batches)
	if err != nil {
		return fmt.Errorf("telemetry: save copy checkpoint: %w", err)
	}
	return nil
}

func saveCopyCheckpointError(ctx context.Context, pool *pgxpool.Pool, target, projectID, signal string, cur copyCursor, rows int64, batches int, cause error) error {
	msg := ""
	if cause != nil {
		msg = cause.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
	}
	_, err := pool.Exec(ctx, `INSERT INTO telemetry_copy_checkpoints
		(target, project_id, signal, cursor_ts, cursor_a, cursor_b, rows_copied, batches, last_error, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now())
		ON CONFLICT (target, project_id, signal) DO UPDATE SET
			rows_copied = EXCLUDED.rows_copied,
			batches = EXCLUDED.batches,
			last_error = EXCLUDED.last_error,
			updated_at = now()`,
		target, projectID, signal, cur.TS.UTC(), cur.A, cur.B, rows, batches, msg)
	return err
}
