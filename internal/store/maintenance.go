package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// MaintenanceWindow suppresses alerts for one domain or monitor while it is
// active. RRule is an optional recurrence (FREQ=DAILY|WEEKLY with INTERVAL,
// COUNT and UNTIL); one-off windows leave it empty.
type MaintenanceWindow struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	DomainID  *string   `json:"domainId"`
	MonitorID *string   `json:"monitorId"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	RRule     *string   `json:"rrule"`
	CreatedAt time.Time `json:"createdAt"`
}

const maintenanceColumns = `id, title, domain_id, monitor_id, starts_at, ends_at, rrule, created_at`

func scanMaintenance(row interface {
	Scan(dest ...any) error
}) (MaintenanceWindow, error) {
	var w MaintenanceWindow
	err := row.Scan(&w.ID, &w.Title, &w.DomainID, &w.MonitorID, &w.StartsAt, &w.EndsAt, &w.RRule, &w.CreatedAt)
	return w, err
}

func (s *Store) CreateMaintenanceWindow(ctx context.Context, w MaintenanceWindow) (MaintenanceWindow, error) {
	w.ID = id.New("mnt")
	err := s.db.QueryRow(ctx, `
		INSERT INTO maintenance_windows (id, title, domain_id, monitor_id, starts_at, ends_at, rrule)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING created_at`,
		w.ID, w.Title, w.DomainID, w.MonitorID, w.StartsAt, w.EndsAt, w.RRule).Scan(&w.CreatedAt)
	return w, err
}

func (s *Store) ListMaintenanceWindows(ctx context.Context) ([]MaintenanceWindow, error) {
	rows, err := s.db.Query(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows ORDER BY starts_at`)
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
	return out, rows.Err()
}

func (s *Store) DeleteMaintenanceWindow(ctx context.Context, windowID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM maintenance_windows WHERE id = $1`, windowID)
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

// MonitorInMaintenance reports whether any window covering this monitor (or
// its domain) is active at the given time.
func (s *Store) MonitorInMaintenance(ctx context.Context, monitorID string, at time.Time) (bool, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+maintenanceColumns+` FROM maintenance_windows
		WHERE monitor_id = $1 OR domain_id = (SELECT domain_id FROM monitors WHERE id = $1)`, monitorID)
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
