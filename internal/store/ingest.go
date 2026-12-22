package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type IngestKey struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"projectId"`
	WorkspaceID     string     `json:"-"`
	Name            string     `json:"name"`
	Prefix          string     `json:"prefix"`
	Protocols       []string   `json:"protocols"`
	RateLimitPerMin int        `json:"rateLimitPerMin"`
	LastUsedAt      *time.Time `json:"lastUsedAt,omitempty"`
	RotatedAt       *time.Time `json:"rotatedAt,omitempty"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func (s *Store) ListIngestKeys(ctx context.Context) ([]IngestKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, name, prefix, protocols, rate_limit_per_min, last_used_at, rotated_at, revoked_at, created_at
		FROM ingest_keys
		WHERE project_id = $1
		ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IngestKey{}
	for rows.Next() {
		var k IngestKey
		if err := rows.Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.Protocols, &k.RateLimitPerMin, &k.LastUsedAt, &k.RotatedAt, &k.RevokedAt, &k.CreatedAt); err != nil {
			return nil, err
		}
		if k.Protocols == nil {
			k.Protocols = []string{}
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) CreateIngestKey(ctx context.Context, name, prefix string, keyHash []byte, protocols []string, rateLimitPerMin int) (IngestKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return IngestKey{}, err
	}
	if len(protocols) == 0 {
		protocols = []string{"events"}
	}
	if rateLimitPerMin <= 0 {
		rateLimitPerMin = 120000
	}
	k := IngestKey{
		ID:              id.New("ink"),
		ProjectID:       projectID,
		Name:            name,
		Prefix:          prefix,
		Protocols:       protocols,
		RateLimitPerMin: rateLimitPerMin,
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO ingest_keys (id, project_id, name, prefix, key_hash, protocols, rate_limit_per_min)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at`,
		k.ID, k.ProjectID, k.Name, k.Prefix, keyHash, k.Protocols, k.RateLimitPerMin).Scan(&k.CreatedAt)
	return k, err
}

func (s *Store) RotateIngestKey(ctx context.Context, keyID, prefix string, keyHash []byte) (IngestKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return IngestKey{}, err
	}
	var k IngestKey
	err = s.db.QueryRow(ctx, `
		UPDATE ingest_keys
		SET prefix = $3, key_hash = $4, rotated_at = now()
		WHERE id = $1 AND project_id = $2 AND revoked_at IS NULL
		RETURNING id, project_id, name, prefix, protocols, rate_limit_per_min, last_used_at, rotated_at, revoked_at, created_at`,
		keyID, projectID, prefix, keyHash).
		Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.Protocols, &k.RateLimitPerMin, &k.LastUsedAt, &k.RotatedAt, &k.RevokedAt, &k.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestKey{}, ErrNotFound
	}
	if k.Protocols == nil {
		k.Protocols = []string{}
	}
	return k, err
}

func (s *Store) RevokeIngestKey(ctx context.Context, keyID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE ingest_keys SET revoked_at = now()
		WHERE id = $1 AND project_id = $2 AND revoked_at IS NULL`, keyID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AuthenticateIngestKey resolves an active cni_ key hash across projects and returns
// its owning project and workspace.
func (s *Store) AuthenticateIngestKey(ctx context.Context, keyHash []byte) (IngestKey, error) {
	var k IngestKey
	err := s.db.QueryRow(ctx, `
		SELECT k.id, k.project_id, p.workspace_id, k.name, k.prefix, k.protocols, k.rate_limit_per_min, k.last_used_at, k.rotated_at, k.revoked_at, k.created_at
		FROM ingest_keys k
		JOIN project p ON p.id = k.project_id
		WHERE k.key_hash = $1 AND k.revoked_at IS NULL`, keyHash).
		Scan(&k.ID, &k.ProjectID, &k.WorkspaceID, &k.Name, &k.Prefix, &k.Protocols, &k.RateLimitPerMin, &k.LastUsedAt, &k.RotatedAt, &k.RevokedAt, &k.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestKey{}, ErrNotFound
	}
	if k.Protocols == nil {
		k.Protocols = []string{}
	}
	return k, err
}

func (s *Store) TouchIngestKey(ctx context.Context, keyID string) error {
	_, err := s.db.Exec(ctx, `UPDATE ingest_keys SET last_used_at = now() WHERE id = $1`, keyID)
	return err
}

type IngestSourceStat struct {
	Source         string     `json:"source"`
	AcceptedCount  int64      `json:"acceptedCount"`
	DroppedCount   int64      `json:"droppedCount"`
	LastSeenAt     *time.Time `json:"lastSeenAt,omitempty"`
	LastDropReason string     `json:"lastDropReason"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (s *Store) RecordIngestSourceStats(ctx context.Context, source string, accepted, dropped int64, dropReason string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if source == "" {
		source = "http"
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO ingest_source_stats (project_id, source, accepted_count, dropped_count, last_seen_at, last_drop_reason, updated_at)
		VALUES ($1, $2, $3, $4, now(), $5, now())
		ON CONFLICT (project_id, source) DO UPDATE SET
			accepted_count = ingest_source_stats.accepted_count + EXCLUDED.accepted_count,
			dropped_count = ingest_source_stats.dropped_count + EXCLUDED.dropped_count,
			last_seen_at = now(),
			last_drop_reason = CASE WHEN EXCLUDED.last_drop_reason <> '' THEN EXCLUDED.last_drop_reason ELSE ingest_source_stats.last_drop_reason END,
			updated_at = now()`,
		projectID, source, accepted, dropped, dropReason)
	return err
}

func (s *Store) ListIngestSourceStats(ctx context.Context) ([]IngestSourceStat, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT source, accepted_count, dropped_count, last_seen_at, last_drop_reason, updated_at
		FROM ingest_source_stats
		WHERE project_id = $1
		ORDER BY source`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IngestSourceStat{}
	for rows.Next() {
		var st IngestSourceStat
		if err := rows.Scan(&st.Source, &st.AcceptedCount, &st.DroppedCount, &st.LastSeenAt, &st.LastDropReason, &st.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

type SavedMeasure struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Event     string        `json:"event"`
	Measure   string        `json:"measure"`
	Field     string        `json:"field"`
	GroupBy   string        `json:"groupBy"`
	Where     []EventFilter `json:"where"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

func (s *Store) ListSavedMeasures(ctx context.Context) ([]SavedMeasure, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, name, event_name, measure, field, group_by, filters, created_at, updated_at
		FROM saved_measures
		WHERE project_id = $1
		ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SavedMeasure{}
	for rows.Next() {
		var m SavedMeasure
		var rawFilters []byte
		if err := rows.Scan(&m.ID, &m.Name, &m.Event, &m.Measure, &m.Field, &m.GroupBy, &rawFilters, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		if len(rawFilters) > 0 {
			_ = json.Unmarshal(rawFilters, &m.Where)
		}
		if m.Where == nil {
			m.Where = []EventFilter{}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CreateSavedMeasure(ctx context.Context, m SavedMeasure) (SavedMeasure, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return SavedMeasure{}, err
	}
	if m.Where == nil {
		m.Where = []EventFilter{}
	}
	rawFilters, err := json.Marshal(m.Where)
	if err != nil {
		return SavedMeasure{}, err
	}
	m.ID = id.New("msr")
	err = s.db.QueryRow(ctx, `
		INSERT INTO saved_measures (id, project_id, name, event_name, measure, field, group_by, filters)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb)
		RETURNING created_at, updated_at`,
		m.ID, projectID, m.Name, m.Event, m.Measure, m.Field, m.GroupBy, string(rawFilters)).
		Scan(&m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func (s *Store) DeleteSavedMeasure(ctx context.Context, measureID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM saved_measures WHERE id = $1 AND project_id = $2`, measureID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type EventFieldRole struct {
	Key       string    `json:"key"`
	Role      string    `json:"role"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s *Store) ListEventFieldRoles(ctx context.Context) ([]EventFieldRole, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT field_key, role, updated_at
		FROM event_field_roles
		WHERE project_id = $1
		ORDER BY field_key`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventFieldRole{}
	for rows.Next() {
		var r EventFieldRole
		if err := rows.Scan(&r.Key, &r.Role, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpsertEventFieldRole(ctx context.Context, key, role string) (EventFieldRole, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return EventFieldRole{}, err
	}
	if role == "default" {
		_, err = s.db.Exec(ctx, `DELETE FROM event_field_roles WHERE project_id = $1 AND field_key = $2`, projectID, key)
		return EventFieldRole{Key: key, Role: "default", UpdatedAt: time.Now().UTC()}, err
	}
	var out EventFieldRole
	err = s.db.QueryRow(ctx, `
		INSERT INTO event_field_roles (project_id, field_key, role, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (project_id, field_key) DO UPDATE SET role = EXCLUDED.role, updated_at = now()
		RETURNING field_key, role, updated_at`,
		projectID, key, role).Scan(&out.Key, &out.Role, &out.UpdatedAt)
	return out, err
}

type WebhookMapping struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"projectId"`
	WorkspaceID   string    `json:"-"`
	Name          string    `json:"name"`
	Slug          string    `json:"slug"`
	EventField    string    `json:"eventField"`
	EventDefault  string    `json:"eventDefault"`
	DistinctField string    `json:"distinctField"`
	TimeField     string    `json:"timeField"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (s *Store) ListWebhookMappings(ctx context.Context) ([]WebhookMapping, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, name, slug, event_field, event_default, distinct_field, time_field, enabled, created_at, updated_at
		FROM webhook_mappings
		WHERE project_id = $1
		ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebhookMapping{}
	for rows.Next() {
		var m WebhookMapping
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Name, &m.Slug, &m.EventField, &m.EventDefault, &m.DistinctField, &m.TimeField, &m.Enabled, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CreateWebhookMapping(ctx context.Context, m WebhookMapping) (WebhookMapping, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return WebhookMapping{}, err
	}
	m.ID = id.New("whm")
	m.ProjectID = projectID
	err = s.db.QueryRow(ctx, `
		INSERT INTO webhook_mappings (id, project_id, name, slug, event_field, event_default, distinct_field, time_field, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at`,
		m.ID, m.ProjectID, m.Name, m.Slug, m.EventField, m.EventDefault, m.DistinctField, m.TimeField, m.Enabled).
		Scan(&m.CreatedAt, &m.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return WebhookMapping{}, ErrExists
	}
	return m, err
}

func (s *Store) UpdateWebhookMapping(ctx context.Context, mappingID string, name, eventField, eventDefault, distinctField, timeField *string, enabled *bool) (WebhookMapping, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return WebhookMapping{}, err
	}
	var m WebhookMapping
	err = s.db.QueryRow(ctx, `
		UPDATE webhook_mappings
		SET name = COALESCE($3, name),
			event_field = COALESCE($4, event_field),
			event_default = COALESCE($5, event_default),
			distinct_field = COALESCE($6, distinct_field),
			time_field = COALESCE($7, time_field),
			enabled = COALESCE($8, enabled),
			updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING id, project_id, name, slug, event_field, event_default, distinct_field, time_field, enabled, created_at, updated_at`,
		mappingID, projectID, name, eventField, eventDefault, distinctField, timeField, enabled).
		Scan(&m.ID, &m.ProjectID, &m.Name, &m.Slug, &m.EventField, &m.EventDefault, &m.DistinctField, &m.TimeField, &m.Enabled, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebhookMapping{}, ErrNotFound
	}
	return m, err
}

func (s *Store) DeleteWebhookMapping(ctx context.Context, mappingID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM webhook_mappings WHERE id = $1 AND project_id = $2`, mappingID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// WebhookMappingBySlug looks up an enabled mapping globally so the ingest endpoint
// can verify the authenticated key owns the mapping's project.
func (s *Store) WebhookMappingBySlug(ctx context.Context, slug string) (WebhookMapping, error) {
	var m WebhookMapping
	err := s.db.QueryRow(ctx, `
		SELECT w.id, w.project_id, p.workspace_id, w.name, w.slug, w.event_field, w.event_default, w.distinct_field, w.time_field, w.enabled, w.created_at, w.updated_at
		FROM webhook_mappings w
		JOIN project p ON p.id = w.project_id
		WHERE w.slug = $1 AND w.enabled = true`, slug).
		Scan(&m.ID, &m.ProjectID, &m.WorkspaceID, &m.Name, &m.Slug, &m.EventField, &m.EventDefault, &m.DistinctField, &m.TimeField, &m.Enabled, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebhookMapping{}, ErrNotFound
	}
	return m, err
}
