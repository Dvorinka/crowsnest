package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// ErrorKey is a project-scoped Sentry DSN key. DSNProjectID is the numeric
// path segment Sentry SDKs require; the public key is safe to ship in clients.
type ErrorKey struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"projectId"`
	WorkspaceID     string     `json:"-"`
	DSNProjectID    int64      `json:"dsnProjectId"`
	PublicKey       string     `json:"publicKey"`
	Enabled         bool       `json:"enabled"`
	RateLimitPerMin int        `json:"rateLimitPerMin"`
	LastUsedAt      *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

const errorKeyColumns = `id, project_id, dsn_project_id, public_key, enabled, rate_limit_per_min, last_used_at, created_at, updated_at`

func scanErrorKey(row interface{ Scan(...any) error }) (ErrorKey, error) {
	var k ErrorKey
	err := row.Scan(&k.ID, &k.ProjectID, &k.DSNProjectID, &k.PublicKey, &k.Enabled, &k.RateLimitPerMin, &k.LastUsedAt, &k.CreatedAt, &k.UpdatedAt)
	return k, err
}

func newPublicKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (s *Store) ListErrorKeys(ctx context.Context) ([]ErrorKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+errorKeyColumns+` FROM error_keys WHERE project_id = $1 ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorKey{}
	for rows.Next() {
		k, err := scanErrorKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) CreateErrorKey(ctx context.Context, publicKey string, rateLimitPerMin int) (ErrorKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorKey{}, err
	}
	publicKey = strings.TrimSpace(publicKey)
	if publicKey == "" {
		publicKey, err = newPublicKey()
		if err != nil {
			return ErrorKey{}, err
		}
	}
	if rateLimitPerMin <= 0 {
		rateLimitPerMin = 600
	}
	k, err := scanErrorKey(s.db.QueryRow(ctx, `
		INSERT INTO error_keys (id, project_id, public_key, rate_limit_per_min)
		VALUES ($1, $2, $3, $4)
		RETURNING `+errorKeyColumns, id.New("errk"), projectID, publicKey, rateLimitPerMin))
	if err != nil {
		if isUniqueViolation(err) {
			return ErrorKey{}, ErrExists
		}
		return ErrorKey{}, err
	}
	return k, nil
}

func (s *Store) RotateErrorKey(ctx context.Context, keyID, publicKey string) (ErrorKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorKey{}, err
	}
	publicKey = strings.TrimSpace(publicKey)
	if publicKey == "" {
		publicKey, err = newPublicKey()
		if err != nil {
			return ErrorKey{}, err
		}
	}
	k, err := scanErrorKey(s.db.QueryRow(ctx, `
		UPDATE error_keys SET public_key = $3, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+errorKeyColumns, keyID, projectID, publicKey))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorKey{}, ErrNotFound
	}
	if err != nil {
		if isUniqueViolation(err) {
			return ErrorKey{}, ErrExists
		}
		return ErrorKey{}, err
	}
	return k, nil
}

func (s *Store) UpdateErrorKey(ctx context.Context, keyID string, enabled *bool, rateLimitPerMin *int) (ErrorKey, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorKey{}, err
	}
	if rateLimitPerMin != nil && (*rateLimitPerMin < 1 || *rateLimitPerMin > 1000000) {
		return ErrorKey{}, ErrInvalid
	}
	k, err := scanErrorKey(s.db.QueryRow(ctx, `
		UPDATE error_keys
		SET enabled = COALESCE($3, enabled), rate_limit_per_min = COALESCE($4, rate_limit_per_min), updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+errorKeyColumns, keyID, projectID, enabled, rateLimitPerMin))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorKey{}, ErrNotFound
	}
	return k, err
}

func (s *Store) DeleteErrorKey(ctx context.Context, keyID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM error_keys WHERE id = $1 AND project_id = $2`, keyID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// LookupErrorKey authenticates a DSN pair without a tenant context. The key
// row decides the project and workspace; POST endpoints then pin that tenant.
func (s *Store) LookupErrorKey(ctx context.Context, dsnProjectID int64, publicKey string) (ErrorKey, error) {
	row := s.db.QueryRow(ctx, `
		SELECT k.id, k.project_id, p.workspace_id, k.dsn_project_id, k.public_key, k.enabled,
		       k.rate_limit_per_min, k.last_used_at, k.created_at, k.updated_at
		FROM error_keys k JOIN project p ON p.id = k.project_id
		WHERE k.dsn_project_id = $1 AND k.public_key = $2 AND k.enabled`, dsnProjectID, publicKey)
	var k ErrorKey
	err := row.Scan(&k.ID, &k.ProjectID, &k.WorkspaceID, &k.DSNProjectID, &k.PublicKey, &k.Enabled, &k.RateLimitPerMin, &k.LastUsedAt, &k.CreatedAt, &k.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorKey{}, ErrNotFound
	}
	return k, err
}

func (s *Store) TouchErrorKey(ctx context.Context, keyID string) error {
	_, err := s.db.Exec(ctx, `UPDATE error_keys SET last_used_at = now() WHERE id = $1`, keyID)
	return err
}

// Issue is one grouped error. Status is unresolved, resolved, ignored or
// regressed. A new event after resolved marks it regressed.
type Issue struct {
	ID                    string          `json:"id"`
	ProjectID             string          `json:"projectId"`
	GroupKey              string          `json:"-"`
	GroupingVersion       int             `json:"groupingVersion"`
	Title                 string          `json:"title"`
	Culprit               string          `json:"culprit"`
	Level                 string          `json:"level"`
	Status                string          `json:"status"`
	ResolvedInRelease     string          `json:"resolvedInRelease,omitempty"`
	ResolvedInNextRelease bool            `json:"resolvedInNextRelease,omitempty"`
	IgnoreUntil           *time.Time      `json:"ignoreUntil,omitempty"`
	AssignedUserID        *string         `json:"assignedUserId,omitempty"`
	FirstSeenAt           time.Time       `json:"firstSeenAt"`
	LastSeenAt            time.Time       `json:"lastSeenAt"`
	ResolvedAt            *time.Time      `json:"resolvedAt,omitempty"`
	RegressedAt           *time.Time      `json:"regressedAt,omitempty"`
	EventCount            int64           `json:"eventCount"`
	UserCount             int             `json:"userCount"`
	Release               string          `json:"release,omitempty"`
	Environment           string          `json:"environment,omitempty"`
	Platform              string          `json:"platform,omitempty"`
	LastEventID           string          `json:"lastEventId,omitempty"`
	Tags                  json.RawMessage `json:"tags,omitempty"`
	CreatedAt             time.Time       `json:"createdAt"`
	UpdatedAt             time.Time       `json:"updatedAt"`
}

const issueColumns = `id, project_id, group_key, grouping_version, title, culprit, level, status,
	resolved_in_release, resolved_in_next_release, ignore_until, assigned_user_id, first_seen_at, last_seen_at,
	resolved_at, regressed_at, event_count, user_count, release, environment, platform, last_event_id, tags, created_at, updated_at`

func scanIssue(row interface{ Scan(...any) error }) (Issue, error) {
	var i Issue
	err := row.Scan(&i.ID, &i.ProjectID, &i.GroupKey, &i.GroupingVersion, &i.Title, &i.Culprit, &i.Level, &i.Status,
		&i.ResolvedInRelease, &i.ResolvedInNextRelease, &i.IgnoreUntil, &i.AssignedUserID, &i.FirstSeenAt, &i.LastSeenAt,
		&i.ResolvedAt, &i.RegressedAt, &i.EventCount, &i.UserCount, &i.Release, &i.Environment, &i.Platform,
		&i.LastEventID, &i.Tags, &i.CreatedAt, &i.UpdatedAt)
	return i, err
}

// IssueFilter selects issues for the list API. Cursor is opaque and keyset
// based on (last_seen_at, id) so pagination stays stable while events arrive.
type IssueFilter struct {
	Status         string
	Environment    string
	Release        string
	Level          string
	Search         string
	AssignedUserID string
	Cursor         string
	Limit          int
}

func encodeIssueCursor(lastSeen time.Time, issueID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(lastSeen.UTC().Format(time.RFC3339Nano) + "|" + issueID))
}

func decodeIssueCursor(raw string) (time.Time, string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, "", ErrInvalid
	}
	ts, issueID, ok := strings.Cut(string(decoded), "|")
	if !ok || issueID == "" {
		return time.Time{}, "", ErrInvalid
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, "", ErrInvalid
	}
	return t, issueID, nil
}

func (s *Store) IssuesByTraceID(ctx context.Context, traceID string) ([]Issue, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	traceID = strings.TrimSpace(traceID)
	if traceID == "" {
		return []Issue{}, nil
	}
	cols := "i." + strings.ReplaceAll(strings.ReplaceAll(issueColumns, "\n", " "), ", ", ", i.")
	rows, err := s.db.Query(ctx, `SELECT `+cols+`
		FROM issues i
		WHERE i.project_id = $1
		  AND EXISTS (
		    SELECT 1 FROM error_events e
		    WHERE e.issue_id = i.id AND e.project_id = i.project_id
		      AND (e.tags->>'trace_id' = $2 OR e.payload->'contexts'->'trace'->>'trace_id' = $2)
		  )
		ORDER BY i.last_seen_at DESC
		LIMIT 20`, projectID, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Issue{}
	for rows.Next() {
		issue, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, issue)
	}
	return out, rows.Err()
}

func (s *Store) ListIssues(ctx context.Context, f IssueFilter) ([]Issue, string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, "", err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	var where []string
	args := []any{projectID}
	add := func(clause string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(clause, len(args)))
	}
	where = append(where, "project_id = $1")
	if f.Status != "" {
		add("status = $%d", f.Status)
	}
	if f.Environment != "" {
		add("environment = $%d", f.Environment)
	}
	if f.Release != "" {
		add("release = $%d", f.Release)
	}
	if f.Level != "" {
		add("level = $%d", f.Level)
	}
	if f.AssignedUserID != "" {
		add("assigned_user_id = $%d", f.AssignedUserID)
	}
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(title ILIKE $%d OR culprit ILIKE $%d)", n, n))
	}
	if f.Cursor != "" {
		cursorTime, cursorID, err := decodeIssueCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		args = append(args, cursorTime, cursorID)
		where = append(where, fmt.Sprintf("(last_seen_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	query := `SELECT ` + issueColumns + ` FROM issues WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY last_seen_at DESC, id DESC LIMIT $%d`, len(args)+1)
	args = append(args, f.Limit+1)
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []Issue{}
	for rows.Next() {
		issue, err := scanIssue(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, issue)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = encodeIssueCursor(last.LastSeenAt, last.ID)
	}
	return out, next, nil
}

func (s *Store) GetIssue(ctx context.Context, issueID string) (Issue, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Issue{}, err
	}
	issue, err := scanIssue(s.db.QueryRow(ctx, `SELECT `+issueColumns+` FROM issues WHERE id = $1 AND project_id = $2`, issueID, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Issue{}, ErrNotFound
	}
	return issue, err
}

// IssueUpdate carries explicit issue workflow changes.
type IssueUpdate struct {
	Status               *string
	ResolvedInRelease    *string
	ResolveInNextRelease *bool
	IgnoreUntil          *time.Time
	ClearIgnoreUntil     bool
	AssignedUserID       *string
	ClearAssignee        bool
}

var issueStatuses = map[string]bool{"unresolved": true, "resolved": true, "ignored": true, "regressed": true}

func (s *Store) UpdateIssue(ctx context.Context, issueID string, upd IssueUpdate) (Issue, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Issue{}, err
	}
	if upd.Status != nil && !issueStatuses[*upd.Status] {
		return Issue{}, ErrInvalid
	}
	issue, err := s.GetIssue(ctx, issueID)
	if err != nil {
		return Issue{}, err
	}
	if upd.Status != nil {
		issue.Status = *upd.Status
	}
	if upd.ResolvedInRelease != nil {
		issue.ResolvedInRelease = strings.TrimSpace(*upd.ResolvedInRelease)
	}
	if upd.ResolveInNextRelease != nil {
		issue.ResolvedInNextRelease = *upd.ResolveInNextRelease
	}
	if upd.IgnoreUntil != nil {
		issue.IgnoreUntil = upd.IgnoreUntil
		if upd.Status == nil {
			issue.Status = "ignored"
		}
	}
	if upd.ClearIgnoreUntil {
		issue.IgnoreUntil = nil
	}
	if upd.AssignedUserID != nil {
		v := strings.TrimSpace(*upd.AssignedUserID)
		if v == "" {
			issue.AssignedUserID = nil
		} else {
			issue.AssignedUserID = &v
		}
	}
	if upd.ClearAssignee {
		issue.AssignedUserID = nil
	}
	now := time.Now().UTC()
	var resolvedAt *time.Time
	switch issue.Status {
	case "resolved":
		t := now
		resolvedAt = &t
	case "regressed":
		if issue.RegressedAt == nil {
			issue.RegressedAt = &now
		}
		resolvedAt = issue.ResolvedAt
	case "ignored":
		if issue.IgnoreUntil == nil {
			until := now.Add(24 * time.Hour)
			issue.IgnoreUntil = &until
		}
	default:
		issue.ResolvedInRelease = ""
		issue.ResolvedInNextRelease = false
		issue.IgnoreUntil = nil
	}
	updated, err := scanIssue(s.db.QueryRow(ctx, `
		UPDATE issues SET status = $3, resolved_in_release = $4, resolved_in_next_release = $5,
			ignore_until = $6, assigned_user_id = $7, resolved_at = $8, regressed_at = $9, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+issueColumns,
		issueID, projectID, issue.Status, issue.ResolvedInRelease, issue.ResolvedInNextRelease,
		issue.IgnoreUntil, issue.AssignedUserID, resolvedAt, issue.RegressedAt))
	if errors.Is(err, pgx.ErrNoRows) {
		return Issue{}, ErrNotFound
	}
	return updated, err
}

// ErrorEventInput is the normalized scrubbed event the drain worker stores.
type ErrorEventInput struct {
	EventID         string
	GroupKey        string
	GroupingVersion int
	Title           string
	Culprit         string
	Level           string
	Platform        string
	Transaction     string
	Message         string
	ExceptionType   string
	ExceptionValue  string
	Release         string
	Environment     string
	DistinctID      string
	OccurredAt      time.Time
	ReceivedAt      time.Time
	Stacktrace      json.RawMessage
	Breadcrumbs     json.RawMessage
	Tags            json.RawMessage
	Request         json.RawMessage
	UserContext     json.RawMessage
	SDK             json.RawMessage
	Payload         json.RawMessage
	Source          string
}

func errorEventPartitionName(month time.Time) string {
	return "error_events_" + month.UTC().Format("2006_01")
}

func (s *Store) ensureErrorEventPartition(ctx context.Context, at time.Time) error {
	month := time.Date(at.UTC().Year(), at.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	next := month.AddDate(0, 1, 0)
	table := pgx.Identifier{errorEventPartitionName(month)}.Sanitize()
	// Bounds are explicit UTC: without the offset, Postgres parses the date
	// strings in the session time zone, shifting partition edges by the local
	// UTC offset and rejecting rows near a month boundary.
	_, err := s.db.Exec(ctx, fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS %s PARTITION OF error_events FOR VALUES FROM ('%s') TO ('%s')`,
		table, month.Format("2006-01-02")+" 00:00:00+00", next.Format("2006-01-02")+" 00:00:00+00"))
	return err
}

// EnsureErrorEventPartitions creates monthly error event partitions from the
// current month through monthsAhead, called by the retention/worker sweep.
func (s *Store) EnsureErrorEventPartitions(ctx context.Context, monthsAhead int) error {
	if monthsAhead < 1 {
		monthsAhead = 3
	}
	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < monthsAhead; i++ {
		if err := s.ensureErrorEventPartition(ctx, month.AddDate(0, i, 0)); err != nil {
			return err
		}
	}
	return nil
}

// InsertErrorEvent stores one scrubbed event and returns its issue. The bool
// is false when the event ID was already drained (idempotent replay).
// ErrorEventRecorded reports whether this project already accepted eventID.
func (s *Store) ErrorEventRecorded(ctx context.Context, eventID string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM error_event_ids WHERE project_id = $1 AND event_id = $2)`, projectID, eventID).Scan(&exists)
	return exists, err
}

func (s *Store) InsertErrorEvent(ctx context.Context, in ErrorEventInput) (Issue, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Issue{}, false, err
	}
	if strings.TrimSpace(in.EventID) == "" || strings.TrimSpace(in.GroupKey) == "" {
		return Issue{}, false, ErrInvalid
	}
	now := time.Now().UTC()
	if in.ReceivedAt.IsZero() {
		in.ReceivedAt = now
	}
	if in.OccurredAt.IsZero() {
		in.OccurredAt = in.ReceivedAt
	}
	if in.Level == "" {
		in.Level = "error"
	}
	if in.Title == "" {
		in.Title = "Error"
	}
	if in.GroupingVersion <= 0 {
		in.GroupingVersion = 1
	}
	if in.Source == "" {
		in.Source = "sentry"
	}
	orJSON := func(raw json.RawMessage, fallback string) json.RawMessage {
		if len(raw) == 0 || !json.Valid(raw) {
			return json.RawMessage(fallback)
		}
		return raw
	}
	in.Stacktrace = orJSON(in.Stacktrace, `[]`)
	in.Breadcrumbs = orJSON(in.Breadcrumbs, `[]`)
	in.Tags = orJSON(in.Tags, `{}`)
	in.Request = orJSON(in.Request, `{}`)
	in.UserContext = orJSON(in.UserContext, `{}`)
	in.SDK = orJSON(in.SDK, `{}`)
	in.Payload = orJSON(in.Payload, `{}`)
	if err := s.ensureErrorEventPartition(ctx, in.ReceivedAt); err != nil {
		return Issue{}, false, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Issue{}, false, err
	}
	defer tx.Rollback(ctx)

	var issue Issue
	existing := true
	issue, err = scanIssue(tx.QueryRow(ctx, `SELECT `+issueColumns+` FROM issues WHERE project_id = $1 AND group_key = $2 FOR UPDATE`, projectID, in.GroupKey))
	if errors.Is(err, pgx.ErrNoRows) {
		existing = false
		issue, err = scanIssue(tx.QueryRow(ctx, `
			INSERT INTO issues (id, project_id, group_key, grouping_version, title, culprit, level, status,
				first_seen_at, last_seen_at, release, environment, platform, last_event_id, tags)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'unresolved', $8, $8, $9, $10, $11, $12, $13::jsonb)
			RETURNING `+issueColumns,
			id.New("issue"), projectID, in.GroupKey, in.GroupingVersion, in.Title, in.Culprit, in.Level,
			in.OccurredAt.UTC(), in.Release, in.Environment, in.Platform, in.EventID, string(in.Tags)))
	}
	if err != nil {
		return Issue{}, false, err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO error_event_ids (project_id, event_id, issue_id, received_at)
		VALUES ($1, $2, $3, $4) ON CONFLICT (project_id, event_id) DO NOTHING`,
		projectID, in.EventID, issue.ID, in.ReceivedAt.UTC())
	if err != nil {
		return Issue{}, false, err
	}
	if tag.RowsAffected() == 0 {
		var existingID string
		if err := tx.QueryRow(ctx, `SELECT issue_id FROM error_event_ids WHERE project_id = $1 AND event_id = $2`, projectID, in.EventID).Scan(&existingID); err != nil {
			return Issue{}, false, err
		}
		_ = tx.Rollback(ctx)
		prior, err := s.GetIssue(ctx, existingID)
		return prior, false, err
	}
	eventRowID := id.New("errev")
	if _, err := tx.Exec(ctx, `
		INSERT INTO error_events (id, project_id, issue_id, event_id, received_at, occurred_at, release, environment,
			level, platform, transaction, message, culprit, exception_type, exception_value, stacktrace, breadcrumbs,
			tags, request, user_context, sdk, payload, grouping_version, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17::jsonb,$18::jsonb,$19::jsonb,$20::jsonb,$21::jsonb,$22::jsonb,$23,$24)`,
		eventRowID, projectID, issue.ID, in.EventID, in.ReceivedAt.UTC(), in.OccurredAt.UTC(), in.Release, in.Environment,
		in.Level, in.Platform, in.Transaction, in.Message, in.Culprit, in.ExceptionType, in.ExceptionValue,
		string(in.Stacktrace), string(in.Breadcrumbs), string(in.Tags), string(in.Request), string(in.UserContext),
		string(in.SDK), string(in.Payload), in.GroupingVersion, in.Source); err != nil {
		return Issue{}, false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE error_attachments SET issue_id = $3
		WHERE project_id = $1 AND event_id = $2 AND issue_id IS NULL`,
		projectID, in.EventID, issue.ID); err != nil {
		return Issue{}, false, err
	}
	newUsers := 0
	if strings.TrimSpace(in.DistinctID) != "" {
		utag, err := tx.Exec(ctx, `
			INSERT INTO issue_users (issue_id, project_id, distinct_id, first_seen_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT (issue_id, distinct_id) DO NOTHING`,
			issue.ID, projectID, in.DistinctID, in.OccurredAt.UTC())
		if err != nil {
			return Issue{}, false, err
		}
		newUsers = int(utag.RowsAffected())
	}
	status := issue.Status
	if !existing {
		status = "unresolved"
	} else if status == "resolved" {
		status = "regressed"
	} else if status == "ignored" && (issue.IgnoreUntil == nil || !issue.IgnoreUntil.After(in.OccurredAt)) {
		status = "unresolved"
	}
	var resolvedAt *time.Time = issue.ResolvedAt
	var regressedAt *time.Time = issue.RegressedAt
	// Only stamp regressed_at on the resolved -> regressed transition. Repeated
	// events while already regressed keep the original regression time so the
	// drainer can detect the transition exactly once.
	if status == "regressed" && issue.Status == "resolved" {
		t := in.OccurredAt.UTC()
		regressedAt = &t
	}
	if status != "ignored" {
		issue.IgnoreUntil = nil
	}
	if status == "unresolved" || status == "regressed" {
		// Keep prior resolution history unless this event reopened the issue.
		if status == "unresolved" && !existing {
			resolvedAt = nil
		}
	}
	updated, err := scanIssue(tx.QueryRow(ctx, `
		UPDATE issues SET grouping_version = $3, title = $4, culprit = $5, level = $6, status = $7,
			first_seen_at = LEAST(first_seen_at, $8), last_seen_at = GREATEST(last_seen_at, $8),
			regressed_at = $9, resolved_at = $10, ignore_until = $11, event_count = event_count + 1,
			user_count = user_count + $12, release = $13, environment = $14, platform = $15,
			last_event_id = $16, tags = $17::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+issueColumns,
		issue.ID, projectID, in.GroupingVersion, in.Title, in.Culprit, in.Level, status,
		in.OccurredAt.UTC(), regressedAt, resolvedAt, issue.IgnoreUntil, newUsers,
		in.Release, in.Environment, in.Platform, in.EventID, string(in.Tags)))
	if err != nil {
		return Issue{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Issue{}, false, err
	}
	return updated, !existing, nil
}

// ErrorEvent is one stored scrubbed error event.
type ErrorEvent struct {
	ID             string          `json:"id"`
	ProjectID      string          `json:"projectId"`
	IssueID        string          `json:"issueId"`
	EventID        string          `json:"eventId"`
	ReceivedAt     time.Time       `json:"receivedAt"`
	OccurredAt     time.Time       `json:"occurredAt"`
	Release        string          `json:"release,omitempty"`
	Environment    string          `json:"environment,omitempty"`
	Level          string          `json:"level"`
	Platform       string          `json:"platform,omitempty"`
	Transaction    string          `json:"transaction,omitempty"`
	Message        string          `json:"message,omitempty"`
	Culprit        string          `json:"culprit,omitempty"`
	ExceptionType  string          `json:"exceptionType,omitempty"`
	ExceptionValue string          `json:"exceptionValue,omitempty"`
	Stacktrace     json.RawMessage `json:"stacktrace"`
	Breadcrumbs    json.RawMessage `json:"breadcrumbs"`
	Tags           json.RawMessage `json:"tags"`
	Request        json.RawMessage `json:"request"`
	UserContext    json.RawMessage `json:"userContext"`
	SDK            json.RawMessage `json:"sdk"`
	Payload        json.RawMessage `json:"payload"`
}

const errorEventColumns = `id, project_id, issue_id, event_id, received_at, occurred_at, release, environment,
	level, platform, transaction, message, culprit, exception_type, exception_value, stacktrace, breadcrumbs,
	tags, request, user_context, sdk, payload`

func scanErrorEvent(row interface{ Scan(...any) error }) (ErrorEvent, error) {
	var e ErrorEvent
	err := row.Scan(&e.ID, &e.ProjectID, &e.IssueID, &e.EventID, &e.ReceivedAt, &e.OccurredAt, &e.Release,
		&e.Environment, &e.Level, &e.Platform, &e.Transaction, &e.Message, &e.Culprit, &e.ExceptionType,
		&e.ExceptionValue, &e.Stacktrace, &e.Breadcrumbs, &e.Tags, &e.Request, &e.UserContext, &e.SDK, &e.Payload)
	return e, err
}

func (s *Store) ListErrorEvents(ctx context.Context, issueID string, limit int) ([]ErrorEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `SELECT `+errorEventColumns+` FROM error_events
		WHERE issue_id = $1 AND project_id = $2 ORDER BY received_at DESC, id DESC LIMIT $3`, issueID, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorEvent{}
	for rows.Next() {
		e, err := scanErrorEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetErrorEvent(ctx context.Context, issueID, eventRowID string) (ErrorEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorEvent{}, err
	}
	e, err := scanErrorEvent(s.db.QueryRow(ctx, `SELECT `+errorEventColumns+` FROM error_events
		WHERE id = $1 AND issue_id = $2 AND project_id = $3`, eventRowID, issueID, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorEvent{}, ErrNotFound
	}
	return e, err
}

// PruneErrorEventsByModule deletes error events older than each project's
// enabled issues-module retention, or fallbackDays when unset/disabled.
func (s *Store) PruneErrorEventsByModule(ctx context.Context, fallbackDays int) error {
	if fallbackDays < 1 {
		fallbackDays = 90
	}
	_, err := s.db.Exec(ctx, `
		DELETE FROM error_events ee
		WHERE ee.received_at < now() - COALESCE(
			(SELECT pm.retention_days FROM project_module pm WHERE pm.project_id = ee.project_id AND pm.module = 'issues' AND pm.enabled),
			$1
		) * interval '1 day'`, fallbackDays)
	return err
}

// Release is a version reported by error or session items.
type Release struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) EnsureRelease(ctx context.Context, version string) (Release, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Release{}, false, err
	}
	version = strings.TrimSpace(version)
	if version == "" || len(version) > 200 {
		return Release{}, false, ErrInvalid
	}
	var r Release
	err = s.db.QueryRow(ctx, `SELECT id, project_id, version, created_at FROM releases WHERE project_id = $1 AND version = $2`, projectID, version).
		Scan(&r.ID, &r.ProjectID, &r.Version, &r.CreatedAt)
	if err == nil {
		return r, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Release{}, false, err
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO releases (id, project_id, version) VALUES ($1, $2, $3)
		ON CONFLICT (project_id, version) DO NOTHING
		RETURNING id, project_id, version, created_at`, id.New("rel"), projectID, version).
		Scan(&r.ID, &r.ProjectID, &r.Version, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.db.QueryRow(ctx, `SELECT id, project_id, version, created_at FROM releases WHERE project_id = $1 AND version = $2`, projectID, version).
			Scan(&r.ID, &r.ProjectID, &r.Version, &r.CreatedAt)
		return r, false, err
	}
	if err != nil {
		return Release{}, false, err
	}
	return r, true, nil
}

func (s *Store) ListReleases(ctx context.Context) ([]Release, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, project_id, version, created_at FROM releases WHERE project_id = $1 ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Release{}
	for rows.Next() {
		var r Release
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Version, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReleaseSession is one raw session item for release health.
type ReleaseSession struct {
	ProjectID   string
	Release     string
	SessionID   string
	DistinctID  string
	Environment string
	Status      string
	Errors      int
	StartedAt   time.Time
	ReceivedAt  time.Time
	DurationMS  float64
}

var releaseSessionStatuses = map[string]bool{"ok": true, "exited": true, "crashed": true, "abnormal": true, "errored": true}

func (s *Store) UpsertReleaseSession(ctx context.Context, sess ReleaseSession) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if sess.SessionID == "" || strings.TrimSpace(sess.Release) == "" {
		return ErrInvalid
	}
	if !releaseSessionStatuses[sess.Status] {
		return ErrInvalid
	}
	if sess.StartedAt.IsZero() {
		sess.StartedAt = time.Now().UTC()
	}
	if sess.ReceivedAt.IsZero() {
		sess.ReceivedAt = time.Now().UTC()
	}
	if _, _, err := s.EnsureRelease(ctx, sess.Release); err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO release_sessions (project_id, release, session_id, distinct_id, environment, status, errors, started_at, received_at, duration_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (project_id, session_id) DO UPDATE SET
			release = EXCLUDED.release, distinct_id = EXCLUDED.distinct_id, environment = EXCLUDED.environment,
			status = EXCLUDED.status, errors = EXCLUDED.errors, started_at = EXCLUDED.started_at,
			duration_ms = EXCLUDED.duration_ms, received_at = EXCLUDED.received_at
		WHERE EXCLUDED.received_at >= release_sessions.received_at`,
		projectID, sess.Release, sess.SessionID, sess.DistinctID, sess.Environment, sess.Status,
		sess.Errors, sess.StartedAt.UTC(), sess.ReceivedAt.UTC(), sess.DurationMS)
	return err
}

// ReleaseHealthSummary aggregates session health for one release.
type ReleaseHealthSummary struct {
	Release           string     `json:"release"`
	Sessions          int64      `json:"sessions"`
	CrashedSessions   int64      `json:"crashedSessions"`
	ErroredSessions   int64      `json:"erroredSessions"`
	AbnormalSessions  int64      `json:"abnormalSessions"`
	TotalUsers        int64      `json:"totalUsers"`
	CrashedUsers      int64      `json:"crashedUsers"`
	CrashFreeSessions float64    `json:"crashFreeSessions"`
	CrashFreeUsers    float64    `json:"crashFreeUsers"`
	FirstSessionAt    *time.Time `json:"firstSessionAt,omitempty"`
	LastSessionAt     *time.Time `json:"lastSessionAt,omitempty"`
}

func (s *Store) ReleaseHealth(ctx context.Context, release string) (ReleaseHealthSummary, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ReleaseHealthSummary{}, err
	}
	out := ReleaseHealthSummary{Release: release}
	err = s.db.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE status = 'crashed'),
		       count(*) FILTER (WHERE status = 'errored'),
		       count(*) FILTER (WHERE status = 'abnormal'),
		       count(DISTINCT distinct_id) FILTER (WHERE distinct_id <> ''),
		       count(DISTINCT distinct_id) FILTER (WHERE distinct_id <> '' AND status IN ('crashed','abnormal')),
		       min(started_at), max(started_at)
		FROM release_sessions WHERE project_id = $1 AND release = $2`, projectID, release).
		Scan(&out.Sessions, &out.CrashedSessions, &out.ErroredSessions, &out.AbnormalSessions, &out.TotalUsers, &out.CrashedUsers, &out.FirstSessionAt, &out.LastSessionAt)
	if err != nil {
		return ReleaseHealthSummary{}, err
	}
	bad := out.CrashedSessions + out.AbnormalSessions
	if out.Sessions > 0 {
		out.CrashFreeSessions = float64(out.Sessions-bad) / float64(out.Sessions)
	}
	if out.TotalUsers > 0 {
		out.CrashFreeUsers = float64(out.TotalUsers-out.CrashedUsers) / float64(out.TotalUsers)
	}
	return out, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
