package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type Domain struct {
	ID        string `json:"id"`
	ProjectID string `json:"-"`
	// Source and SourceID are import provenance, kept out of the public API shape.
	Source             string     `json:"-"`
	SourceID           string     `json:"-"`
	Name               string     `json:"name"`
	UnicodeName        string     `json:"unicodeName"`
	Registrable        string     `json:"registrable"`
	Tags               []string   `json:"tags"`
	VerificationToken  string     `json:"verificationToken"`
	VerificationMethod *string    `json:"verificationMethod,omitempty"`
	VerifiedAt         *time.Time `json:"verifiedAt,omitempty"`
	ArchivedAt         *time.Time `json:"archivedAt,omitempty"`
	DomainThresholds   []int32    `json:"domainThresholds"`
	CertThresholds     []int32    `json:"certThresholds"`
	NextRegistrationAt time.Time  `json:"-"`
	NextDNSAt          time.Time  `json:"-"`
	NextTLSAt          time.Time  `json:"-"`
	NextHostingAt      time.Time  `json:"-"`
	NextHeadersAt      time.Time  `json:"-"`
	NextSEOAt          time.Time  `json:"-"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

type Snapshot struct {
	ID int64 `json:"id"`
	// Source and SourceID identify imported observations without changing the
	// public snapshot response shape.
	Source    string          `json:"-"`
	SourceID  string          `json:"-"`
	DomainID  string          `json:"domainId"`
	Section   string          `json:"section"`
	State     string          `json:"state"`
	Data      json.RawMessage `json:"data"`
	Hash      string          `json:"hash"`
	Error     *string         `json:"error,omitempty"`
	FetchedAt time.Time       `json:"fetchedAt"`
}

type DomainChange struct {
	ID          int64            `json:"id"`
	DomainID    string           `json:"domainId"`
	Section     string           `json:"section"`
	Path        string           `json:"path"`
	PriorValue  *json.RawMessage `json:"priorValue,omitempty"`
	NextValue   *json.RawMessage `json:"nextValue,omitempty"`
	FirstSeenAt time.Time        `json:"firstSeenAt"`
	ConfirmedAt time.Time        `json:"confirmedAt"`
	NotifiedAt  *time.Time       `json:"notifiedAt,omitempty"`
}

const domainColumns = `id, name, unicode_name, registrable, tags, verification_token, verification_method, verified_at, archived_at, domain_thresholds, cert_thresholds, next_registration_at, next_dns_at, next_tls_at, next_hosting_at, next_headers_at, next_seo_at, created_at, updated_at, coalesce(source, ''), coalesce(source_id, ''), project_id`

const snapshotColumns = `id, domain_id, section, state, data, hash, error, fetched_at, coalesce(source, ''), coalesce(source_id, '')`

func scanDomain(row pgx.Row) (Domain, error) {
	var d Domain
	err := row.Scan(&d.ID, &d.Name, &d.UnicodeName, &d.Registrable, &d.Tags, &d.VerificationToken, &d.VerificationMethod, &d.VerifiedAt, &d.ArchivedAt, &d.DomainThresholds, &d.CertThresholds, &d.NextRegistrationAt, &d.NextDNSAt, &d.NextTLSAt, &d.NextHostingAt, &d.NextHeadersAt, &d.NextSEOAt, &d.CreatedAt, &d.UpdatedAt, &d.Source, &d.SourceID, &d.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Domain{}, ErrNotFound
	}
	return d, err
}

func (s *Store) CreateDomain(ctx context.Context, name, unicodeName, registrable, token string, tags []string) (Domain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Domain{}, err
	}
	if tags == nil {
		tags = []string{}
	}
	d := Domain{ID: id.New("dom"), ProjectID: projectID, Name: name, UnicodeName: unicodeName, Registrable: registrable, VerificationToken: token, Tags: tags}
	err = s.db.QueryRow(ctx, `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, tags, project_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at, updated_at`, d.ID, d.Name, d.UnicodeName, d.Registrable, d.VerificationToken, d.Tags, projectID).
		Scan(&d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Domain{}, ErrExists
		}
		return Domain{}, fmt.Errorf("create domain: %w", err)
	}
	d.DomainThresholds = []int32{30, 14, 7, 1}
	d.CertThresholds = []int32{14, 7, 3, 1}
	return d, nil
}

func (s *Store) ListDomains(ctx context.Context, includeArchived bool) ([]Domain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	q := `SELECT ` + domainColumns + ` FROM domains WHERE project_id = $1`
	if !includeArchived {
		q += ` AND archived_at IS NULL`
	}
	q += ` ORDER BY name`
	rows, err := s.db.Query(ctx, q, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Domain
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) DomainByID(ctx context.Context, domainID string) (Domain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Domain{}, err
	}
	return scanDomain(s.db.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE id = $1 AND project_id = $2`, domainID, projectID))
}

func (s *Store) DomainByName(ctx context.Context, name string) (Domain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Domain{}, err
	}
	return scanDomain(s.db.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE name = $1 AND project_id = $2`, name, projectID))
}

func (s *Store) ArchiveDomain(ctx context.Context, domainID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE domains SET archived_at = now(), updated_at = now() WHERE id = $1 AND project_id = $2 AND archived_at IS NULL`, domainID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateDomainTags(ctx context.Context, domainID string, tags []string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE domains SET tags = $2, updated_at = now() WHERE id = $1 AND project_id = $3 AND archived_at IS NULL`, domainID, tags, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MarkDomainVerified(ctx context.Context, domainID, method string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE domains SET verified_at = now(), verification_method = $2, updated_at = now() WHERE id = $1 AND project_id = $3`, domainID, method, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ScheduleDomainNow(ctx context.Context, domainID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE domains SET next_registration_at = now(), next_dns_at = now(), next_tls_at = now(), next_hosting_at = now(), next_headers_at = now(), next_seo_at = now()
		WHERE id = $1 AND project_id = $2`, domainID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) InsertSnapshot(ctx context.Context, domainID, section, state string, data json.RawMessage, hash string, fetchErr string) (Snapshot, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	var errText *string
	if fetchErr != "" {
		errText = &fetchErr
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO domain_snapshots (domain_id, section, state, data, hash, error, project_id)
		SELECT $1, $2, $3, $4::jsonb, $5, $6, $7
		WHERE EXISTS (SELECT 1 FROM domains WHERE id = $1 AND project_id = $7)
		RETURNING id, domain_id, section, state, data, hash, error, fetched_at, coalesce(source, ''), coalesce(source_id, '')`,
		domainID, section, state, string(data), hash, errText, projectID).
		Scan(&snap.ID, &snap.DomainID, &snap.Section, &snap.State, &snap.Data, &snap.Hash, &snap.Error, &snap.FetchedAt, &snap.Source, &snap.SourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	return snap, err
}

func scanSnapshot(row pgx.Row) (Snapshot, error) {
	var snap Snapshot
	err := row.Scan(&snap.ID, &snap.DomainID, &snap.Section, &snap.State, &snap.Data, &snap.Hash, &snap.Error, &snap.FetchedAt, &snap.Source, &snap.SourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrNotFound
	}
	return snap, err
}

func (s *Store) LatestSnapshot(ctx context.Context, domainID, section string) (Snapshot, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return scanSnapshot(s.db.QueryRow(ctx, `
		SELECT `+snapshotColumns+`
		FROM domain_snapshots WHERE domain_id = $1 AND section = $2 AND project_id = $3
		ORDER BY fetched_at DESC, id DESC LIMIT 1`, domainID, section, projectID))
}

func (s *Store) LatestSnapshotState(ctx context.Context, domainID, section, state string) (Snapshot, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return scanSnapshot(s.db.QueryRow(ctx, `
		SELECT `+snapshotColumns+`
		FROM domain_snapshots WHERE domain_id = $1 AND section = $2 AND state = $3 AND project_id = $4
		ORDER BY fetched_at DESC, id DESC LIMIT 1`, domainID, section, state, projectID))
}

func (s *Store) AddDomainChange(ctx context.Context, domainID, section, path string, prior, next json.RawMessage) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO domain_changes (domain_id, section, path, prior_value, next_value, project_id)
		SELECT $1, $2, $3, $4::jsonb, $5::jsonb, $6
		WHERE EXISTS (SELECT 1 FROM domains WHERE id = $1 AND project_id = $6)`, domainID, section, path, nullableJSON(prior), nullableJSON(next), projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func nullableJSON(v json.RawMessage) any {
	if len(v) == 0 {
		return nil
	}
	return string(v)
}

func (s *Store) ListDomainChanges(ctx context.Context, domainID string, limit int) ([]DomainChange, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, domain_id, section, path, prior_value, next_value, first_seen_at, confirmed_at, notified_at
		FROM domain_changes WHERE domain_id = $1 AND project_id = $3 ORDER BY confirmed_at DESC, id DESC LIMIT $2`, domainID, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DomainChange
	for rows.Next() {
		var c DomainChange
		if err := rows.Scan(&c.ID, &c.DomainID, &c.Section, &c.Path, &c.PriorValue, &c.NextValue, &c.FirstSeenAt, &c.ConfirmedAt, &c.NotifiedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type Subdomain struct {
	ID        string    `json:"id"`
	DomainID  string    `json:"domainId"`
	Subdomain string    `json:"subdomain"`
	Source    string    `json:"source"`
	IP        string    `json:"ip,omitempty"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

func scanSubdomain(row pgx.Row) (Subdomain, error) {
	var s Subdomain
	var ip any
	err := row.Scan(&s.ID, &s.DomainID, &s.Subdomain, &s.Source, &ip, &s.FirstSeen, &s.LastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		return Subdomain{}, ErrNotFound
	}
	if err != nil {
		return Subdomain{}, err
	}
	if ip != nil {
		s.IP = fmt.Sprint(ip)
	}
	return s, nil
}

func (s *Store) UpsertSubdomain(ctx context.Context, domainID, subdomain, source, ip string) (Subdomain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Subdomain{}, err
	}
	var out Subdomain
	var ipValue any
	if ip != "" {
		ipValue = ip
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO subdomains (id, domain_id, subdomain, source, ip, project_id)
		SELECT $1, $2, lower($3), $4, $5, $6
		WHERE EXISTS (SELECT 1 FROM domains WHERE id = $2 AND project_id = $6)
		ON CONFLICT (domain_id, lower(subdomain)) DO UPDATE
		SET source = CASE WHEN subdomains.source = $4 THEN subdomains.source ELSE subdomains.source || ', ' || $4 END,
		    ip = COALESCE($5, subdomains.ip),
		    last_seen = now()
		WHERE subdomains.project_id = $6
		RETURNING id, domain_id, subdomain, source, coalesce(host(ip), ''), first_seen, last_seen`,
		id.New("sub"), domainID, subdomain, source, ipValue, projectID).
		Scan(&out.ID, &out.DomainID, &out.Subdomain, &out.Source, &out.IP, &out.FirstSeen, &out.LastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		return Subdomain{}, ErrNotFound
	}
	return out, err
}

func (s *Store) DomainNamesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id, name FROM domains WHERE id = ANY($1) AND project_id = $2`, ids, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

func (s *Store) LatestSnapshotsForDomains(ctx context.Context, domainIDs, sections []string) (confirmed, latestErr map[string]map[string]Snapshot, err error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, nil, err
	}
	confirmed = make(map[string]map[string]Snapshot, len(domainIDs))
	latestErr = make(map[string]map[string]Snapshot, len(domainIDs))
	if len(domainIDs) == 0 || len(sections) == 0 {
		return confirmed, latestErr, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.domain_id, s.section, s.state, s.data, s.hash, s.error, s.fetched_at, coalesce(s.source, ''), coalesce(s.source_id, '')
		FROM unnest($1::text[]) AS d(id)
		CROSS JOIN unnest($2::text[]) AS sec(section)
		CROSS JOIN LATERAL (
			SELECT id, domain_id, section, state, data, hash, error, fetched_at, source, source_id
			FROM domain_snapshots
			WHERE project_id = $3 AND domain_id = d.id AND section = sec.section AND state = 'confirmed'
			ORDER BY fetched_at DESC, id DESC
			LIMIT 1
		) s`, domainIDs, sections, projectID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var snap Snapshot
		if err := rows.Scan(&snap.ID, &snap.DomainID, &snap.Section, &snap.State, &snap.Data, &snap.Hash, &snap.Error, &snap.FetchedAt, &snap.Source, &snap.SourceID); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if confirmed[snap.DomainID] == nil {
			confirmed[snap.DomainID] = make(map[string]Snapshot)
		}
		confirmed[snap.DomainID][snap.Section] = snap
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	errRows, err := s.db.Query(ctx, `
		SELECT s.id, s.domain_id, s.section, s.state, s.data, s.hash, s.error, s.fetched_at, coalesce(s.source, ''), coalesce(s.source_id, '')
		FROM unnest($1::text[]) AS d(id)
		CROSS JOIN unnest($2::text[]) AS sec(section)
		CROSS JOIN LATERAL (
			SELECT id, domain_id, section, state, data, hash, error, fetched_at, source, source_id
			FROM domain_snapshots
			WHERE project_id = $3 AND domain_id = d.id AND section = sec.section
			ORDER BY fetched_at DESC, id DESC
			LIMIT 1
		) s`, domainIDs, sections, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer errRows.Close()
	for errRows.Next() {
		var snap Snapshot
		if err := errRows.Scan(&snap.ID, &snap.DomainID, &snap.Section, &snap.State, &snap.Data, &snap.Hash, &snap.Error, &snap.FetchedAt, &snap.Source, &snap.SourceID); err != nil {
			return nil, nil, err
		}
		if snap.State == "error" {
			if latestErr[snap.DomainID] == nil {
				latestErr[snap.DomainID] = make(map[string]Snapshot)
			}
			latestErr[snap.DomainID][snap.Section] = snap
		}
	}
	return confirmed, latestErr, errRows.Err()
}

func (s *Store) ListSubdomainsForDomains(ctx context.Context, domainIDs []string) (map[string][]Subdomain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Subdomain, len(domainIDs))
	if len(domainIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, domain_id, subdomain, source, coalesce(host(ip), ''), first_seen, last_seen
		FROM subdomains WHERE domain_id = ANY($1) AND project_id = $2 ORDER BY domain_id, subdomain`, domainIDs, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub Subdomain
		if err := rows.Scan(&sub.ID, &sub.DomainID, &sub.Subdomain, &sub.Source, &sub.IP, &sub.FirstSeen, &sub.LastSeen); err != nil {
			return nil, err
		}
		out[sub.DomainID] = append(out[sub.DomainID], sub)
	}
	return out, rows.Err()
}

func (s *Store) ListSubdomains(ctx context.Context, domainID string) ([]Subdomain, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, domain_id, subdomain, source, coalesce(host(ip), ''), first_seen, last_seen
		FROM subdomains WHERE domain_id = $1 AND project_id = $2 ORDER BY subdomain`, domainID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subdomain
	for rows.Next() {
		var sub Subdomain
		if err := rows.Scan(&sub.ID, &sub.DomainID, &sub.Subdomain, &sub.Source, &sub.IP, &sub.FirstSeen, &sub.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSubdomain(ctx context.Context, domainID, subdomain string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM subdomains WHERE domain_id = $1 AND project_id = $3 AND lower(subdomain) = lower($2)`, domainID, subdomain, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type Screenshot struct {
	ID         string    `json:"id"`
	DomainID   string    `json:"domainId"`
	URL        string    `json:"url"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	CapturedAt time.Time `json:"capturedAt"`
}

func (s *Store) InsertScreenshot(ctx context.Context, domainID, url string, png []byte, width, height int) (Screenshot, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Screenshot{}, err
	}
	var out Screenshot
	err = s.db.QueryRow(ctx, `
		INSERT INTO screenshots (id, domain_id, url, png, width, height, project_id)
		SELECT $1, $2, $3, $4, $5, $6, $7
		WHERE EXISTS (SELECT 1 FROM domains WHERE id = $2 AND project_id = $7)
		RETURNING id, domain_id, url, width, height, captured_at`,
		id.New("shot"), domainID, url, png, width, height, projectID).
		Scan(&out.ID, &out.DomainID, &out.URL, &out.Width, &out.Height, &out.CapturedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Screenshot{}, ErrNotFound
	}
	return out, err
}

func (s *Store) ListScreenshots(ctx context.Context, domainID string) ([]Screenshot, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, domain_id, url, width, height, captured_at
		FROM screenshots WHERE domain_id = $1 AND project_id = $2 ORDER BY captured_at DESC, id DESC`, domainID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Screenshot{}
	for rows.Next() {
		var s Screenshot
		if err := rows.Scan(&s.ID, &s.DomainID, &s.URL, &s.Width, &s.Height, &s.CapturedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (s *Store) DeleteScreenshot(ctx context.Context, domainID, shotID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM screenshots WHERE id = $1 AND domain_id = $2 AND project_id = $3`, shotID, domainID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ScreenshotPNG(ctx context.Context, domainID, shotID string) ([]byte, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	var png []byte
	err = s.db.QueryRow(ctx, `SELECT png FROM screenshots WHERE domain_id = $1 AND id = $2 AND project_id = $3`, domainID, shotID, projectID).Scan(&png)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return png, err
}
