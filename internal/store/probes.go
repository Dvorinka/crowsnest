package store

import (
	"context"
	"time"
)

// Probe is a remote check runner that dials home over WebSocket and
// executes monitors assigned to its region.
type Probe struct {
	Connected   bool      `json:"connected"`
	ID          string    `json:"id"`
	Region      string    `json:"region"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	CreatedAt   time.Time `json:"createdAt"`
	WorkspaceID string    `json:"-"`
}

const probeColumns = `id, region, last_seen_at, created_at, workspace_id`

func scanProbe(row interface {
	Scan(dest ...any) error
}) (Probe, error) {
	var p Probe
	err := row.Scan(&p.ID, &p.Region, &p.LastSeenAt, &p.CreatedAt, &p.WorkspaceID)
	return p, err
}

// UpsertProbe inserts or refreshes a probe's last_seen_at. Probes are
// self-registering: the first connection creates the row, subsequent
// heartbeats update it. Probe registration happens outside the tenancy
// middleware, so the workspace_id column default is used rather than
// requiring a request workspace.
func (s *Store) UpsertProbe(ctx context.Context, id, region string) (Probe, error) {
	var p Probe
	err := s.db.QueryRow(ctx, `
		INSERT INTO probes (id, region, last_seen_at)
		VALUES ($1, $2, now())
		ON CONFLICT (id) DO UPDATE SET region = EXCLUDED.region, last_seen_at = now()
		RETURNING `+probeColumns, id, region).Scan(&p.ID, &p.Region, &p.LastSeenAt, &p.CreatedAt, &p.WorkspaceID)
	return p, err
}

// ListProbes returns all known probes in the request's workspace, newest first.
func (s *Store) ListProbes(ctx context.Context) ([]Probe, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+probeColumns+` FROM probes WHERE workspace_id = $1 ORDER BY last_seen_at DESC`, workspaceID)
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

func (s *Store) DeleteProbe(ctx context.Context, id string) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM probes WHERE id = $1 AND workspace_id = $2`, id, workspaceID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
