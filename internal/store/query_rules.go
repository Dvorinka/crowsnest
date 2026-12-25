package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type QueryRule struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"projectId"`
	WorkspaceID   string     `json:"-"`
	Name          string     `json:"name"`
	Signal        string     `json:"signal"`
	QueryText     string     `json:"queryText"`
	Condition     string     `json:"condition"`
	Threshold     float64    `json:"threshold"`
	WindowSeconds int        `json:"windowSeconds"`
	ForSeconds    int        `json:"forSeconds"`
	Severity      string     `json:"severity"`
	Enabled       bool       `json:"enabled"`
	ChannelID     *string    `json:"channelId,omitempty"`
	State         string     `json:"state"`
	PendingSince  *time.Time `json:"pendingSince,omitempty"`
	FiringSince   *time.Time `json:"firingSince,omitempty"`
	LastEvalAt    *time.Time `json:"lastEvalAt,omitempty"`
	LastCount     *int64     `json:"lastCount,omitempty"`
	LastError     string     `json:"lastError"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

const queryRuleCols = `id, project_id, workspace_id, name, signal, query_text, condition, threshold,
	window_seconds, for_seconds, severity, enabled, channel_id, state, pending_since, firing_since,
	last_eval_at, last_count, last_error, created_at, updated_at`

func scanQueryRule(row pgx.Row) (QueryRule, error) {
	var r QueryRule
	err := row.Scan(
		&r.ID, &r.ProjectID, &r.WorkspaceID, &r.Name, &r.Signal, &r.QueryText, &r.Condition,
		&r.Threshold, &r.WindowSeconds, &r.ForSeconds, &r.Severity, &r.Enabled, &r.ChannelID,
		&r.State, &r.PendingSince, &r.FiringSince, &r.LastEvalAt, &r.LastCount, &r.LastError,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return QueryRule{}, ErrNotFound
	}
	return r, err
}

func (s *Store) ListQueryRules(ctx context.Context) ([]QueryRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+queryRuleCols+` FROM telemetry_query_rules WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueryRule{}
	for rows.Next() {
		r, err := scanQueryRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListEnabledQueryRules(ctx context.Context) ([]QueryRule, error) {
	rows, err := s.db.Query(ctx, `SELECT `+queryRuleCols+` FROM telemetry_query_rules WHERE enabled = true ORDER BY project_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueryRule{}
	for rows.Next() {
		r, err := scanQueryRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) QueryRuleByID(ctx context.Context, ruleID string) (QueryRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return QueryRule{}, err
	}
	return scanQueryRule(s.db.QueryRow(ctx, `SELECT `+queryRuleCols+` FROM telemetry_query_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID))
}

func (s *Store) CreateQueryRule(ctx context.Context, r QueryRule) (QueryRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return QueryRule{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return QueryRule{}, err
	}
	if r.ID == "" {
		r.ID = id.New("qr")
	}
	if r.WindowSeconds <= 0 {
		r.WindowSeconds = 300
	}
	if r.Severity == "" {
		r.Severity = "warn"
	}
	return scanQueryRule(s.db.QueryRow(ctx, `
		INSERT INTO telemetry_query_rules (id, project_id, workspace_id, name, signal, query_text, condition, threshold, window_seconds, for_seconds, severity, enabled, channel_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING `+queryRuleCols,
		r.ID, projectID, workspaceID, r.Name, r.Signal, r.QueryText, r.Condition, r.Threshold, r.WindowSeconds, r.ForSeconds, r.Severity, r.Enabled, r.ChannelID))
}

func (s *Store) UpdateQueryRule(ctx context.Context, r QueryRule) (QueryRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return QueryRule{}, err
	}
	return scanQueryRule(s.db.QueryRow(ctx, `
		UPDATE telemetry_query_rules
		SET name=$3, signal=$4, query_text=$5, condition=$6, threshold=$7, window_seconds=$8, for_seconds=$9, severity=$10, enabled=$11, channel_id=$12, updated_at=now()
		WHERE id=$1 AND project_id=$2
		RETURNING `+queryRuleCols,
		r.ID, projectID, r.Name, r.Signal, r.QueryText, r.Condition, r.Threshold, r.WindowSeconds, r.ForSeconds, r.Severity, r.Enabled, r.ChannelID))
}

func (s *Store) DeleteQueryRule(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM telemetry_query_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateQueryRuleState(ctx context.Context, ruleID, state string, pendingSince, firingSince *time.Time, evalAt time.Time, lastCount *int64, lastError string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE telemetry_query_rules
		SET state=$3, pending_since=$4, firing_since=$5, last_eval_at=$6, last_count=$7, last_error=$8, updated_at=now()
		WHERE id=$1 AND project_id=$2`,
		ruleID, projectID, state, pendingSince, firingSince, evalAt, lastCount, lastError)
	return err
}

// SQLAuditEntry is one audited SQL console execution stored in events.
type SQLAuditEntry struct {
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"createdAt"`
	Data      json.RawMessage `json:"data"`
}

// ListSQLAudit returns recent telemetry.sql audit rows for the workspace.
func (s *Store) ListSQLAudit(ctx context.Context, limit int) ([]SQLAuditEntry, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, created_at, data FROM events WHERE workspace_id = $1 AND type = 'telemetry.sql' ORDER BY created_at DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SQLAuditEntry{}
	for rows.Next() {
		var e SQLAuditEntry
		if err := rows.Scan(&e.ID, &e.CreatedAt, &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PostgresSizeBytes returns the current database size in bytes for status display.
func (s *Store) PostgresSizeBytes(ctx context.Context) (int64, error) {
	var sz int64
	err := s.db.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&sz)
	return sz, err
}
