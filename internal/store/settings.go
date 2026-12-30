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

type Settings struct {
	OrgName              string          `json:"orgName"`
	PublicURL            string          `json:"publicUrl"`
	DomainRecheckSeconds int             `json:"domainRecheckSeconds"`
	RetentionDays        int             `json:"retentionDays"`
	QuietHours           json.RawMessage `json:"quietHours"`
	UpdatedAt            time.Time       `json:"updatedAt"`
}

func (s *Store) Settings(ctx context.Context) (Settings, error) {
	var out Settings
	err := s.db.QueryRow(ctx, `SELECT org_name, public_url, domain_recheck_seconds, retention_days, quiet_hours, updated_at FROM settings WHERE id = 1`).
		Scan(&out.OrgName, &out.PublicURL, &out.DomainRecheckSeconds, &out.RetentionDays, &out.QuietHours, &out.UpdatedAt)
	return out, err
}

func (s *Store) UpdateSettings(ctx context.Context, in Settings) error {
	_, err := s.db.Exec(ctx, `
		UPDATE settings SET org_name = $1, public_url = $2, domain_recheck_seconds = $3, retention_days = $4, quiet_hours = $5::jsonb, updated_at = now()
		WHERE id = 1`, in.OrgName, in.PublicURL, in.DomainRecheckSeconds, in.RetentionDays, string(in.QuietHours))
	return err
}

type NotificationChannel struct {
	ID string `json:"id"`
	// Source and SourceID are import provenance, kept out of the public API shape.
	Source    string          `json:"-"`
	SourceID  string          `json:"-"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Target    string          `json:"target"`
	Events    []string        `json:"events"`
	Enabled   bool            `json:"enabled"`
	Config    json.RawMessage `json:"config"`
	CreatedAt time.Time       `json:"createdAt"`
}

func (s *Store) CreateNotificationChannel(ctx context.Context, c NotificationChannel) (NotificationChannel, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	if c.ID == "" {
		c.ID = id.New("chn")
	}
	if len(c.Config) == 0 {
		c.Config = json.RawMessage(`{}`)
	}
	if c.Events == nil {
		c.Events = []string{"down", "expiry", "change"}
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO notification_channels (id, name, kind, target, events, enabled, config, source, source_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10)
		RETURNING created_at`, c.ID, c.Name, c.Kind, c.Target, c.Events, c.Enabled, string(c.Config), c.Source, c.SourceID, workspaceID).Scan(&c.CreatedAt)
	return c, err
}

func scanChannel(row pgx.Row) (NotificationChannel, error) {
	var c NotificationChannel
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Target, &c.Events, &c.Enabled, &c.Config, &c.CreatedAt, &c.Source, &c.SourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationChannel{}, ErrNotFound
	}
	return c, err
}

func (s *Store) ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, name, kind, target, events, enabled, config, created_at, coalesce(source, ''), coalesce(source_id, '') FROM notification_channels WHERE workspace_id = $1 ORDER BY name`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationChannel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) NotificationChannelByID(ctx context.Context, channelID string) (NotificationChannel, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	return scanChannel(s.db.QueryRow(ctx, `SELECT id, name, kind, target, events, enabled, config, created_at, coalesce(source, ''), coalesce(source_id, '') FROM notification_channels WHERE id = $1 AND workspace_id = $2`, channelID, workspaceID))
}

func (s *Store) NotificationChannelBySourceID(ctx context.Context, source, sourceID string) (NotificationChannel, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	return scanChannel(s.db.QueryRow(ctx, `SELECT id, name, kind, target, events, enabled, config, created_at, coalesce(source, ''), coalesce(source_id, '') FROM notification_channels WHERE source = $1 AND source_id = $2 AND workspace_id = $3`, source, sourceID, workspaceID))
}

func (s *Store) DeleteNotificationChannel(ctx context.Context, channelID string) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM notification_channels WHERE id = $1 AND workspace_id = $2`, channelID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) QueueNotification(ctx context.Context, channelID, subject, body string, payload json.RawMessage) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO notifications (channel_id, subject, body, payload, workspace_id)
		SELECT $1, $2, $3, $4::jsonb, $5
		WHERE EXISTS (SELECT 1 FROM notification_channels WHERE id = $1 AND workspace_id = $5)`,
		channelID, subject, body, string(payload), workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) QueueEvent(ctx context.Context, typ, subjectType, subjectID string, payload any) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO events (type, subject_type, subject_id, data, workspace_id) VALUES ($1, $2, $3, $4::jsonb, $5)`, typ, subjectType, subjectID, string(raw), workspaceID)
	return err
}

type StatusPage struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"-"`
	Slug         string          `json:"slug"`
	Title        string          `json:"title"`
	Groups       json.RawMessage `json:"groups"`
	CustomCSS    string          `json:"-"`
	PasswordHash string          `json:"-"`
	Private      bool            `json:"-"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
	Source       string          `json:"-"`
	SourceID     string          `json:"-"`
	Published    bool            `json:"-"`
}

const statusPageColumns = `id, slug, title, groups, created_at, updated_at, coalesce(source, ''), coalesce(source_id, ''), published, project_id, coalesce(custom_css, ''), coalesce(password_hash, ''), coalesce(private, false)`

func scanStatusPage(row pgx.Row) (StatusPage, error) {
	var p StatusPage
	err := row.Scan(&p.ID, &p.Slug, &p.Title, &p.Groups, &p.CreatedAt, &p.UpdatedAt, &p.Source, &p.SourceID, &p.Published, &p.ProjectID, &p.CustomCSS, &p.PasswordHash, &p.Private)
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusPage{}, ErrNotFound
	}
	return p, err
}

func (s *Store) StatusPageBySlug(ctx context.Context, slug string) (StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	return scanStatusPage(s.db.QueryRow(ctx, `SELECT `+statusPageColumns+` FROM status_pages WHERE slug = $1 AND project_id = $2`, slug, projectID))
}

func (s *Store) StatusPageByID(ctx context.Context, pageID string) (StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	return scanStatusPage(s.db.QueryRow(ctx, `SELECT `+statusPageColumns+` FROM status_pages WHERE id = $1 AND project_id = $2`, pageID, projectID))
}

func (s *Store) StatusPageBySourceID(ctx context.Context, source, sourceID string) (StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	return scanStatusPage(s.db.QueryRow(ctx, `SELECT `+statusPageColumns+` FROM status_pages WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
}

func (s *Store) ListStatusPages(ctx context.Context) ([]StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+statusPageColumns+` FROM status_pages WHERE project_id = $1 ORDER BY slug`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatusPage
	for rows.Next() {
		page, err := scanStatusPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, page)
	}
	return out, rows.Err()
}

// UpsertStatusPage is the user-managed API/config-as-code path. Saving an
// imported page detaches it and its Kuma group assignments so a later import
// cannot overwrite the operator's edit. Custom CSS, password and visibility
// settings are preserved when the caller does not change them.
func (s *Store) UpsertStatusPage(ctx context.Context, slug, title string, groups json.RawMessage) (StatusPage, error) {
	return s.upsertStatusPage(ctx, slug, title, groups, nil, nil, nil)
}

// UpsertStatusPageSettings updates the page and its custom CSS, password and
// privacy settings in one scoped transaction.
func (s *Store) UpsertStatusPageSettings(ctx context.Context, slug, title string, groups json.RawMessage, customCSS, passwordHash string, private bool) (StatusPage, error) {
	return s.upsertStatusPage(ctx, slug, title, groups, &customCSS, &passwordHash, &private)
}

func (s *Store) upsertStatusPage(ctx context.Context, slug, title string, groups json.RawMessage, customCSS, passwordHash *string, private *bool) (StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	defer tx.Rollback(ctx)
	existing, err := scanStatusPage(tx.QueryRow(ctx, `SELECT `+statusPageColumns+` FROM status_pages WHERE slug = $1 AND project_id = $2 FOR UPDATE`, slug, projectID))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return StatusPage{}, err
	}
	if existing.ID == "" {
		var ownerProject string
		ownerErr := tx.QueryRow(ctx, `SELECT project_id FROM status_pages WHERE slug = $1`, slug).Scan(&ownerProject)
		if ownerErr == nil && ownerProject != projectID {
			return StatusPage{}, ErrExists
		}
		if ownerErr != nil && !errors.Is(ownerErr, pgx.ErrNoRows) {
			return StatusPage{}, ownerErr
		}
	}
	if existing.ID != "" {
		if _, err := tx.Exec(ctx, `UPDATE monitor_groups SET status_page_id = NULL WHERE status_page_id = $1 AND project_id = $2`, existing.ID, projectID); err != nil {
			return StatusPage{}, err
		}
	}
	pageID := id.New("stp")
	published := true
	finalCSS, finalHash, finalPrivate := "", "", false
	if existing.ID != "" {
		pageID = existing.ID
		published = existing.Published
		finalCSS, finalHash, finalPrivate = existing.CustomCSS, existing.PasswordHash, existing.Private
	}
	if customCSS != nil {
		finalCSS = *customCSS
	}
	if passwordHash != nil {
		finalHash = *passwordHash
	}
	if private != nil {
		finalPrivate = *private
	}
	p, err := scanStatusPage(tx.QueryRow(ctx, `
		INSERT INTO status_pages (id, slug, title, groups, source, source_id, published, project_id, custom_css, password_hash, private)
		VALUES ($1, $2, $3, $4::jsonb, '', '', $5, $6, $7, $8, $9)
		ON CONFLICT (slug) DO UPDATE SET title = EXCLUDED.title, groups = EXCLUDED.groups,
			source = '', source_id = '', published = status_pages.published,
			custom_css = EXCLUDED.custom_css, password_hash = EXCLUDED.password_hash,
			private = EXCLUDED.private, updated_at = now()
		WHERE status_pages.project_id = EXCLUDED.project_id
		RETURNING `+statusPageColumns,
		pageID, slug, title, string(groups), published, projectID, finalCSS, finalHash, finalPrivate))
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusPage{}, ErrExists
	}
	if err != nil {
		return StatusPage{}, err
	}
	return p, tx.Commit(ctx)
}

// UpsertImportedStatusPage is used only after the importer has resolved page
// identity and legacy-adoption rules. The public JSON shape is unchanged.
func (s *Store) UpsertImportedStatusPage(ctx context.Context, p StatusPage) (StatusPage, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPage{}, err
	}
	p.ProjectID = projectID
	if len(p.Groups) == 0 {
		p.Groups = json.RawMessage(`[]`)
	}
	if p.ID != "" {
		// Source-ID updates may also change the slug. Update only a row in the
		// resolved project so Postgres cannot adopt another tenant's identity.
		updated, err := scanStatusPage(s.db.QueryRow(ctx, `
			UPDATE status_pages SET slug = $2, title = $3, groups = $4::jsonb,
				source = $5, source_id = $6, published = $7, updated_at = now()
			WHERE id = $1 AND project_id = $8 RETURNING `+statusPageColumns,
			p.ID, p.Slug, p.Title, string(p.Groups), p.Source, p.SourceID, p.Published, projectID))
		if !errors.Is(err, ErrNotFound) {
			return updated, err
		}
	}
	if p.ID == "" {
		p.ID = id.New("stp")
	}
	updated, err := scanStatusPage(s.db.QueryRow(ctx, `
		INSERT INTO status_pages (id, slug, title, groups, source, source_id, published, project_id)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8)
		ON CONFLICT (slug) DO UPDATE SET title = EXCLUDED.title, groups = EXCLUDED.groups,
			source = EXCLUDED.source, source_id = EXCLUDED.source_id,
			published = EXCLUDED.published, updated_at = now()
		WHERE status_pages.project_id = EXCLUDED.project_id
		RETURNING `+statusPageColumns,
		p.ID, p.Slug, p.Title, string(p.Groups), p.Source, p.SourceID, p.Published, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusPage{}, ErrExists
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return StatusPage{}, ErrExists
	}
	return updated, err
}
