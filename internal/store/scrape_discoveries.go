package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type ScrapeDiscovery struct {
	ID              string            `json:"id"`
	ProjectID       string            `json:"projectId"`
	WorkspaceID     string            `json:"-"`
	Name            string            `json:"name"`
	Kind            string            `json:"kind"`
	Job             string            `json:"job"`
	Config          json.RawMessage   `json:"config"`
	IntervalSeconds int               `json:"intervalSeconds"`
	TimeoutSeconds  int               `json:"timeoutSeconds"`
	Labels          map[string]string `json:"labels"`
	Relabel         json.RawMessage   `json:"relabel"`
	Enabled         bool              `json:"enabled"`
	LastRefreshAt   *time.Time        `json:"lastRefreshAt,omitempty"`
	LastError       string            `json:"lastError"`
	LastTargets     int               `json:"lastTargets"`
	CreatedAt       time.Time         `json:"createdAt"`
	UpdatedAt       time.Time         `json:"updatedAt"`
}

func scanScrapeDiscovery(row pgx.Row, withWorkspace bool) (ScrapeDiscovery, error) {
	var d ScrapeDiscovery
	var rawLabels, rawConfig, rawRelabel []byte
	var err error
	if withWorkspace {
		err = row.Scan(
			&d.ID, &d.ProjectID, &d.WorkspaceID, &d.Name, &d.Kind, &d.Job, &rawConfig,
			&d.IntervalSeconds, &d.TimeoutSeconds, &rawLabels, &rawRelabel, &d.Enabled,
			&d.LastRefreshAt, &d.LastError, &d.LastTargets, &d.CreatedAt, &d.UpdatedAt,
		)
	} else {
		err = row.Scan(
			&d.ID, &d.ProjectID, &d.Name, &d.Kind, &d.Job, &rawConfig,
			&d.IntervalSeconds, &d.TimeoutSeconds, &rawLabels, &rawRelabel, &d.Enabled,
			&d.LastRefreshAt, &d.LastError, &d.LastTargets, &d.CreatedAt, &d.UpdatedAt,
		)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ScrapeDiscovery{}, ErrNotFound
	}
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return ScrapeDiscovery{}, ErrExists
		}
		return ScrapeDiscovery{}, err
	}
	if len(rawConfig) == 0 {
		rawConfig = []byte(`{}`)
	}
	if len(rawRelabel) == 0 {
		rawRelabel = []byte(`[]`)
	}
	d.Config = json.RawMessage(rawConfig)
	d.Relabel = json.RawMessage(rawRelabel)
	d.Labels = map[string]string{}
	if len(rawLabels) > 0 {
		_ = json.Unmarshal(rawLabels, &d.Labels)
		if d.Labels == nil {
			d.Labels = map[string]string{}
		}
	}
	return d, nil
}

const scrapeDiscoveryCols = `id, project_id, name, kind, job, config, interval_seconds, timeout_seconds, labels, relabel, enabled, last_refresh_at, last_error, last_targets, created_at, updated_at`

func (s *Store) ListScrapeDiscoveries(ctx context.Context) ([]ScrapeDiscovery, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+scrapeDiscoveryCols+` FROM scrape_discoveries WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScrapeDiscovery{}
	for rows.Next() {
		d, err := scanScrapeDiscovery(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) ScrapeDiscoveryByID(ctx context.Context, discoveryID string) (ScrapeDiscovery, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeDiscovery{}, err
	}
	return scanScrapeDiscovery(s.db.QueryRow(ctx, `SELECT `+scrapeDiscoveryCols+` FROM scrape_discoveries WHERE id = $1 AND project_id = $2`, discoveryID, projectID), false)
}

func (s *Store) CreateScrapeDiscovery(ctx context.Context, d ScrapeDiscovery) (ScrapeDiscovery, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeDiscovery{}, err
	}
	if d.IntervalSeconds == 0 {
		d.IntervalSeconds = 30
	}
	if d.TimeoutSeconds == 0 {
		d.TimeoutSeconds = 10
	}
	rawConfig := d.Config
	if len(rawConfig) == 0 {
		rawConfig = json.RawMessage(`{}`)
	}
	rawRelabel := d.Relabel
	if len(rawRelabel) == 0 {
		rawRelabel = json.RawMessage(`[]`)
	}
	if d.Labels == nil {
		d.Labels = map[string]string{}
	}
	rawLabels, err := json.Marshal(d.Labels)
	if err != nil {
		return ScrapeDiscovery{}, err
	}
	d.ID = id.New("scd")
	d.ProjectID = projectID
	err = s.db.QueryRow(ctx, `
		INSERT INTO scrape_discoveries (id, project_id, name, kind, job, config, interval_seconds, timeout_seconds, labels, relabel, enabled)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9::jsonb, $10::jsonb, $11)
		RETURNING created_at, updated_at, last_error, last_targets`,
		d.ID, d.ProjectID, d.Name, d.Kind, d.Job, string(rawConfig), d.IntervalSeconds, d.TimeoutSeconds, string(rawLabels), string(rawRelabel), d.Enabled).
		Scan(&d.CreatedAt, &d.UpdatedAt, &d.LastError, &d.LastTargets)
	d.Config = rawConfig
	d.Relabel = rawRelabel
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return ScrapeDiscovery{}, ErrExists
		}
		return ScrapeDiscovery{}, err
	}
	return d, nil
}

type ScrapeDiscoveryPatch struct {
	Name            *string
	Kind            *string
	Job             *string
	Config          json.RawMessage
	HasConfig       bool
	IntervalSeconds *int
	TimeoutSeconds  *int
	Labels          map[string]string
	HasLabels       bool
	Relabel         json.RawMessage
	HasRelabel      bool
	Enabled         *bool
}

func (s *Store) UpdateScrapeDiscovery(ctx context.Context, discoveryID string, p ScrapeDiscoveryPatch) (ScrapeDiscovery, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeDiscovery{}, err
	}
	var rawConfig, rawRelabel, rawLabels *string
	if p.HasConfig {
		v := string(p.Config)
		if v == "" {
			v = `{}`
		}
		rawConfig = &v
	}
	if p.HasRelabel {
		v := string(p.Relabel)
		if v == "" {
			v = `[]`
		}
		rawRelabel = &v
	}
	if p.HasLabels {
		m := p.Labels
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return ScrapeDiscovery{}, err
		}
		v := string(b)
		rawLabels = &v
	}
	return scanScrapeDiscovery(s.db.QueryRow(ctx, `
		UPDATE scrape_discoveries
		SET name = COALESCE($3, name),
			kind = COALESCE($4, kind),
			job = COALESCE($5, job),
			config = COALESCE($6::jsonb, config),
			interval_seconds = COALESCE($7, interval_seconds),
			timeout_seconds = COALESCE($8, timeout_seconds),
			labels = COALESCE($9::jsonb, labels),
			relabel = COALESCE($10::jsonb, relabel),
			enabled = COALESCE($11, enabled),
			updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+scrapeDiscoveryCols,
		discoveryID, projectID, p.Name, p.Kind, p.Job, rawConfig, p.IntervalSeconds, p.TimeoutSeconds, rawLabels, rawRelabel, p.Enabled), false)
}

func (s *Store) DeleteScrapeDiscovery(ctx context.Context, discoveryID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM scrape_discoveries WHERE id = $1 AND project_id = $2`, discoveryID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListDueScrapeDiscoveries(ctx context.Context, now time.Time) ([]ScrapeDiscovery, error) {
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.project_id, p.workspace_id, d.name, d.kind, d.job, d.config,
			d.interval_seconds, d.timeout_seconds, d.labels, d.relabel, d.enabled,
			d.last_refresh_at, d.last_error, d.last_targets, d.created_at, d.updated_at
		FROM scrape_discoveries d
		JOIN project p ON p.id = d.project_id
		JOIN project_module pm ON pm.project_id = d.project_id AND pm.module = 'metrics' AND pm.enabled = true
		WHERE d.enabled = true
			AND (d.last_refresh_at IS NULL OR d.last_refresh_at + make_interval(secs => d.interval_seconds) <= $1)
		ORDER BY d.last_refresh_at NULLS FIRST, d.id
		LIMIT 100`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScrapeDiscovery{}
	for rows.Next() {
		d, err := scanScrapeDiscovery(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) RecordScrapeDiscoveryOutcome(ctx context.Context, discoveryID, errMsg string, targets int, at time.Time) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE scrape_discoveries
		SET last_refresh_at = $3, last_error = $4, last_targets = $5, updated_at = now()
		WHERE id = $1 AND project_id = $2`, discoveryID, projectID, at.UTC(), errMsg, targets)
	return err
}

// DiscoveredScrapeTarget is one resolved target generated by a discovery
// config. Key is stable per discovery (normally the final URL) so refreshes
// update existing rows and remove targets that disappeared.
type DiscoveredScrapeTarget struct {
	Key             string
	Name            string
	Job             string
	URL             string
	IntervalSeconds int
	TimeoutSeconds  int
	Labels          map[string]string
}

// ReplaceDiscoveredScrapeTargets reconciles generated scrape targets for one
// discovery in a transaction. Existing keys keep their IDs and scrape history;
// keys no longer present are removed so targets disappear live.
func (s *Store) ReplaceDiscoveredScrapeTargets(ctx context.Context, discoveryID string, targets []DiscoveredScrapeTarget) (int, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM scrape_discoveries WHERE id = $1 AND project_id = $2`, discoveryID, projectID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	keys := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.Key == "" || t.URL == "" || t.Job == "" || t.Name == "" {
			return 0, ErrInvalid
		}
		if t.IntervalSeconds <= 0 {
			t.IntervalSeconds = 30
		}
		if t.TimeoutSeconds <= 0 {
			t.TimeoutSeconds = 10
		}
		labels := t.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		rawLabels, err := json.Marshal(labels)
		if err != nil {
			return 0, err
		}
		keys = append(keys, t.Key)
		if _, err := tx.Exec(ctx, `
			INSERT INTO scrape_targets (id, project_id, name, job, url, interval_seconds, timeout_seconds, labels, enabled, discovery_id, discovery_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, true, $9, $10)
			ON CONFLICT (discovery_id, discovery_key) WHERE discovery_id IS NOT NULL DO UPDATE SET
				name = EXCLUDED.name,
				job = EXCLUDED.job,
				url = EXCLUDED.url,
				interval_seconds = EXCLUDED.interval_seconds,
				timeout_seconds = EXCLUDED.timeout_seconds,
				labels = EXCLUDED.labels,
				enabled = true,
				updated_at = now()`,
			id.New("scr"), projectID, t.Name, t.Job, t.URL, t.IntervalSeconds, t.TimeoutSeconds, string(rawLabels), discoveryID, t.Key); err != nil {
			return 0, err
		}
	}
	if len(keys) == 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM scrape_targets WHERE discovery_id = $1 AND project_id = $2`, discoveryID, projectID); err != nil {
			return 0, err
		}
	} else if _, err := tx.Exec(ctx, `DELETE FROM scrape_targets WHERE discovery_id = $1 AND project_id = $2 AND NOT (discovery_key = ANY($3))`, discoveryID, projectID, keys); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(targets), nil
}
