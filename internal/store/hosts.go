// Package store contains crowsnest's handwritten pgx queries.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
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

// Host is a registered host running the crowsnest agent (or imported from
// beszel / Proxmox).
type Host struct {
	ID            string
	ProjectID     string
	EntityID      string
	Name          string
	Hostname      string
	Role          string
	Source        string
	SourceID      string
	TokenHash     []byte
	TokenPrefix   string
	Status        string
	OS            string
	Arch          string
	Kernel        string
	Cores         int
	MemoryBytes   int64
	UptimeSeconds int64
	AgentVersion  string
	Region        string
	Labels        json.RawMessage
	LatestMetrics json.RawMessage
	LastSeenAt    sql.NullTime
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type HostInput struct {
	Name     string `json:"name"`
	Hostname string `json:"hostname"`
	Role     string `json:"role"`
	Source   string `json:"source"`
	SourceID string `json:"source_id"`
}

// CreateHost registers a host and returns it together with the plaintext
// agent token the host must present on its WebSocket connection. The token is
// only shown once; its sha256 hash is stored.
func (s *Store) CreateHost(ctx context.Context, projectID string, in HostInput) (*Host, string, error) {
	if projectID == "" {
		var err error
		projectID, err = s.projectFor(ctx)
		if err != nil {
			return nil, "", err
		}
	}
	if in.Name == "" {
		return nil, "", errors.New("host name is required")
	}
	token := randomToken(32)
	prefix := "cht_" + token[:8]
	hash := hashToken(token)
	now := time.Now()
	hostID := id.New("host")
	h := &Host{
		ID:          hostID,
		ProjectID:   projectID,
		EntityID:    hEntityID(hostID),
		Name:        in.Name,
		Hostname:    in.Hostname,
		Role:        in.Role,
		Source:      in.Source,
		SourceID:    in.SourceID,
		TokenHash:   hash,
		TokenPrefix: prefix,
		Status:      "pending",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if in.Source == "" {
		h.Source = "agent"
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO hosts
			(id, project_id, entity_id, name, hostname, role, source, source_id,
			 token_hash, token_prefix, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`, h.ID, h.ProjectID, h.EntityID, h.Name, h.Hostname, h.Role, h.Source, h.SourceID,
		h.TokenHash, h.TokenPrefix, h.Status, now, now)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, "", errors.New("a host with that name already exists in this project")
		}
		return nil, "", err
	}
	return h, token, nil
}

// GetHost returns a single host by id.
func (s *Store) GetHost(ctx context.Context, id string) (*Host, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRow(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE id = $1 AND project_id = $2
	`, id, projectID)
	return scanHost(row)
}

// GetHostByName returns a single host by name within the current project.
func (s *Store) GetHostByName(ctx context.Context, name string) (*Host, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRow(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE name = $1 AND project_id = $2
	`, name, projectID)
	return scanHost(row)
}

// ListHosts returns hosts for the current project, optionally filtered by source.
func (s *Store) ListHosts(ctx context.Context, source string) ([]*Host, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE project_id = $1`
	args := []any{projectID}
	if source != "" {
		query += " AND source = $2"
		args = append(args, source)
	}
	query += " ORDER BY name"
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Host
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// FindHostByToken authenticates an agent by its bearer token and returns the host.
func (s *Store) FindHostByToken(ctx context.Context, token string) (*Host, error) {
	if len(token) < 8 {
		return nil, errors.New("invalid token")
	}
	prefix := "cht_" + token[:8]
	hash := hashToken(token)
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE token_hash = $1 AND token_prefix = $2
	`, hash, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out *Host
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = h
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, ErrNotFound
	}
	return out, nil
}

// HostTokenValid reports whether the host still exists in the current project
// with the hash of this bearer token. Agent writes call it so a rotation made
// by another server process revokes an already open session.
func (s *Store) HostTokenValid(ctx context.Context, id, token string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	if len(token) < 8 {
		return false, nil
	}
	hash := hashToken(token)
	var stored []byte
	err = s.db.QueryRow(ctx, `SELECT token_hash FROM hosts WHERE id = $1 AND project_id = $2`, id, projectID).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(stored, hash) == 1, nil
}

// TouchHost records an agent heartbeat: last_seen_at, status and optional
// latest metrics. A nil metrics payload leaves the previous snapshot intact.
func (s *Store) TouchHost(ctx context.Context, id string, status string, latestMetrics json.RawMessage) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	var tag pgconn.CommandTag
	if latestMetrics == nil {
		tag, err = s.db.Exec(ctx, `
			UPDATE hosts
			SET status = $2, last_seen_at = $3, updated_at = $3
			WHERE id = $1 AND project_id = $4
		`, id, status, now, projectID)
	} else {
		tag, err = s.db.Exec(ctx, `
			UPDATE hosts
			SET status = $2, latest_metrics = $3, last_seen_at = $4, updated_at = $4
			WHERE id = $1 AND project_id = $5
		`, id, status, latestMetrics, now, projectID)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// HostFacts are the machine facts reported with an agent sample.
type HostFacts struct {
	Hostname      string
	OS            string
	Arch          string
	Kernel        string
	Cores         int
	MemoryBytes   int64
	UptimeSeconds int64
	AgentVersion  string
}

// HeartbeatHost records liveness for a connected host without touching its
// latest metrics snapshot.
func (s *Store) HeartbeatHost(ctx context.Context, id string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts
		SET status = 'up', last_seen_at = $2, updated_at = $2
		WHERE id = $1 AND project_id = $3
	`, id, now, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// StoreHostMetrics records a metrics sample together with the host facts.
// Empty or zero facts leave the previously stored value unchanged.
func (s *Store) StoreHostMetrics(ctx context.Context, id string, facts HostFacts, metrics json.RawMessage) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts
		SET status = 'up',
			latest_metrics = $2,
			hostname = CASE WHEN $3 <> '' THEN $3 ELSE hostname END,
			os = CASE WHEN $4 <> '' THEN $4 ELSE os END,
			arch = CASE WHEN $5 <> '' THEN $5 ELSE arch END,
			kernel = CASE WHEN $6 <> '' THEN $6 ELSE kernel END,
			cores = CASE WHEN $7::integer > 0 THEN $7::integer ELSE cores END,
			memory_bytes = CASE WHEN $8::bigint > 0 THEN $8::bigint ELSE memory_bytes END,
			uptime_seconds = $9::bigint,
			agent_version = CASE WHEN $10 <> '' THEN $10 ELSE agent_version END,
			last_seen_at = $11,
			updated_at = $11
		WHERE id = $1 AND project_id = $12
	`, id, metrics, facts.Hostname, facts.OS, facts.Arch, facts.Kernel, facts.Cores,
		facts.MemoryBytes, facts.UptimeSeconds, facts.AgentVersion, now, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetHostInterval records the interval a host agent reports, used by the
// silent-host sweep.
func (s *Store) SetHostInterval(ctx context.Context, id string, seconds int) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if seconds <= 0 {
		seconds = 10
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts SET interval_seconds = $2, updated_at = now()
		WHERE id = $1 AND project_id = $3
	`, id, seconds, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkSilentHostsDown marks every up host whose last heartbeat is older than
// three reported intervals, with a floor of 60 seconds. The scheduler worker
// calls it across all projects.
func (s *Store) MarkSilentHostsDown(ctx context.Context) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts
		SET status = 'down', updated_at = now()
		WHERE status = 'up'
			AND last_seen_at IS NOT NULL
			AND last_seen_at < now() - make_interval(secs => GREATEST(60, interval_seconds * 3))
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// HostPatch contains the mutable fields of a host.
type HostPatch struct {
	Name   *string          `json:"name,omitempty"`
	Role   *string          `json:"role,omitempty"`
	Region *string          `json:"region,omitempty"`
	Labels *json.RawMessage `json:"labels,omitempty"`
}

// UpdateHost updates mutable fields on a host.
func (s *Store) UpdateHost(ctx context.Context, id string, in HostPatch) (*Host, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	set := []string{"updated_at = $3"}
	args := []any{id, projectID, now}
	paramIdx := 3
	if in.Name != nil {
		paramIdx++
		set = append(set, fmt.Sprintf("name = $%d", paramIdx))
		args = append(args, *in.Name)
	}
	if in.Role != nil {
		paramIdx++
		set = append(set, fmt.Sprintf("role = $%d", paramIdx))
		args = append(args, *in.Role)
	}
	if in.Region != nil {
		paramIdx++
		set = append(set, fmt.Sprintf("region = $%d", paramIdx))
		args = append(args, *in.Region)
	}
	if in.Labels != nil {
		paramIdx++
		set = append(set, fmt.Sprintf("labels = $%d", paramIdx))
		args = append(args, *in.Labels)
	}
	query := `UPDATE hosts SET ` + strings.Join(set, ", ") + ` WHERE id = $1 AND project_id = $2 RETURNING id, project_id, entity_id, name, hostname, role, source, source_id, token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes, uptime_seconds, agent_version, region, labels, latest_metrics, last_seen_at, created_at, updated_at`
	row := s.db.QueryRow(ctx, query, args...)
	return scanHost(row)
}

// DeleteHost removes a host registration.
func (s *Store) DeleteHost(ctx context.Context, id string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM hosts WHERE id = $1 AND project_id = $2`, id, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RotateHostToken generates a new agent token for a host and returns the
// updated host together with the plaintext token (shown once).
func (s *Store) RotateHostToken(ctx context.Context, id string) (*Host, string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, "", err
	}
	token := randomToken(32)
	prefix := "cht_" + token[:8]
	hash := hashToken(token)
	now := time.Now()
	_, err = s.db.Exec(ctx, `
		UPDATE hosts
		SET token_hash = $2, token_prefix = $3, updated_at = $4
		WHERE id = $1 AND project_id = $5
	`, id, hash, prefix, now, projectID)
	if err != nil {
		return nil, "", err
	}
	host, err := s.GetHost(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return host, token, nil
}

// hEntityID returns a deterministic entity id for the host.
func hEntityID(hostID string) string {
	return "ent_host_" + hostID
}

// hContainerEntityID returns a deterministic entity id for a host container.
func hContainerEntityID(hostID, containerID string) string {
	return "ent_ctr_" + hostID + "_" + containerID
}

// HostContainer is a container reported by a host agent.
type HostContainer struct {
	ID            string
	ProjectID     string
	EntityID      string
	HostID        string
	ContainerID   string
	Name          string
	Image         string
	Runtime       string
	State         string
	Health        string
	Restarts      int
	CPUPct        float64
	MemBytes      int64
	MemLimitBytes int64
	NetRxBPS      float64
	NetTxBPS      float64
	BlockReadBPS  float64
	BlockWriteBPS float64
	Labels        json.RawMessage
	LastSeenAt    time.Time
}

// UpsertHostContainer inserts or refreshes a container reported by a host.
func (s *Store) UpsertHostContainer(ctx context.Context, hostID string, c HostContainerInput) (*HostContainer, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	containerID := c.ContainerID
	if containerID == "" {
		containerID = c.Name
	}
	now := time.Now()
	entityID := hContainerEntityID(hostID, containerID)
	labels, _ := json.Marshal(c.Labels)
	_, err = s.db.Exec(ctx, `
		INSERT INTO host_containers
			(id, project_id, host_id, entity_id, container_id, name, image, runtime, state, health,
			 restarts, cpu_percent, memory_bytes, memory_limit_bytes, net_rx_bytes_per_sec,
			 net_tx_bytes_per_sec, block_read_bytes_per_sec, block_write_bytes_per_sec, labels,
			 last_seen_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		ON CONFLICT (host_id, container_id) DO UPDATE SET
			name = EXCLUDED.name,
			image = EXCLUDED.image,
			runtime = EXCLUDED.runtime,
			state = EXCLUDED.state,
			health = EXCLUDED.health,
			restarts = EXCLUDED.restarts,
			cpu_percent = EXCLUDED.cpu_percent,
			memory_bytes = EXCLUDED.memory_bytes,
			memory_limit_bytes = EXCLUDED.memory_limit_bytes,
			net_rx_bytes_per_sec = EXCLUDED.net_rx_bytes_per_sec,
			net_tx_bytes_per_sec = EXCLUDED.net_tx_bytes_per_sec,
			block_read_bytes_per_sec = EXCLUDED.block_read_bytes_per_sec,
			block_write_bytes_per_sec = EXCLUDED.block_write_bytes_per_sec,
			labels = EXCLUDED.labels,
			last_seen_at = EXCLUDED.last_seen_at
	`, id.New("hc"), projectID, hostID, entityID, containerID, c.Name, c.Image, c.Runtime, c.State, c.Health,
		c.Restarts, c.CPUPct, c.MemBytes, c.MemLimit, c.NetRxBPS, c.NetTxBPS, c.BlockRdBPS, c.BlockWrBPS,
		json.RawMessage(labels), now)
	if err != nil {
		return nil, err
	}
	return s.GetHostContainer(ctx, hostID, containerID)
}

// HostContainerInput holds the fields needed to upsert a host container.
type HostContainerInput struct {
	ContainerID string            `json:"containerId"`
	Name        string            `json:"name"`
	Image       string            `json:"image"`
	Runtime     string            `json:"runtime"`
	State       string            `json:"state"`
	Health      string            `json:"health"`
	Restarts    int               `json:"restarts"`
	CPUPct      float64           `json:"cpuPct"`
	MemBytes    uint64            `json:"memBytes"`
	MemLimit    uint64            `json:"memLimit"`
	NetRxBPS    float64           `json:"netRxBPS"`
	NetTxBPS    float64           `json:"netTxBPS"`
	BlockRdBPS  float64           `json:"blockRdBPS"`
	BlockWrBPS  float64           `json:"blockWrBPS"`
	Labels      map[string]string `json:"labels,omitempty"`
}

// ExpireHostContainers removes containers last seen before the cutoff and
// their entities, so containers that stop reporting disappear from the Hosts
// page instead of lingering forever. Links to the container cascade with it.
func (s *Store) ExpireHostContainers(ctx context.Context, hostID string, before time.Time) (int, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT entity_id FROM host_containers WHERE host_id = $1 AND project_id = $2 AND last_seen_at < $3`, hostID, projectID, before)
	if err != nil {
		return 0, err
	}
	var entityIDs []string
	for rows.Next() {
		var entityID string
		if err := rows.Scan(&entityID); err != nil {
			rows.Close()
			return 0, err
		}
		if entityID != "" {
			entityIDs = append(entityIDs, entityID)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(entityIDs) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM entities WHERE project_id = $1 AND id = ANY($2)`, projectID, entityIDs); err != nil {
			return 0, err
		}
	}
	tag, err := tx.Exec(ctx, `DELETE FROM host_containers WHERE host_id = $1 AND project_id = $2 AND last_seen_at < $3`, hostID, projectID, before)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// GetHostContainer returns a single container by host and container id.
func (s *Store) GetHostContainer(ctx context.Context, hostID, containerID string) (*HostContainer, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	row := s.db.QueryRow(ctx, `
		SELECT id, project_id, host_id, entity_id, container_id, name, image, runtime, state, health,
			restarts, cpu_percent, memory_bytes, memory_limit_bytes, net_rx_bytes_per_sec,
			net_tx_bytes_per_sec, block_read_bytes_per_sec, block_write_bytes_per_sec, labels,
			last_seen_at
		FROM host_containers WHERE host_id = $1 AND container_id = $2 AND project_id = $3
	`, hostID, containerID, projectID)
	return scanHostContainer(row)
}

// ListHostContainers returns containers for a host.
// HostContainerCounts returns the number of container rows per host in the
// resolved project in one grouped query, avoiding a per-host lookup on lists.
func (s *Store) HostContainerCounts(ctx context.Context) (map[string]int, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT host_id, count(*) FROM host_containers
		WHERE project_id = $1 GROUP BY host_id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var hostID string
		var n int
		if err := rows.Scan(&hostID, &n); err != nil {
			return nil, err
		}
		out[hostID] = n
	}
	return out, rows.Err()
}

func (s *Store) ListHostContainers(ctx context.Context, hostID string) ([]*HostContainer, error) {
	if hostID == "" {
		return nil, ErrInvalid
	}
	return s.ListProjectContainers(ctx, hostID, "")
}

// ListProjectContainers lists containers in host/name order, optionally
// filtering by host and state. Require the parent and child project to agree.
func (s *Store) ListProjectContainers(ctx context.Context, hostID, state string) ([]*HostContainer, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT c.id, c.project_id, c.host_id, c.entity_id, c.container_id, c.name, c.image, c.runtime, c.state, c.health,
			c.restarts, c.cpu_percent, c.memory_bytes, c.memory_limit_bytes, c.net_rx_bytes_per_sec,
			c.net_tx_bytes_per_sec, c.block_read_bytes_per_sec, c.block_write_bytes_per_sec, c.labels,
			c.last_seen_at
		FROM host_containers c JOIN hosts h ON h.id = c.host_id AND h.project_id = c.project_id
		WHERE c.project_id = $1 AND ($2 = '' OR c.host_id = $2) AND ($3 = '' OR c.state = $3)
		ORDER BY h.name, c.name, c.id`, projectID, hostID, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*HostContainer
	for rows.Next() {
		c, err := scanHostContainer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanHostContainer(scanner interface {
	Scan(...any) error
}) (*HostContainer, error) {
	var c HostContainer
	var labels sql.NullString
	var lastSeen time.Time
	err := scanner.Scan(
		&c.ID, &c.ProjectID, &c.HostID, &c.EntityID, &c.ContainerID, &c.Name, &c.Image, &c.Runtime,
		&c.State, &c.Health, &c.Restarts, &c.CPUPct, &c.MemBytes, &c.MemLimitBytes, &c.NetRxBPS,
		&c.NetTxBPS, &c.BlockReadBPS, &c.BlockWriteBPS, &labels, &lastSeen,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if labels.Valid {
		c.Labels = json.RawMessage(labels.String)
	}
	c.LastSeenAt = lastSeen
	return &c, nil
}

func randomToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func scanHost(scanner interface {
	Scan(...any) error
}) (*Host, error) {
	var h Host
	var lastSeen sql.NullTime
	var os, arch, kernel, agentVersion, region sql.NullString
	var cores, memoryBytes, uptimeSeconds sql.NullInt64
	var labels, latestMetrics sql.NullString
	err := scanner.Scan(
		&h.ID, &h.ProjectID, &h.EntityID, &h.Name, &h.Hostname, &h.Role, &h.Source, &h.SourceID,
		&h.TokenHash, &h.TokenPrefix, &h.Status, &os, &arch, &kernel, &cores, &memoryBytes,
		&uptimeSeconds, &agentVersion, &region, &labels, &latestMetrics, &lastSeen, &h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	h.OS = os.String
	h.Arch = arch.String
	h.Kernel = kernel.String
	if cores.Valid {
		h.Cores = int(cores.Int64)
	}
	if memoryBytes.Valid {
		h.MemoryBytes = memoryBytes.Int64
	}
	if uptimeSeconds.Valid {
		h.UptimeSeconds = uptimeSeconds.Int64
	}
	h.AgentVersion = agentVersion.String
	h.Region = region.String
	if labels.Valid {
		h.Labels = json.RawMessage(labels.String)
	}
	if latestMetrics.Valid {
		h.LatestMetrics = json.RawMessage(latestMetrics.String)
	}
	h.LastSeenAt = lastSeen
	return &h, nil
}
