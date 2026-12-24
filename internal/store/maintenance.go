package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// MaintenanceWindow suppresses alerts for one domain or monitor while it is
// active. RRule is an optional recurrence (FREQ=DAILY|WEEKLY with INTERVAL,
// COUNT and UNTIL); one-off windows leave it empty.
type MaintenanceWindow struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"-"`
	Title         string    `json:"title"`
	DomainID      *string   `json:"domainId"`
	MonitorID     *string   `json:"monitorId"`
	StartsAt      time.Time `json:"startsAt"`
	EndsAt        time.Time `json:"endsAt"`
	RRule         *string   `json:"rrule"`
	CreatedAt     time.Time `json:"createdAt"`
	Source        string    `json:"-"`
	SourceID      string    `json:"-"`
	Active        bool      `json:"-"`
	MonitorIDs    []string  `json:"-"`
	StatusPageIDs []string  `json:"-"`
}

// MaintenanceWindowMonitorLink is an internal many-to-many association. The
// public maintenance response retains its original single monitorId field.
type MaintenanceWindowMonitorLink struct {
	ID        int64     `json:"-"`
	WindowID  string    `json:"-"`
	MonitorID string    `json:"-"`
	Source    string    `json:"-"`
	SourceID  string    `json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// MaintenanceWindowStatusPageLink controls which public pages display an
// imported window; it does not change alert suppression semantics.
type MaintenanceWindowStatusPageLink struct {
	ID           int64     `json:"-"`
	WindowID     string    `json:"-"`
	StatusPageID string    `json:"-"`
	Source       string    `json:"-"`
	SourceID     string    `json:"-"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
}

const maintenanceColumns = `id, title, domain_id, monitor_id, starts_at, ends_at, rrule, created_at, active, coalesce(source, ''), coalesce(source_id, ''), project_id`
const maintenanceMonitorLinkColumns = `id, window_id, monitor_id, source, source_id, created_at, updated_at`
const maintenanceStatusPageLinkColumns = `id, window_id, status_page_id, source, source_id, created_at, updated_at`

func scanMaintenance(row interface {
	Scan(dest ...any) error
}) (MaintenanceWindow, error) {
	var w MaintenanceWindow
	err := row.Scan(&w.ID, &w.Title, &w.DomainID, &w.MonitorID, &w.StartsAt, &w.EndsAt, &w.RRule, &w.CreatedAt, &w.Active, &w.Source, &w.SourceID, &w.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceWindow{}, ErrNotFound
	}
	return w, err
}

func scanMaintenanceMonitorLink(row interface {
	Scan(dest ...any) error
}) (MaintenanceWindowMonitorLink, error) {
	var link MaintenanceWindowMonitorLink
	err := row.Scan(&link.ID, &link.WindowID, &link.MonitorID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceWindowMonitorLink{}, ErrNotFound
	}
	return link, err
}

func scanMaintenanceStatusPageLink(row interface {
	Scan(dest ...any) error
}) (MaintenanceWindowStatusPageLink, error) {
	var link MaintenanceWindowStatusPageLink
	err := row.Scan(&link.ID, &link.WindowID, &link.StatusPageID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceWindowStatusPageLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) CreateMaintenanceWindow(ctx context.Context, w MaintenanceWindow) (MaintenanceWindow, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindow{}, err
	}
	w.ID = id.New("mnt")
	w.ProjectID = projectID
	w.Source = ""
	w.SourceID = ""
	w.Active = true
	if w.DomainID != nil {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM domains WHERE id = $1 AND project_id = $2)`, *w.DomainID, projectID).Scan(&exists); err != nil {
			return MaintenanceWindow{}, err
		}
		if !exists {
			return MaintenanceWindow{}, ErrNotFound
		}
	}
	if w.MonitorID != nil {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM monitors WHERE id = $1 AND project_id = $2)`, *w.MonitorID, projectID).Scan(&exists); err != nil {
			return MaintenanceWindow{}, err
		}
		if !exists {
			return MaintenanceWindow{}, ErrNotFound
		}
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO maintenance_windows (id, title, domain_id, monitor_id, starts_at, ends_at, rrule, source, source_id, active, project_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, '', '', true, $8) RETURNING created_at`,
		w.ID, w.Title, w.DomainID, w.MonitorID, w.StartsAt, w.EndsAt, w.RRule, projectID).Scan(&w.CreatedAt)
	return w, err
}

func (s *Store) ListMaintenanceWindows(ctx context.Context) ([]MaintenanceWindow, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows WHERE project_id = $1 ORDER BY starts_at`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MaintenanceWindow{}
	for rows.Next() {
		w, err := scanMaintenance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadMaintenanceLinks(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) withMaintenanceLinks(ctx context.Context, w MaintenanceWindow) (MaintenanceWindow, error) {
	windows := []MaintenanceWindow{w}
	if err := s.loadMaintenanceLinks(ctx, windows); err != nil {
		return MaintenanceWindow{}, err
	}
	return windows[0], nil
}

func (s *Store) loadMaintenanceLinks(ctx context.Context, windows []MaintenanceWindow) error {
	if len(windows) == 0 {
		return nil
	}
	monitorLinks, err := s.ListMaintenanceWindowMonitorLinks(ctx, "")
	if err != nil {
		return err
	}
	statusPageLinks, err := s.ListMaintenanceWindowStatusPageLinks(ctx, "")
	if err != nil {
		return err
	}
	monitorIDs := map[string][]string{}
	for _, link := range monitorLinks {
		monitorIDs[link.WindowID] = append(monitorIDs[link.WindowID], link.MonitorID)
	}
	statusPageIDs := map[string][]string{}
	for _, link := range statusPageLinks {
		statusPageIDs[link.WindowID] = append(statusPageIDs[link.WindowID], link.StatusPageID)
	}
	for i := range windows {
		windows[i].MonitorIDs = monitorIDs[windows[i].ID]
		windows[i].StatusPageIDs = statusPageIDs[windows[i].ID]
	}
	return nil
}

func (s *Store) MaintenanceWindowByID(ctx context.Context, windowID string) (MaintenanceWindow, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindow{}, err
	}
	w, err := scanMaintenance(s.db.QueryRow(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows WHERE id = $1 AND project_id = $2`, windowID, projectID))
	if err != nil {
		return MaintenanceWindow{}, err
	}
	return s.withMaintenanceLinks(ctx, w)
}

func (s *Store) MaintenanceWindowBySourceID(ctx context.Context, source, sourceID string) (MaintenanceWindow, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindow{}, err
	}
	w, err := scanMaintenance(s.db.QueryRow(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
	if err != nil {
		return MaintenanceWindow{}, err
	}
	return s.withMaintenanceLinks(ctx, w)
}

// UpsertImportedMaintenanceWindow stores one concrete imported timeslot. The
// caller resolves legacy adoption and association identity before calling it.
func (s *Store) UpsertImportedMaintenanceWindow(ctx context.Context, w MaintenanceWindow) (MaintenanceWindow, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindow{}, err
	}
	w.ProjectID = projectID
	if w.ID == "" && w.Source != "" && w.SourceID != "" {
		existing, err := scanMaintenance(s.db.QueryRow(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows WHERE source = $1 AND source_id = $2 AND project_id = $3`, w.Source, w.SourceID, projectID))
		if err == nil {
			w.ID = existing.ID
		} else if !errors.Is(err, ErrNotFound) {
			return MaintenanceWindow{}, err
		}
	}
	if w.ID != "" {
		updated, err := scanMaintenance(s.db.QueryRow(ctx, `
			UPDATE maintenance_windows SET title = $2, domain_id = $3, monitor_id = $4,
				starts_at = $5, ends_at = $6, rrule = $7, source = $8, source_id = $9, active = $10
			WHERE id = $1 AND project_id = $11 RETURNING `+maintenanceColumns,
			w.ID, w.Title, w.DomainID, w.MonitorID, w.StartsAt, w.EndsAt, w.RRule, w.Source, w.SourceID, w.Active, projectID))
		if !errors.Is(err, ErrNotFound) {
			if err != nil {
				return MaintenanceWindow{}, err
			}
			return s.withMaintenanceLinks(ctx, updated)
		}
	}
	if w.ID == "" {
		w.ID = id.New("mnt")
	}
	inserted, err := scanMaintenance(s.db.QueryRow(ctx, `
		INSERT INTO maintenance_windows (id, title, domain_id, monitor_id, starts_at, ends_at, rrule, source, source_id, active, project_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING `+maintenanceColumns,
		w.ID, w.Title, w.DomainID, w.MonitorID, w.StartsAt, w.EndsAt, w.RRule, w.Source, w.SourceID, w.Active, projectID))
	if err != nil {
		return MaintenanceWindow{}, err
	}
	return s.withMaintenanceLinks(ctx, inserted)
}

func (s *Store) ListMaintenanceWindowMonitorLinks(ctx context.Context, windowID string) ([]MaintenanceWindowMonitorLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	query := `SELECT ` + maintenanceMonitorLinkColumns + ` FROM maintenance_window_monitor_links`
	args := []any{}
	if windowID != "" {
		query += ` WHERE window_id = $1 AND project_id = $2`
		args = append(args, windowID, projectID)
	} else {
		query += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	query += ` ORDER BY window_id, id`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MaintenanceWindowMonitorLink{}
	for rows.Next() {
		link, err := scanMaintenanceMonitorLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) ListMaintenanceWindowStatusPageLinks(ctx context.Context, windowID string) ([]MaintenanceWindowStatusPageLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	query := `SELECT ` + maintenanceStatusPageLinkColumns + ` FROM maintenance_window_status_page_links`
	args := []any{}
	if windowID != "" {
		query += ` WHERE window_id = $1 AND project_id = $2`
		args = append(args, windowID, projectID)
	} else {
		query += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	query += ` ORDER BY window_id, id`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MaintenanceWindowStatusPageLink{}
	for rows.Next() {
		link, err := scanMaintenanceStatusPageLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) UpsertMaintenanceWindowMonitorLink(ctx context.Context, link MaintenanceWindowMonitorLink) (MaintenanceWindowMonitorLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindowMonitorLink{}, err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM maintenance_windows w
			JOIN monitors m ON m.id = $2 AND m.project_id = w.project_id
			WHERE w.id = $1 AND w.project_id = $3
		)`, link.WindowID, link.MonitorID, projectID).Scan(&exists); err != nil {
		return MaintenanceWindowMonitorLink{}, err
	}
	if !exists {
		return MaintenanceWindowMonitorLink{}, ErrNotFound
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO maintenance_window_monitor_links (window_id, monitor_id, source, source_id, project_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (window_id, monitor_id) DO UPDATE SET
			source = EXCLUDED.source, source_id = EXCLUDED.source_id, updated_at = now()
		WHERE maintenance_window_monitor_links.project_id = EXCLUDED.project_id
		RETURNING `+maintenanceMonitorLinkColumns,
		link.WindowID, link.MonitorID, link.Source, link.SourceID, projectID).
		Scan(&link.ID, &link.WindowID, &link.MonitorID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceWindowMonitorLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) UpsertMaintenanceWindowStatusPageLink(ctx context.Context, link MaintenanceWindowStatusPageLink) (MaintenanceWindowStatusPageLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MaintenanceWindowStatusPageLink{}, err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM maintenance_windows w
			JOIN status_pages p ON p.id = $2 AND p.project_id = w.project_id
			WHERE w.id = $1 AND w.project_id = $3
		)`, link.WindowID, link.StatusPageID, projectID).Scan(&exists); err != nil {
		return MaintenanceWindowStatusPageLink{}, err
	}
	if !exists {
		return MaintenanceWindowStatusPageLink{}, ErrNotFound
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO maintenance_window_status_page_links (window_id, status_page_id, source, source_id, project_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (window_id, status_page_id) DO UPDATE SET
			source = EXCLUDED.source, source_id = EXCLUDED.source_id, updated_at = now()
		WHERE maintenance_window_status_page_links.project_id = EXCLUDED.project_id
		RETURNING `+maintenanceStatusPageLinkColumns,
		link.WindowID, link.StatusPageID, link.Source, link.SourceID, projectID).
		Scan(&link.ID, &link.WindowID, &link.StatusPageID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceWindowStatusPageLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) DeleteMaintenanceWindowMonitorLink(ctx context.Context, linkID int64) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(ctx, `DELETE FROM maintenance_window_monitor_links WHERE id = $1 AND project_id = $2`, linkID, projectID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteMaintenanceWindowStatusPageLink(ctx context.Context, linkID int64) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(ctx, `DELETE FROM maintenance_window_status_page_links WHERE id = $1 AND project_id = $2`, linkID, projectID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteMaintenanceWindow(ctx context.Context, windowID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM maintenance_windows WHERE id = $1 AND project_id = $2`, windowID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Occurrence is one concrete [start, end) span of a window.
type Occurrence struct {
	Start time.Time
	End   time.Time
}

// Occurrences expands a window (with its optional recurrence) into the spans
// overlapping [from, to]. At most 366 spans are returned.
func (w MaintenanceWindow) Occurrences(from, to time.Time) []Occurrence {
	duration := w.EndsAt.Sub(w.StartsAt)
	step, count, until := time.Duration(0), -1, time.Time{}
	if w.RRule != nil && strings.TrimSpace(*w.RRule) != "" {
		freq, interval, n, untilStr, ok := parseRRule(*w.RRule)
		if !ok {
			return nil
		}
		if freq == "DAILY" {
			step = time.Duration(interval) * 24 * time.Hour
		} else {
			step = time.Duration(interval) * 7 * 24 * time.Hour
		}
		count = n
		if untilStr != "" {
			if t, err := time.Parse(time.RFC3339, untilStr); err == nil {
				until = t
			}
		}
	}
	var out []Occurrence
	start := w.StartsAt
	for i := 0; ; i++ {
		if count >= 0 && i >= count {
			break
		}
		if !until.IsZero() && start.After(until) {
			break
		}
		if len(out) >= 366 {
			break
		}
		end := start.Add(duration)
		if !end.Before(from) && !start.After(to) {
			out = append(out, Occurrence{Start: start, End: end})
		}
		if step == 0 || start.After(to) {
			break
		}
		start = start.Add(step)
	}
	return out
}

// ValidRRule reports whether the recurrence string expands under Occurrences.
func ValidRRule(raw string) bool {
	_, _, _, _, ok := parseRRule(raw)
	return ok
}

func parseRRule(raw string) (freq string, interval, count int, until string, ok bool) {
	freq, interval, count = "", 1, -1
	for _, part := range strings.Split(raw, ";") {
		k, v, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(k)) {
		case "FREQ":
			freq = strings.ToUpper(strings.TrimSpace(v))
		case "INTERVAL":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				interval = n
			}
		case "COUNT":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				count = n
			}
		case "UNTIL":
			until = strings.TrimSpace(v)
		}
	}
	ok = freq == "DAILY" || freq == "WEEKLY"
	return freq, interval, count, until, ok
}

// ProjectInMaintenance reports whether an active project-wide maintenance
// window (no monitor or domain target) covers at. Metric alert rules use it
// to suppress notifications while leaving their state unchanged.
func (s *Store) ProjectInMaintenance(ctx context.Context, at time.Time) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows
		WHERE active AND project_id = $1 AND domain_id IS NULL AND monitor_id IS NULL
		ORDER BY starts_at`, projectID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scanMaintenance(rows)
		if err != nil {
			return false, err
		}
		for _, occ := range w.Occurrences(at.Add(-time.Hour), at) {
			if !at.Before(occ.Start) && at.Before(occ.End) {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

// MonitorInMaintenance reports whether any active window covering this
// monitor (or its domain) contains the given time. Imported monitor links are
// included without changing the existing domain behavior.
func (s *Store) MonitorInMaintenance(ctx context.Context, monitorID string, at time.Time) (bool, error) {
	return s.monitorInMaintenance(ctx, monitorID, at, nil)
}

// MonitorInMaintenanceForStatusPage applies Kuma's status-page association
// rules to public display. User-managed windows retain their original
// monitor/domain-wide behavior; imported windows require a page link.
func (s *Store) MonitorInMaintenanceForStatusPage(ctx context.Context, monitorID, statusPageID string, at time.Time) (bool, error) {
	return s.monitorInMaintenance(ctx, monitorID, at, &statusPageID)
}

func (s *Store) monitorInMaintenance(ctx context.Context, monitorID string, at time.Time, statusPageID *string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	query := `SELECT ` + maintenanceColumns + ` FROM maintenance_windows
		WHERE active AND project_id = $2 AND (monitor_id = $1 OR domain_id = (SELECT domain_id FROM monitors WHERE id = $1 AND project_id = $2)
			OR id IN (SELECT window_id FROM maintenance_window_monitor_links WHERE monitor_id = $1 AND project_id = $2))`
	args := []any{monitorID, projectID}
	if statusPageID != nil {
		query += ` AND ((source = '' AND source_id = '') OR id IN
			(SELECT window_id FROM maintenance_window_status_page_links WHERE status_page_id = $3 AND project_id = $2))`
		args = append(args, *statusPageID)
	}
	query += ` ORDER BY starts_at`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		w, err := scanMaintenance(rows)
		if err != nil {
			return false, err
		}
		for _, occ := range w.Occurrences(at.Add(-time.Hour), at) {
			if !at.Before(occ.Start) && at.Before(occ.End) {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}
