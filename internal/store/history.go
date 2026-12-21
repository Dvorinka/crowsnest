package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// CheckResultImport is the minimal provenance ledger for an imported sample.
// It deliberately contains no status, message, or response payload.
type CheckResultImport struct {
	Source    string
	SourceID  string
	MonitorID string
}

const checkResultImportColumns = `id, monitor_id, status, latency_ms, error, details, coalesce(probe_region, ''), created_at, coalesce(source, ''), coalesce(source_id, '')`

func scanCheckResult(row interface {
	Scan(dest ...any) error
}) (CheckResult, error) {
	var r CheckResult
	err := row.Scan(&r.ID, &r.MonitorID, &r.Status, &r.LatencyMS, &r.Error, &r.Details, &r.ProbeRegion, &r.CreatedAt, &r.Source, &r.SourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CheckResult{}, ErrNotFound
	}
	return r, err
}

// ListCheckResultImports returns both ledger entries and any provenance-backed
// raw rows. The union also makes manually restored/provenance-backed legacy
// databases safe to re-import without duplicating a sample.
func (s *Store) ListCheckResultImports(ctx context.Context) ([]CheckResultImport, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT source, source_id, monitor_id FROM check_result_imports WHERE project_id = $1
		UNION
		SELECT source, source_id, monitor_id FROM check_results
		WHERE project_id = $1 AND source <> '' AND source_id <> ''`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CheckResultImport{}
	for rows.Next() {
		var item CheckResultImport
		if err := rows.Scan(&item.Source, &item.SourceID, &item.MonitorID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) CheckResultBySourceID(ctx context.Context, source, sourceID string) (CheckResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	return scanCheckResult(s.db.QueryRow(ctx, `SELECT `+checkResultImportColumns+` FROM check_results WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
}

// ImportCheckResult atomically claims a source id, inserts the existing raw
// check-result shape, and applies its daily rollup. A ledger entry remains after
// retention pruning, so a repeat cannot insert the sample or rollup again.
func (s *Store) ImportCheckResult(ctx context.Context, r CheckResult) (CheckResult, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CheckResult{}, false, err
	}
	if r.Source == "" || r.SourceID == "" {
		return CheckResult{}, false, fmt.Errorf("imported check result requires source and source id")
	}
	if r.MonitorID == "" || r.CreatedAt.IsZero() {
		return CheckResult{}, false, fmt.Errorf("imported check result requires monitor and timestamp")
	}
	if len(r.Details) == 0 {
		r.Details = json.RawMessage(`{}`)
	}
	var monitorExists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM monitors WHERE id = $1 AND project_id = $2)`, r.MonitorID, projectID).Scan(&monitorExists); err != nil {
		return CheckResult{}, false, err
	}
	if !monitorExists {
		return CheckResult{}, false, ErrNotFound
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CheckResult{}, false, err
	}
	defer tx.Rollback(ctx)

	var claimed int
	err = tx.QueryRow(ctx, `
		INSERT INTO check_result_imports (source, source_id, monitor_id, project_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (source, source_id) DO NOTHING
		RETURNING 1`, r.Source, r.SourceID, r.MonitorID, projectID).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		existing, queryErr := scanCheckResult(tx.QueryRow(ctx, `SELECT `+checkResultImportColumns+` FROM check_results WHERE source = $1 AND source_id = $2 AND project_id = $3`, r.Source, r.SourceID, projectID))
		if queryErr == nil {
			if err := tx.Commit(ctx); err != nil {
				return CheckResult{}, false, err
			}
			return existing, false, nil
		}
		if !errors.Is(queryErr, ErrNotFound) {
			return CheckResult{}, false, queryErr
		}
		var ledgerProject string
		ledgerErr := tx.QueryRow(ctx, `SELECT project_id FROM check_result_imports WHERE source = $1 AND source_id = $2`, r.Source, r.SourceID).Scan(&ledgerProject)
		if ledgerErr == nil && ledgerProject == projectID {
			// The raw sample was removed by retention; the ledger still wins.
			if err := tx.Commit(ctx); err != nil {
				return CheckResult{}, false, err
			}
			return r, false, nil
		}
		if ledgerErr != nil && !errors.Is(ledgerErr, pgx.ErrNoRows) {
			return CheckResult{}, false, ledgerErr
		}
		// A source id owned by another project is a conflict, never an
		// invitation to return or adopt that project's row.
		return CheckResult{}, false, ErrExists
	}
	if err != nil {
		return CheckResult{}, false, err
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO check_results (monitor_id, status, latency_ms, error, details, probe_region, created_at, source, source_id, project_id)
		SELECT $1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10
		WHERE EXISTS (SELECT 1 FROM monitors WHERE id = $1 AND project_id = $10)
		ON CONFLICT DO NOTHING
		RETURNING id, created_at`,
		r.MonitorID, r.Status, r.LatencyMS, r.Error, string(r.Details), r.ProbeRegion, r.CreatedAt, r.Source, r.SourceID, projectID).
		Scan(&r.ID, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// A provenance-backed row may have been restored without its ledger.
		// Adopt its identity without applying the rollup a second time.
		existing, queryErr := scanCheckResult(tx.QueryRow(ctx, `SELECT `+checkResultImportColumns+` FROM check_results WHERE source = $1 AND source_id = $2 AND project_id = $3`, r.Source, r.SourceID, projectID))
		if errors.Is(queryErr, ErrNotFound) {
			return CheckResult{}, false, ErrExists
		}
		if queryErr != nil {
			return CheckResult{}, false, queryErr
		}
		if _, err := tx.Exec(ctx, `UPDATE check_result_imports SET check_result_id = $3 WHERE source = $1 AND source_id = $2 AND project_id = $4`, r.Source, r.SourceID, existing.ID, projectID); err != nil {
			return CheckResult{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return CheckResult{}, false, err
		}
		return existing, false, nil
	}
	if err != nil {
		return CheckResult{}, false, err
	}
	if err := addCheckRollup(ctx, tx, r, projectID); err != nil {
		return CheckResult{}, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE check_result_imports SET check_result_id = $3 WHERE source = $1 AND source_id = $2 AND project_id = $4`, r.Source, r.SourceID, r.ID, projectID); err != nil {
		return CheckResult{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CheckResult{}, false, err
	}
	return r, true, nil
}
