package store

import (
	"context"
	"time"
)

// Probe is a remote check runner that dials home over WebSocket and
// executes monitors assigned to its region.
type Probe struct {
	ID         string    `json:"id"`
	Region     string    `json:"region"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

const probeColumns = `id, region, last_seen_at, created_at`

func scanProbe(row interface {
	Scan(dest ...any) error
}) (Probe, error) {
	var p Probe
	err := row.Scan(&p.ID, &p.Region, &p.LastSeenAt, &p.CreatedAt)
	return p, err
}

// UpsertProbe inserts or refreshes a probe's last_seen_at. Probes are
// self-registering: the first connection creates the row, subsequent
// heartbeats update it.
func (s *Store) UpsertProbe(ctx context.Context, id, region string) (Probe, error) {
	var p Probe
	err := s.db.QueryRow(ctx, `
		INSERT INTO probes (id, region, last_seen_at)
		VALUES ($1, $2, now())
		ON CONFLICT (id) DO UPDATE SET region = EXCLUDED.region, last_seen_at = now()
		RETURNING `+probeColumns, id, region).Scan(&p.ID, &p.Region, &p.LastSeenAt, &p.CreatedAt)
	return p, err
}

// ListProbes returns all known probes, newest first.
func (s *Store) ListProbes(ctx context.Context) ([]Probe, error) {
	rows, err := s.db.Query(ctx, `SELECT `+probeColumns+` FROM probes ORDER BY last_seen_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Probe{}
	for rows.Next() {
		p, err := scanProbe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProbeByRegion returns active probes in a region (seen within the TTL).
func (s *Store) ProbeByRegion(ctx context.Context, region string, ttl time.Duration) ([]Probe, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+probeColumns+` FROM probes
		WHERE region = $1 AND last_seen_at > now() - $2 * interval '1 second'`, region, int(ttl.Seconds()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Probe{}
	for rows.Next() {
		p, err := scanProbe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteProbe removes a probe record.
func (s *Store) DeleteProbe(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM probes WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
