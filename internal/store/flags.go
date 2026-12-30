package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/flags"
	"github.com/Dvorinka/crowsnest/internal/id"
)

// FeatureFlag is one project-scoped flag definition stored in Postgres.
type FeatureFlag struct {
	ID             string          `json:"id"`
	ProjectID      string          `json:"-"`
	Key            string          `json:"key"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Type           string          `json:"type"`
	Enabled        bool            `json:"enabled"`
	RolloutPercent float64         `json:"rolloutPercent"`
	Variants       json.RawMessage `json:"variants"`
	DefaultVariant string          `json:"defaultVariant"`
	Conditions     json.RawMessage `json:"conditions"`
	Environments   json.RawMessage `json:"environments"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

const featureFlagColumns = `id, project_id, key, name, description, flag_type, enabled, rollout_percent, variants, default_variant, conditions, environments, created_at, updated_at`

func scanFeatureFlag(row pgx.Row) (FeatureFlag, error) {
	var f FeatureFlag
	err := row.Scan(&f.ID, &f.ProjectID, &f.Key, &f.Name, &f.Description, &f.Type, &f.Enabled, &f.RolloutPercent,
		&f.Variants, &f.DefaultVariant, &f.Conditions, &f.Environments, &f.CreatedAt, &f.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return FeatureFlag{}, ErrNotFound
	}
	return f, err
}

func normalizeFlagJSON(f *FeatureFlag) {
	if len(f.Variants) == 0 {
		f.Variants = json.RawMessage(`[]`)
	}
	if len(f.Conditions) == 0 {
		f.Conditions = json.RawMessage(`[]`)
	}
	if len(f.Environments) == 0 {
		f.Environments = json.RawMessage(`{}`)
	}
}

// ListFeatureFlags returns every flag in the resolved project.
func (s *Store) ListFeatureFlags(ctx context.Context) ([]FeatureFlag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+featureFlagColumns+` FROM feature_flags WHERE project_id = $1 ORDER BY key`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeatureFlag{}
	for rows.Next() {
		f, err := scanFeatureFlag(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FeatureFlagByKey returns one flag in the resolved project.
func (s *Store) FeatureFlagByKey(ctx context.Context, key string) (FeatureFlag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return FeatureFlag{}, err
	}
	return scanFeatureFlag(s.db.QueryRow(ctx, `SELECT `+featureFlagColumns+` FROM feature_flags WHERE project_id = $1 AND key = $2`, projectID, key))
}

// FeatureFlagByID returns one flag by id in the resolved project.
func (s *Store) FeatureFlagByID(ctx context.Context, flagID string) (FeatureFlag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return FeatureFlag{}, err
	}
	return scanFeatureFlag(s.db.QueryRow(ctx, `SELECT `+featureFlagColumns+` FROM feature_flags WHERE project_id = $1 AND id = $2`, projectID, flagID))
}

// CreateFeatureFlag inserts one flag. A duplicate key in the project is ErrExists.
func (s *Store) CreateFeatureFlag(ctx context.Context, f FeatureFlag) (FeatureFlag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return FeatureFlag{}, err
	}
	f.ProjectID = projectID
	if f.ID == "" {
		f.ID = id.New("flg")
	}
	normalizeFlagJSON(&f)
	created, err := scanFeatureFlag(s.db.QueryRow(ctx, `
		INSERT INTO feature_flags (id, project_id, key, name, description, flag_type, enabled, rollout_percent, variants, default_variant, conditions, environments)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11::jsonb, $12::jsonb)
		RETURNING `+featureFlagColumns,
		f.ID, projectID, f.Key, f.Name, f.Description, f.Type, f.Enabled, f.RolloutPercent,
		string(f.Variants), f.DefaultVariant, string(f.Conditions), string(f.Environments)))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return FeatureFlag{}, ErrExists
	}
	return created, err
}

// UpdateFeatureFlag saves the editable fields of one flag.
func (s *Store) UpdateFeatureFlag(ctx context.Context, f FeatureFlag) (FeatureFlag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return FeatureFlag{}, err
	}
	normalizeFlagJSON(&f)
	updated, err := scanFeatureFlag(s.db.QueryRow(ctx, `
		UPDATE feature_flags SET name = $3, description = $4, flag_type = $5, enabled = $6,
			rollout_percent = $7, variants = $8::jsonb, default_variant = $9, conditions = $10::jsonb,
			environments = $11::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+featureFlagColumns,
		f.ID, projectID, f.Name, f.Description, f.Type, f.Enabled, f.RolloutPercent,
		string(f.Variants), f.DefaultVariant, string(f.Conditions), string(f.Environments)))
	return updated, err
}

// DeleteFeatureFlag removes one flag and its exposures.
func (s *Store) DeleteFeatureFlag(ctx context.Context, flagID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM feature_flags WHERE id = $1 AND project_id = $2`, flagID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordFlagExposure stores the first exposure for one distinct id and flag.
// Repeated evaluations are ignored so experiments count unique people.
func (s *Store) RecordFlagExposure(ctx context.Context, flagKey, variant, distinctID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if distinctID == "" || flagKey == "" {
		return nil
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO flag_exposures (project_id, flag_key, variant, distinct_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id, flag_key, distinct_id) DO NOTHING`,
		projectID, flagKey, variant, distinctID)
	return err
}

// Experiment is one experiment tied to a flag and a goal product event.
type Experiment struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"-"`
	Name      string    `json:"name"`
	FlagKey   string    `json:"flagKey"`
	GoalEvent string    `json:"goalEvent"`
	MinSample int       `json:"minSample"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

const experimentColumns = `id, project_id, name, flag_key, goal_event, min_sample, created_at, updated_at`

func scanExperiment(row pgx.Row) (Experiment, error) {
	var e Experiment
	err := row.Scan(&e.ID, &e.ProjectID, &e.Name, &e.FlagKey, &e.GoalEvent, &e.MinSample, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Experiment{}, ErrNotFound
	}
	return e, err
}

// ListExperiments returns experiments in the resolved project.
func (s *Store) ListExperiments(ctx context.Context) ([]Experiment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+experimentColumns+` FROM experiments WHERE project_id = $1 ORDER BY created_at DESC, id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Experiment{}
	for rows.Next() {
		e, err := scanExperiment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ExperimentByID returns one experiment in the resolved project.
func (s *Store) ExperimentByID(ctx context.Context, experimentID string) (Experiment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Experiment{}, err
	}
	return scanExperiment(s.db.QueryRow(ctx, `SELECT `+experimentColumns+` FROM experiments WHERE project_id = $1 AND id = $2`, projectID, experimentID))
}

// CreateExperiment inserts one experiment.
func (s *Store) CreateExperiment(ctx context.Context, e Experiment) (Experiment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Experiment{}, err
	}
	if e.ID == "" {
		e.ID = id.New("exp")
	}
	return scanExperiment(s.db.QueryRow(ctx, `
		INSERT INTO experiments (id, project_id, name, flag_key, goal_event, min_sample)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+experimentColumns,
		e.ID, projectID, e.Name, e.FlagKey, e.GoalEvent, e.MinSample))
}

// UpdateExperiment updates an experiment.
func (s *Store) UpdateExperiment(ctx context.Context, e Experiment) (Experiment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Experiment{}, err
	}
	return scanExperiment(s.db.QueryRow(ctx, `
		UPDATE experiments SET name = $3, flag_key = $4, goal_event = $5, min_sample = $6, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+experimentColumns,
		e.ID, projectID, e.Name, e.FlagKey, e.GoalEvent, e.MinSample))
}

// DeleteExperiment removes one experiment.
func (s *Store) DeleteExperiment(ctx context.Context, experimentID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM experiments WHERE id = $1 AND project_id = $2`, experimentID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ExperimentExposureCounts counts unique exposures and post-exposure goal
// conversions per variant for one flag.
func (s *Store) ExperimentExposureCounts(ctx context.Context, flagKey, goalEvent string) ([]flags.VariantCounts, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		WITH exposed AS (
			SELECT distinct_id, variant, min(ts) AS first_ts
			FROM flag_exposures
			WHERE project_id = $1 AND flag_key = $2
			GROUP BY distinct_id, variant
		)
		SELECT e.variant,
			count(DISTINCT e.distinct_id) AS exposures,
			count(DISTINCT CASE WHEN EXISTS (
				SELECT 1 FROM app_events a
				WHERE a.project_id = $1 AND a.name = $3 AND a.distinct_id = e.distinct_id AND a.ts >= e.first_ts
			) THEN e.distinct_id END) AS conversions
		FROM exposed e
		GROUP BY e.variant
		ORDER BY e.variant`, projectID, flagKey, goalEvent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []flags.VariantCounts{}
	for rows.Next() {
		var row flags.VariantCounts
		if err := rows.Scan(&row.Key, &row.Exposures, &row.Conversions); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
