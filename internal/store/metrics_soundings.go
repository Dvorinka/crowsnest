package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type ScrapeTarget struct {
	ID              string            `json:"id"`
	ProjectID       string            `json:"projectId"`
	WorkspaceID     string            `json:"-"`
	Name            string            `json:"name"`
	Job             string            `json:"job"`
	URL             string            `json:"url"`
	IntervalSeconds int               `json:"intervalSeconds"`
	TimeoutSeconds  int               `json:"timeoutSeconds"`
	Labels          map[string]string `json:"labels"`
	BearerToken     string            `json:"-"`
	HasBearerToken  bool              `json:"hasBearerToken"`
	Enabled         bool              `json:"enabled"`
	LastScrapeAt    *time.Time        `json:"lastScrapeAt,omitempty"`
	LastStatus      string            `json:"lastStatus"`
	LastError       string            `json:"lastError"`
	LastDurationMS  int               `json:"lastDurationMs"`
	LastSamples     int               `json:"lastSamples"`
	CreatedAt       time.Time         `json:"createdAt"`
	UpdatedAt       time.Time         `json:"updatedAt"`
}

func scanScrapeTarget(row pgx.Row, withWorkspace bool) (ScrapeTarget, error) {
	var t ScrapeTarget
	var rawLabels []byte
	var err error
	if withWorkspace {
		err = row.Scan(
			&t.ID, &t.ProjectID, &t.WorkspaceID, &t.Name, &t.Job, &t.URL,
			&t.IntervalSeconds, &t.TimeoutSeconds, &rawLabels, &t.BearerToken,
			&t.Enabled, &t.LastScrapeAt, &t.LastStatus, &t.LastError,
			&t.LastDurationMS, &t.LastSamples, &t.CreatedAt, &t.UpdatedAt,
		)
	} else {
		err = row.Scan(
			&t.ID, &t.ProjectID, &t.Name, &t.Job, &t.URL,
			&t.IntervalSeconds, &t.TimeoutSeconds, &rawLabels, &t.BearerToken,
			&t.Enabled, &t.LastScrapeAt, &t.LastStatus, &t.LastError,
			&t.LastDurationMS, &t.LastSamples, &t.CreatedAt, &t.UpdatedAt,
		)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ScrapeTarget{}, ErrNotFound
	}
	if err != nil {
		return ScrapeTarget{}, err
	}
	t.HasBearerToken = t.BearerToken != ""
	t.Labels = map[string]string{}
	if len(rawLabels) > 0 {
		_ = json.Unmarshal(rawLabels, &t.Labels)
		if t.Labels == nil {
			t.Labels = map[string]string{}
		}
	}
	return t, nil
}

const scrapeTargetCols = `id, project_id, name, job, url, interval_seconds, timeout_seconds, labels, bearer_token, enabled, last_scrape_at, last_status, last_error, last_duration_ms, last_samples, created_at, updated_at`

func (s *Store) ListScrapeTargets(ctx context.Context) ([]ScrapeTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+scrapeTargetCols+` FROM scrape_targets WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScrapeTarget{}
	for rows.Next() {
		t, err := scanScrapeTarget(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) ScrapeTargetByID(ctx context.Context, targetID string) (ScrapeTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeTarget{}, err
	}
	return scanScrapeTarget(s.db.QueryRow(ctx, `SELECT `+scrapeTargetCols+` FROM scrape_targets WHERE id = $1 AND project_id = $2`, targetID, projectID), false)
}

func (s *Store) CreateScrapeTarget(ctx context.Context, t ScrapeTarget) (ScrapeTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeTarget{}, err
	}
	if t.Labels == nil {
		t.Labels = map[string]string{}
	}
	rawLabels, err := json.Marshal(t.Labels)
	if err != nil {
		return ScrapeTarget{}, err
	}
	if t.IntervalSeconds <= 0 {
		t.IntervalSeconds = 30
	}
	if t.TimeoutSeconds <= 0 {
		t.TimeoutSeconds = 10
	}
	t.ID = id.New("scr")
	t.ProjectID = projectID
	t.LastStatus = "pending"
	t.HasBearerToken = t.BearerToken != ""
	err = s.db.QueryRow(ctx, `
		INSERT INTO scrape_targets (id, project_id, name, job, url, interval_seconds, timeout_seconds, labels, bearer_token, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10)
		RETURNING created_at, updated_at`,
		t.ID, t.ProjectID, t.Name, t.Job, t.URL, t.IntervalSeconds, t.TimeoutSeconds, string(rawLabels), t.BearerToken, t.Enabled).
		Scan(&t.CreatedAt, &t.UpdatedAt)
	return t, err
}

type ScrapeTargetPatch struct {
	Name            *string
	Job             *string
	URL             *string
	IntervalSeconds *int
	TimeoutSeconds  *int
	Labels          map[string]string
	HasLabels       bool
	BearerToken     *string
	Enabled         *bool
}

func (s *Store) UpdateScrapeTarget(ctx context.Context, targetID string, p ScrapeTargetPatch) (ScrapeTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ScrapeTarget{}, err
	}
	var rawLabels *string
	if p.HasLabels {
		m := p.Labels
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return ScrapeTarget{}, err
		}
		str := string(b)
		rawLabels = &str
	}
	return scanScrapeTarget(s.db.QueryRow(ctx, `
		UPDATE scrape_targets
		SET name = COALESCE($3, name),
			job = COALESCE($4, job),
			url = COALESCE($5, url),
			interval_seconds = COALESCE($6, interval_seconds),
			timeout_seconds = COALESCE($7, timeout_seconds),
			labels = COALESCE($8::jsonb, labels),
			bearer_token = COALESCE($9, bearer_token),
			enabled = COALESCE($10, enabled),
			updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+scrapeTargetCols,
		targetID, projectID, p.Name, p.Job, p.URL, p.IntervalSeconds, p.TimeoutSeconds, rawLabels, p.BearerToken, p.Enabled), false)
}

func (s *Store) DeleteScrapeTarget(ctx context.Context, targetID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM scrape_targets WHERE id = $1 AND project_id = $2`, targetID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RecordScrapeOutcome(ctx context.Context, targetID, status, errMsg string, durationMS, samples int, at time.Time) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if status != "up" && status != "down" {
		status = "down"
	}
	_, err = s.db.Exec(ctx, `
		UPDATE scrape_targets
		SET last_scrape_at = $3, last_status = $4, last_error = $5, last_duration_ms = $6, last_samples = $7, updated_at = now()
		WHERE id = $1 AND project_id = $2`,
		targetID, projectID, at.UTC(), status, errMsg, durationMS, samples)
	return err
}

func (s *Store) ListDueScrapeTargets(ctx context.Context, now time.Time) ([]ScrapeTarget, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, t.project_id, p.workspace_id, t.name, t.job, t.url, t.interval_seconds, t.timeout_seconds,
			t.labels, t.bearer_token, t.enabled, t.last_scrape_at, t.last_status, t.last_error,
			t.last_duration_ms, t.last_samples, t.created_at, t.updated_at
		FROM scrape_targets t
		JOIN project p ON p.id = t.project_id
		JOIN project_module pm ON pm.project_id = t.project_id AND pm.module = 'metrics' AND pm.enabled = true
		WHERE t.enabled = true
			AND (t.last_scrape_at IS NULL OR t.last_scrape_at + make_interval(secs => t.interval_seconds) <= $1)
		ORDER BY t.last_scrape_at NULLS FIRST, t.id
		LIMIT 100`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScrapeTarget{}
	for rows.Next() {
		t, err := scanScrapeTarget(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

type MetricAlertRule struct {
	ID           string            `json:"id"`
	ProjectID    string            `json:"projectId"`
	WorkspaceID  string            `json:"-"`
	Name         string            `json:"name"`
	Expr         string            `json:"expr"`
	ForSeconds   int               `json:"forSeconds"`
	Severity     string            `json:"severity"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	ChannelID    *string           `json:"channelId,omitempty"`
	Enabled      bool              `json:"enabled"`
	State        string            `json:"state"`
	PendingSince *time.Time        `json:"pendingSince,omitempty"`
	FiringSince  *time.Time        `json:"firingSince,omitempty"`
	LastEvalAt   *time.Time        `json:"lastEvalAt,omitempty"`
	LastValue    *float64          `json:"lastValue,omitempty"`
	LastError    string            `json:"lastError"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

func scanMetricAlertRule(row pgx.Row, withWorkspace bool) (MetricAlertRule, error) {
	var r MetricAlertRule
	var rawLabels, rawAnnotations []byte
	var err error
	if withWorkspace {
		err = row.Scan(
			&r.ID, &r.ProjectID, &r.WorkspaceID, &r.Name, &r.Expr, &r.ForSeconds, &r.Severity,
			&rawLabels, &rawAnnotations, &r.ChannelID, &r.Enabled, &r.State,
			&r.PendingSince, &r.FiringSince, &r.LastEvalAt, &r.LastValue, &r.LastError,
			&r.CreatedAt, &r.UpdatedAt,
		)
	} else {
		err = row.Scan(
			&r.ID, &r.ProjectID, &r.Name, &r.Expr, &r.ForSeconds, &r.Severity,
			&rawLabels, &rawAnnotations, &r.ChannelID, &r.Enabled, &r.State,
			&r.PendingSince, &r.FiringSince, &r.LastEvalAt, &r.LastValue, &r.LastError,
			&r.CreatedAt, &r.UpdatedAt,
		)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return MetricAlertRule{}, ErrNotFound
	}
	if err != nil {
		return MetricAlertRule{}, err
	}
	r.Labels = map[string]string{}
	r.Annotations = map[string]string{}
	if len(rawLabels) > 0 {
		_ = json.Unmarshal(rawLabels, &r.Labels)
		if r.Labels == nil {
			r.Labels = map[string]string{}
		}
	}
	if len(rawAnnotations) > 0 {
		_ = json.Unmarshal(rawAnnotations, &r.Annotations)
		if r.Annotations == nil {
			r.Annotations = map[string]string{}
		}
	}
	return r, nil
}

const metricAlertRuleCols = `id, project_id, name, expr, for_seconds, severity, labels, annotations, channel_id, enabled, state, pending_since, firing_since, last_eval_at, last_value, last_error, created_at, updated_at`

func (s *Store) checkChannelInProjectWorkspace(ctx context.Context, projectID string, channelID *string) error {
	if channelID == nil || *channelID == "" {
		return nil
	}
	var exists bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM notification_channels c
			JOIN project p ON p.workspace_id = c.workspace_id
			WHERE p.id = $1 AND c.id = $2
		)`, projectID, *channelID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListMetricAlertRules(ctx context.Context) ([]MetricAlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+metricAlertRuleCols+` FROM metric_alert_rules WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MetricAlertRule{}
	for rows.Next() {
		r, err := scanMetricAlertRule(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MetricAlertRuleByID(ctx context.Context, ruleID string) (MetricAlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MetricAlertRule{}, err
	}
	return scanMetricAlertRule(s.db.QueryRow(ctx, `SELECT `+metricAlertRuleCols+` FROM metric_alert_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID), false)
}

func (s *Store) CreateMetricAlertRule(ctx context.Context, r MetricAlertRule) (MetricAlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MetricAlertRule{}, err
	}
	if r.ChannelID != nil && *r.ChannelID == "" {
		r.ChannelID = nil
	}
	if err := s.checkChannelInProjectWorkspace(ctx, projectID, r.ChannelID); err != nil {
		return MetricAlertRule{}, err
	}
	if r.Labels == nil {
		r.Labels = map[string]string{}
	}
	if r.Annotations == nil {
		r.Annotations = map[string]string{}
	}
	rawLabels, err := json.Marshal(r.Labels)
	if err != nil {
		return MetricAlertRule{}, err
	}
	rawAnnotations, err := json.Marshal(r.Annotations)
	if err != nil {
		return MetricAlertRule{}, err
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}
	r.ID = id.New("mal")
	r.ProjectID = projectID
	r.State = "inactive"
	err = s.db.QueryRow(ctx, `
		INSERT INTO metric_alert_rules (id, project_id, name, expr, for_seconds, severity, labels, annotations, channel_id, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10)
		RETURNING created_at, updated_at`,
		r.ID, r.ProjectID, r.Name, r.Expr, r.ForSeconds, r.Severity, string(rawLabels), string(rawAnnotations), r.ChannelID, r.Enabled).
		Scan(&r.CreatedAt, &r.UpdatedAt)
	return r, err
}

type MetricAlertRulePatch struct {
	Name           *string
	Expr           *string
	ForSeconds     *int
	Severity       *string
	Labels         map[string]string
	HasLabels      bool
	Annotations    map[string]string
	HasAnnotations bool
	ChannelID      *string
	HasChannelID   bool
	Enabled        *bool
}

func (s *Store) UpdateMetricAlertRule(ctx context.Context, ruleID string, p MetricAlertRulePatch) (MetricAlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MetricAlertRule{}, err
	}
	if p.HasChannelID {
		if p.ChannelID != nil && *p.ChannelID == "" {
			p.ChannelID = nil
		}
		if err := s.checkChannelInProjectWorkspace(ctx, projectID, p.ChannelID); err != nil {
			return MetricAlertRule{}, err
		}
	}
	var rawLabels, rawAnnotations *string
	if p.HasLabels {
		m := p.Labels
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return MetricAlertRule{}, err
		}
		str := string(b)
		rawLabels = &str
	}
	if p.HasAnnotations {
		m := p.Annotations
		if m == nil {
			m = map[string]string{}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return MetricAlertRule{}, err
		}
		str := string(b)
		rawAnnotations = &str
	}
	if p.HasChannelID {
		return scanMetricAlertRule(s.db.QueryRow(ctx, `
			UPDATE metric_alert_rules
			SET name = COALESCE($3, name),
				expr = COALESCE($4, expr),
				for_seconds = COALESCE($5, for_seconds),
				severity = COALESCE($6, severity),
				labels = COALESCE($7::jsonb, labels),
				annotations = COALESCE($8::jsonb, annotations),
				channel_id = $9,
				enabled = COALESCE($10, enabled),
				updated_at = now()
			WHERE id = $1 AND project_id = $2
			RETURNING `+metricAlertRuleCols,
			ruleID, projectID, p.Name, p.Expr, p.ForSeconds, p.Severity, rawLabels, rawAnnotations, p.ChannelID, p.Enabled), false)
	}
	return scanMetricAlertRule(s.db.QueryRow(ctx, `
		UPDATE metric_alert_rules
		SET name = COALESCE($3, name),
			expr = COALESCE($4, expr),
			for_seconds = COALESCE($5, for_seconds),
			severity = COALESCE($6, severity),
			labels = COALESCE($7::jsonb, labels),
			annotations = COALESCE($8::jsonb, annotations),
			enabled = COALESCE($9, enabled),
			updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+metricAlertRuleCols,
		ruleID, projectID, p.Name, p.Expr, p.ForSeconds, p.Severity, rawLabels, rawAnnotations, p.Enabled), false)
}

func (s *Store) DeleteMetricAlertRule(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM metric_alert_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMetricAlertRuleState(ctx context.Context, ruleID, state string, pendingSince, firingSince *time.Time, lastEvalAt time.Time, lastValue *float64, lastError string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE metric_alert_rules
		SET state = $3, pending_since = $4, firing_since = $5, last_eval_at = $6, last_value = $7, last_error = $8, updated_at = now()
		WHERE id = $1 AND project_id = $2`,
		ruleID, projectID, state, pendingSince, firingSince, lastEvalAt.UTC(), lastValue, lastError)
	return err
}

// MetricAlertSeriesState is the persisted state of one PromQL result series
// for a metric alert rule. Missing series resolve independently.
type MetricAlertSeriesState struct {
	RuleID       string            `json:"-"`
	ProjectID    string            `json:"-"`
	Fingerprint  string            `json:"fingerprint"`
	Labels       map[string]string `json:"labels"`
	State        string            `json:"state"`
	PendingSince *time.Time        `json:"pendingSince,omitempty"`
	FiringSince  *time.Time        `json:"firingSince,omitempty"`
	LastEvalAt   *time.Time        `json:"lastEvalAt,omitempty"`
	LastValue    *float64          `json:"lastValue,omitempty"`
	LastError    string            `json:"lastError"`
}

// ListMetricAlertRuleSeries returns the persisted series states for one rule
// in the current project.
func (s *Store) ListMetricAlertRuleSeries(ctx context.Context, ruleID string) ([]MetricAlertSeriesState, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT rule_id, project_id, fingerprint, labels, state, pending_since, firing_since, last_eval_at, last_value, last_error
		FROM metric_alert_series
		WHERE rule_id = $1 AND project_id = $2
		ORDER BY fingerprint`, ruleID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MetricAlertSeriesState{}
	for rows.Next() {
		var item MetricAlertSeriesState
		var rawLabels []byte
		if err := rows.Scan(&item.RuleID, &item.ProjectID, &item.Fingerprint, &rawLabels, &item.State,
			&item.PendingSince, &item.FiringSince, &item.LastEvalAt, &item.LastValue, &item.LastError); err != nil {
			return nil, err
		}
		item.Labels = map[string]string{}
		if len(rawLabels) > 0 {
			_ = json.Unmarshal(rawLabels, &item.Labels)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ReplaceMetricAlertRuleSeries atomically replaces the series state rows for
// one rule in the current project.
func (s *Store) ReplaceMetricAlertRuleSeries(ctx context.Context, ruleID string, states []MetricAlertSeriesState) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM metric_alert_rules WHERE id = $1 AND project_id = $2)`, ruleID, projectID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM metric_alert_series WHERE rule_id = $1 AND project_id = $2`, ruleID, projectID); err != nil {
		return err
	}
	now := time.Now()
	for _, item := range states {
		labels := item.Labels
		if labels == nil {
			labels = map[string]string{}
		}
		rawLabels, err := json.Marshal(labels)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO metric_alert_series
				(rule_id, project_id, fingerprint, labels, state, pending_since, firing_since, last_eval_at, last_value, last_error, updated_at)
			VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $9, $10, $11)`,
			ruleID, projectID, item.Fingerprint, string(rawLabels), item.State, item.PendingSince, item.FiringSince,
			item.LastEvalAt, item.LastValue, item.LastError, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListEnabledMetricAlertRules(ctx context.Context) ([]MetricAlertRule, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.id, r.project_id, p.workspace_id, r.name, r.expr, r.for_seconds, r.severity,
			r.labels, r.annotations, r.channel_id, r.enabled, r.state,
			r.pending_since, r.firing_since, r.last_eval_at, r.last_value, r.last_error,
			r.created_at, r.updated_at
		FROM metric_alert_rules r
		JOIN project p ON p.id = r.project_id
		JOIN project_module pm ON pm.project_id = r.project_id AND pm.module = 'metrics' AND pm.enabled = true
		WHERE r.enabled = true
		ORDER BY r.project_id, r.name, r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MetricAlertRule{}
	for rows.Next() {
		r, err := scanMetricAlertRule(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type MetricsProjectInfo struct {
	ProjectID   string
	WorkspaceID string
}

// ListProjectsWithMetricsEnabled returns projects whose metrics module is enabled.
func (s *Store) ListProjectsWithMetricsEnabled(ctx context.Context) ([]MetricsProjectInfo, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.workspace_id
		FROM project p
		JOIN project_module pm ON pm.project_id = p.id AND pm.module = 'metrics' AND pm.enabled = true
		ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MetricsProjectInfo
	for rows.Next() {
		var info MetricsProjectInfo
		if err := rows.Scan(&info.ProjectID, &info.WorkspaceID); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, rows.Err()
}
