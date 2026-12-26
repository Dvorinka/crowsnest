package store

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/proxmox"
)

// ProxmoxConnection is one project-scoped Proxmox VE connection. Token
// values are never stored: MonitorTokenEnv and ActionTokenEnv are server-side
// environment variable names resolved by the worker at poll/action time.
type ProxmoxConnection struct {
	ID                  string     `json:"id"`
	ProjectID           string     `json:"projectId"`
	WorkspaceID         string     `json:"-"`
	Name                string     `json:"name"`
	Origin              string     `json:"origin"`
	MonitorTokenEnv     string     `json:"monitorTokenEnv"`
	ActionTokenEnv      string     `json:"actionTokenEnv,omitempty"`
	CACertPEM           string     `json:"caCertPem,omitempty"`
	AllowedVMIDs        []int      `json:"allowedVmids"`
	AllowedPool         string     `json:"allowedPool,omitempty"`
	ActionsEnabled      bool       `json:"actionsEnabled"`
	AllowedActions      []string   `json:"allowedActions,omitempty"`
	ActionGuestVMIDs    []int      `json:"actionGuestVmids,omitempty"`
	PollIntervalSeconds int        `json:"pollIntervalSeconds"`
	LastPollAt          *time.Time `json:"lastPollAt,omitempty"`
	LastError           string     `json:"lastError,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

// ProxmoxGuest is one discovered LXC guest. Identity is connection + kind +
// vmid; node can change across migrations. Retired rows preserve history but
// clear host/entity links so a recreated vmid needs verification again.
type ProxmoxGuest struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"projectId"`
	ConnectionID   string     `json:"connectionId"`
	HostID         *string    `json:"hostId,omitempty"`
	EntityID       string     `json:"entityId,omitempty"`
	Kind           string     `json:"kind"`
	VMID           int        `json:"vmid"`
	Name           string     `json:"name"`
	Node           string     `json:"node"`
	Status         string     `json:"status"`
	CPUs           float64    `json:"cpus"`
	CPURatio       float64    `json:"cpuRatio"`
	MemoryBytes    int64      `json:"memoryBytes"`
	MaxMemoryBytes int64      `json:"maxMemoryBytes"`
	SwapBytes      int64      `json:"swapBytes"`
	MaxSwapBytes   int64      `json:"maxSwapBytes"`
	DiskBytes      int64      `json:"diskBytes"`
	MaxDiskBytes   int64      `json:"maxDiskBytes"`
	DiskScope      string     `json:"diskScope"`
	NetInRate      *float64   `json:"netInRate,omitempty"`
	NetOutRate     *float64   `json:"netOutRate,omitempty"`
	DiskReadRate   *float64   `json:"diskReadRate,omitempty"`
	DiskWriteRate  *float64   `json:"diskWriteRate,omitempty"`
	UptimeSeconds  int64      `json:"uptimeSeconds"`
	LastSampleAt   *time.Time `json:"lastSampleAt,omitempty"`
	RetiredAt      *time.Time `json:"retiredAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	// AvailableActions is computed server-side for the API; it is not stored.
	AvailableActions []string `json:"availableActions,omitempty"`
}

// ProxmoxGuestUpsert is one discovered guest from cluster/resources.
type ProxmoxGuestUpsert struct {
	VMID           int
	Name           string
	Node           string
	Status         string
	CPUs           int
	MaxMemoryBytes int64
	MaxDiskBytes   int64
}

// ProxmoxGuestSampleUpdate carries one direct status poll observation.
type ProxmoxGuestSampleUpdate struct {
	Status         string
	CPUs           float64
	CPURatio       float64
	MemoryBytes    int64
	MaxMemoryBytes int64
	SwapBytes      int64
	MaxSwapBytes   int64
	DiskBytes      int64
	MaxDiskBytes   int64
	DiskScope      string
	NetInRate      *float64
	NetOutRate     *float64
	DiskReadRate   *float64
	DiskWriteRate  *float64
	UptimeSeconds  int64
	LastSampleAt   time.Time
}

const proxmoxConnectionColumns = `id, project_id, name, origin, monitor_token_env, action_token_env,
	ca_cert_pem, allowed_vmids, allowed_pool, actions_enabled, allowed_actions, action_guest_vmids,
	poll_interval_seconds, last_poll_at, last_error, created_at, updated_at`

var envVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func int32sToInts(in []int32) []int {
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}

func intsToInt32s(in []int) []int32 {
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}

func scanProxmoxConnection(row interface{ Scan(...any) error }, extra ...any) (ProxmoxConnection, error) {
	var c ProxmoxConnection
	var allowed, actionVMIDs []int32
	dest := []any{&c.ID, &c.ProjectID, &c.Name, &c.Origin, &c.MonitorTokenEnv, &c.ActionTokenEnv,
		&c.CACertPEM, &allowed, &c.AllowedPool, &c.ActionsEnabled, &c.AllowedActions, &actionVMIDs,
		&c.PollIntervalSeconds, &c.LastPollAt, &c.LastError, &c.CreatedAt, &c.UpdatedAt}
	dest = append(dest, extra...)
	err := row.Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProxmoxConnection{}, ErrNotFound
	}
	if err != nil {
		return ProxmoxConnection{}, err
	}
	c.AllowedVMIDs = int32sToInts(allowed)
	c.ActionGuestVMIDs = int32sToInts(actionVMIDs)
	if c.AllowedVMIDs == nil {
		c.AllowedVMIDs = []int{}
	}
	if c.AllowedActions == nil {
		c.AllowedActions = []string{}
	}
	if c.ActionGuestVMIDs == nil {
		c.ActionGuestVMIDs = []int{}
	}
	return c, nil
}

func validateProxmoxConnection(c *ProxmoxConnection) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > 120 {
		return ErrInvalid
	}
	origin, err := proxmox.ValidateOrigin(c.Origin)
	if err != nil {
		return ErrInvalid
	}
	c.Origin = origin
	c.MonitorTokenEnv = strings.TrimSpace(c.MonitorTokenEnv)
	if !envVarNamePattern.MatchString(c.MonitorTokenEnv) {
		return ErrInvalid
	}
	c.ActionTokenEnv = strings.TrimSpace(c.ActionTokenEnv)
	if c.ActionTokenEnv != "" && !envVarNamePattern.MatchString(c.ActionTokenEnv) {
		return ErrInvalid
	}
	if c.ActionTokenEnv != "" && c.ActionTokenEnv == c.MonitorTokenEnv {
		return ErrInvalid
	}
	if c.ActionsEnabled && c.ActionTokenEnv == "" {
		return ErrInvalid
	}
	if len(c.CACertPEM) > 64<<10 {
		return ErrInvalid
	}
	c.AllowedPool = strings.TrimSpace(c.AllowedPool)
	if utf8.RuneCountInString(c.AllowedPool) > 120 {
		return ErrInvalid
	}
	for _, vmid := range c.AllowedVMIDs {
		if vmid <= 0 || vmid > 999999999 {
			return ErrInvalid
		}
	}
	for _, vmid := range c.ActionGuestVMIDs {
		if vmid <= 0 || vmid > 999999999 {
			return ErrInvalid
		}
	}
	for _, action := range c.AllowedActions {
		switch action {
		case "start", "shutdown", "reboot":
		default:
			return ErrInvalid
		}
	}
	if c.PollIntervalSeconds == 0 {
		c.PollIntervalSeconds = 30
	}
	if c.PollIntervalSeconds < 10 || c.PollIntervalSeconds > 3600 {
		return ErrInvalid
	}
	return nil
}

// CreateProxmoxConnection stores a validated connection for the current
// project.
func (s *Store) CreateProxmoxConnection(ctx context.Context, c ProxmoxConnection) (ProxmoxConnection, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxConnection{}, err
	}
	if err := validateProxmoxConnection(&c); err != nil {
		return ProxmoxConnection{}, err
	}
	c.ID = id.New("pxc")
	c.ProjectID = projectID
	if c.AllowedVMIDs == nil {
		c.AllowedVMIDs = []int{}
	}
	if c.AllowedActions == nil {
		c.AllowedActions = []string{}
	}
	if c.ActionGuestVMIDs == nil {
		c.ActionGuestVMIDs = []int{}
	}
	row := s.db.QueryRow(ctx, `
		INSERT INTO proxmox_connections
			(id, project_id, name, origin, monitor_token_env, action_token_env, ca_cert_pem,
			 allowed_vmids, allowed_pool, actions_enabled, allowed_actions, action_guest_vmids, poll_interval_seconds)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::integer[],$9,$10,$11::text[],$12::integer[],$13)
		RETURNING `+proxmoxConnectionColumns,
		c.ID, projectID, c.Name, c.Origin, c.MonitorTokenEnv, c.ActionTokenEnv, c.CACertPEM,
		intsToInt32s(c.AllowedVMIDs), c.AllowedPool, c.ActionsEnabled, c.AllowedActions,
		intsToInt32s(c.ActionGuestVMIDs), c.PollIntervalSeconds)
	created, err := scanProxmoxConnection(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ProxmoxConnection{}, ErrExists
		}
		return ProxmoxConnection{}, err
	}
	return created, nil
}

// ListProxmoxConnections returns connections for the current project.
func (s *Store) ListProxmoxConnections(ctx context.Context) ([]ProxmoxConnection, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+proxmoxConnectionColumns+` FROM proxmox_connections WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProxmoxConnection{}
	for rows.Next() {
		c, err := scanProxmoxConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListAllProxmoxConnections returns every project's connections with their
// workspace id. It is for the internal poller worker, which resolves
// credentials and writes project-scoped series per connection; it must not be
// exposed through a project-scoped API route.
func (s *Store) ListAllProxmoxConnections(ctx context.Context) ([]ProxmoxConnection, error) {
	rows, err := s.db.Query(ctx, `SELECT c.id, c.project_id, c.name, c.origin, c.monitor_token_env,
		c.action_token_env, c.ca_cert_pem, c.allowed_vmids, c.allowed_pool, c.actions_enabled,
		c.allowed_actions, c.action_guest_vmids, c.poll_interval_seconds, c.last_poll_at,
		c.last_error, c.created_at, c.updated_at, p.workspace_id
		FROM proxmox_connections c
		JOIN project p ON p.id = c.project_id
		JOIN project_module pm ON pm.project_id = p.id AND pm.module = 'hosts' AND pm.enabled
		ORDER BY c.project_id, c.name, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProxmoxConnection{}
	for rows.Next() {
		var c ProxmoxConnection
		var allowed, actionVMIDs []int32
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Name, &c.Origin, &c.MonitorTokenEnv, &c.ActionTokenEnv,
			&c.CACertPEM, &allowed, &c.AllowedPool, &c.ActionsEnabled, &c.AllowedActions, &actionVMIDs,
			&c.PollIntervalSeconds, &c.LastPollAt, &c.LastError, &c.CreatedAt, &c.UpdatedAt, &c.WorkspaceID); err != nil {
			return nil, err
		}
		c.AllowedVMIDs = int32sToInts(allowed)
		c.ActionGuestVMIDs = int32sToInts(actionVMIDs)
		if c.AllowedVMIDs == nil {
			c.AllowedVMIDs = []int{}
		}
		if c.AllowedActions == nil {
			c.AllowedActions = []string{}
		}
		if c.ActionGuestVMIDs == nil {
			c.ActionGuestVMIDs = []int{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetProxmoxConnection loads one connection by id in the current project.
func (s *Store) GetProxmoxConnection(ctx context.Context, connectionID string) (ProxmoxConnection, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxConnection{}, err
	}
	return scanProxmoxConnection(s.db.QueryRow(ctx, `SELECT `+proxmoxConnectionColumns+` FROM proxmox_connections WHERE id = $1 AND project_id = $2`, connectionID, projectID))
}

// UpdateProxmoxConnection replaces connection configuration while preserving
// id, project, poll history and timestamps managed by the store.
func (s *Store) UpdateProxmoxConnection(ctx context.Context, connectionID string, c ProxmoxConnection) (ProxmoxConnection, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxConnection{}, err
	}
	if err := validateProxmoxConnection(&c); err != nil {
		return ProxmoxConnection{}, err
	}
	if c.AllowedVMIDs == nil {
		c.AllowedVMIDs = []int{}
	}
	if c.AllowedActions == nil {
		c.AllowedActions = []string{}
	}
	if c.ActionGuestVMIDs == nil {
		c.ActionGuestVMIDs = []int{}
	}
	row := s.db.QueryRow(ctx, `
		UPDATE proxmox_connections SET
			name = $3, origin = $4, monitor_token_env = $5, action_token_env = $6, ca_cert_pem = $7,
			allowed_vmids = $8::integer[], allowed_pool = $9, actions_enabled = $10,
			allowed_actions = $11::text[], action_guest_vmids = $12::integer[],
			poll_interval_seconds = $13, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+proxmoxConnectionColumns,
		connectionID, projectID, c.Name, c.Origin, c.MonitorTokenEnv, c.ActionTokenEnv, c.CACertPEM,
		intsToInt32s(c.AllowedVMIDs), c.AllowedPool, c.ActionsEnabled, c.AllowedActions,
		intsToInt32s(c.ActionGuestVMIDs), c.PollIntervalSeconds)
	updated, err := scanProxmoxConnection(row)
	if errors.Is(err, ErrNotFound) {
		return ProxmoxConnection{}, ErrNotFound
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ProxmoxConnection{}, ErrExists
		}
		return ProxmoxConnection{}, err
	}
	return updated, nil
}

// DeleteProxmoxConnection removes a connection and its discovered guests.
func (s *Store) DeleteProxmoxConnection(ctx context.Context, connectionID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM proxmox_connections WHERE id = $1 AND project_id = $2`, connectionID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM hosts WHERE project_id = $1 AND source = 'proxmox' AND starts_with(source_id, $2)`, projectID, connectionID+":"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateProxmoxPollResult records a poll outcome. A successful poll advances
// last_poll_at and clears last_error; a failure keeps the last success time
// and stores a bounded safe error message.
func (s *Store) UpdateProxmoxPollResult(ctx context.Context, connectionID string, at time.Time, lastError string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	lastError = strings.TrimSpace(lastError)
	if utf8.RuneCountInString(lastError) > 500 {
		runes := []rune(lastError)
		lastError = string(runes[:500])
	}
	var tag pgconn.CommandTag
	if lastError == "" {
		tag, err = s.db.Exec(ctx, `UPDATE proxmox_connections SET last_poll_at = $3, last_error = '' WHERE id = $1 AND project_id = $2`, connectionID, projectID, at.UTC())
	} else {
		tag, err = s.db.Exec(ctx, `UPDATE proxmox_connections SET last_error = $3 WHERE id = $1 AND project_id = $2`, connectionID, projectID, lastError)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const proxmoxGuestColumns = `id, project_id, connection_id, host_id, entity_id, kind, vmid, name, node, status,
	cpus, cpu_ratio, memory_bytes, max_memory_bytes, swap_bytes, max_swap_bytes, disk_bytes, max_disk_bytes,
	disk_scope, net_in_rate, net_out_rate, disk_read_rate, disk_write_rate, uptime_seconds,
	last_sample_at, retired_at, created_at, updated_at`

func scanProxmoxGuest(row interface{ Scan(...any) error }) (ProxmoxGuest, error) {
	var g ProxmoxGuest
	err := row.Scan(&g.ID, &g.ProjectID, &g.ConnectionID, &g.HostID, &g.EntityID, &g.Kind, &g.VMID,
		&g.Name, &g.Node, &g.Status, &g.CPUs, &g.CPURatio, &g.MemoryBytes, &g.MaxMemoryBytes,
		&g.SwapBytes, &g.MaxSwapBytes, &g.DiskBytes, &g.MaxDiskBytes, &g.DiskScope,
		&g.NetInRate, &g.NetOutRate, &g.DiskReadRate, &g.DiskWriteRate, &g.UptimeSeconds,
		&g.LastSampleAt, &g.RetiredAt, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProxmoxGuest{}, ErrNotFound
	}
	return g, err
}

func proxmoxGuestStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "stopped", "unavailable", "stale", "retired":
		return strings.ToLower(strings.TrimSpace(status))
	default:
		return "unknown"
	}
}

// SyncProxmoxGuests reconciles discovered LXC inventory for one connection.
// Missing guests become retired and lose host/entity links; a rediscovered
// retired vmid is reactivated without links so operators verify it again.
func (s *Store) SyncProxmoxGuests(ctx context.Context, connectionID string, items []ProxmoxGuestUpsert) (created, updated, retired int, err error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	if connectionID == "" {
		return 0, 0, 0, ErrInvalid
	}
	for _, it := range items {
		if it.VMID <= 0 || it.VMID > 999999999 || strings.TrimSpace(it.Node) == "" {
			return 0, 0, 0, ErrInvalid
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM proxmox_connections WHERE id = $1 AND project_id = $2)`, connectionID, projectID).Scan(&exists); err != nil {
		return 0, 0, 0, err
	}
	if !exists {
		return 0, 0, 0, ErrNotFound
	}
	type existingGuest struct {
		id      string
		status  string
		retired bool
		hostID  *string
	}
	existing := map[int]existingGuest{}
	rows, err := tx.Query(ctx, `SELECT id, vmid, status, retired_at IS NOT NULL, host_id FROM proxmox_guests WHERE connection_id = $1 AND kind = 'lxc' FOR UPDATE`, connectionID)
	if err != nil {
		return 0, 0, 0, err
	}
	for rows.Next() {
		var g existingGuest
		var vmid int
		if err := rows.Scan(&g.id, &vmid, &g.status, &g.retired, &g.hostID); err != nil {
			rows.Close()
			return 0, 0, 0, err
		}
		existing[vmid] = g
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, 0, err
	}
	rows.Close()

	seen := map[int]bool{}
	for _, it := range items {
		if seen[it.VMID] {
			continue
		}
		seen[it.VMID] = true
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = "lxc-" + strconv.Itoa(it.VMID)
		}
		status := proxmoxGuestStatus(it.Status)
		if status != "running" && status != "stopped" {
			status = "unknown"
		}
		cur, ok := existing[it.VMID]
		if !ok {
			if _, err := tx.Exec(ctx, `
				INSERT INTO proxmox_guests
					(id, project_id, connection_id, kind, vmid, name, node, status, cpus, max_memory_bytes, max_disk_bytes)
				VALUES ($1, $2, $3, 'lxc', $4, $5, $6, $7, $8, $9, $10)`,
				id.New("pxg"), projectID, connectionID, it.VMID, name, strings.TrimSpace(it.Node), status,
				float64(max(it.CPUs, 0)), max(it.MaxMemoryBytes, 0), max(it.MaxDiskBytes, 0)); err != nil {
				return 0, 0, 0, err
			}
			created++
			continue
		}
		if cur.status == "retired" || cur.retired {
			if _, err := tx.Exec(ctx, `
				UPDATE proxmox_guests SET name = $2, node = $3, status = $4, cpus = $5,
					max_memory_bytes = $6, max_disk_bytes = $7, retired_at = NULL,
					host_id = NULL, entity_id = '', updated_at = now()
				WHERE id = $1`,
				cur.id, name, strings.TrimSpace(it.Node), status, float64(max(it.CPUs, 0)),
				max(it.MaxMemoryBytes, 0), max(it.MaxDiskBytes, 0)); err != nil {
				return 0, 0, 0, err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE proxmox_guests SET name = $2, node = $3, status = $4, cpus = $5,
					max_memory_bytes = $6, max_disk_bytes = $7, updated_at = now()
				WHERE id = $1`,
				cur.id, name, strings.TrimSpace(it.Node), status, float64(max(it.CPUs, 0)),
				max(it.MaxMemoryBytes, 0), max(it.MaxDiskBytes, 0)); err != nil {
				return 0, 0, 0, err
			}
		}
		updated++
	}
	for vmid, cur := range existing {
		if seen[vmid] || cur.status == "retired" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			UPDATE proxmox_guests SET status = 'retired', retired_at = now(),
				host_id = NULL, entity_id = '', updated_at = now()
			WHERE id = $1`, cur.id); err != nil {
			return 0, 0, 0, err
		}
		if cur.hostID != nil && *cur.hostID != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM hosts WHERE id = $1 AND project_id = $2`, *cur.hostID, projectID); err != nil {
				return 0, 0, 0, err
			}
		}
		retired++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, 0, err
	}
	return created, updated, retired, nil
}

// UpdateProxmoxGuestSample stores direct status metrics for an active guest.
func (s *Store) UpdateProxmoxGuestSample(ctx context.Context, connectionID string, vmid int, in ProxmoxGuestSampleUpdate) (ProxmoxGuest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxGuest{}, err
	}
	status := proxmoxGuestStatus(in.Status)
	if status != "running" && status != "stopped" && status != "unavailable" && status != "stale" {
		return ProxmoxGuest{}, ErrInvalid
	}
	if in.DiskScope == "" {
		in.DiskScope = "rootfs"
	}
	if in.LastSampleAt.IsZero() {
		in.LastSampleAt = time.Now().UTC()
	}
	return scanProxmoxGuest(s.db.QueryRow(ctx, `
		UPDATE proxmox_guests SET status = $3, cpus = $4, cpu_ratio = $5,
			memory_bytes = $6, max_memory_bytes = $7, swap_bytes = $8, max_swap_bytes = $9,
			disk_bytes = $10, max_disk_bytes = $11, disk_scope = $12,
			net_in_rate = $13, net_out_rate = $14, disk_read_rate = $15, disk_write_rate = $16,
			uptime_seconds = $17, last_sample_at = $18, updated_at = now()
		WHERE project_id = $1 AND connection_id = $19 AND kind = 'lxc' AND vmid = $2 AND status <> 'retired'
		RETURNING `+proxmoxGuestColumns,
		projectID, vmid, status, in.CPUs, in.CPURatio, max(in.MemoryBytes, 0), max(in.MaxMemoryBytes, 0),
		max(in.SwapBytes, 0), max(in.MaxSwapBytes, 0), max(in.DiskBytes, 0), max(in.MaxDiskBytes, 0),
		in.DiskScope, in.NetInRate, in.NetOutRate, in.DiskReadRate, in.DiskWriteRate,
		max(in.UptimeSeconds, 0), in.LastSampleAt.UTC(), connectionID))
}

// MarkProxmoxGuestState changes a guest's availability without discarding its
// last successful sample timestamp or values.
func (s *Store) MarkProxmoxGuestState(ctx context.Context, connectionID string, vmid int, status string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	status = proxmoxGuestStatus(status)
	if status != "unavailable" && status != "stale" && status != "unknown" {
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE proxmox_guests SET status = $3, updated_at = now()
		WHERE project_id = $1 AND connection_id = $4 AND kind = 'lxc' AND vmid = $2 AND status <> 'retired'`,
		projectID, vmid, status, connectionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetProxmoxGuest loads one guest by id in the current project.
func (s *Store) GetProxmoxGuest(ctx context.Context, guestID string) (ProxmoxGuest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxGuest{}, err
	}
	return scanProxmoxGuest(s.db.QueryRow(ctx, `SELECT `+proxmoxGuestColumns+` FROM proxmox_guests WHERE id = $1 AND project_id = $2`, guestID, projectID))
}

// ListProxmoxGuests lists discovered guests for the project, optionally
// narrowed to one connection.
func (s *Store) ListProxmoxGuests(ctx context.Context, connectionID string) ([]ProxmoxGuest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+proxmoxGuestColumns+` FROM proxmox_guests
		WHERE project_id = $1 AND ($2 = '' OR connection_id = $2)
		ORDER BY connection_id, vmid`, projectID, connectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProxmoxGuest{}
	for rows.Next() {
		g, err := scanProxmoxGuest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ProxmoxHostMirror is the Hosts row projection of one Proxmox LXC guest.
type ProxmoxHostMirror struct {
	Name          string
	Node          string
	Status        string
	CPUs          float64
	MemoryBytes   int64
	UptimeSeconds int64
	LatestMetrics json.RawMessage
	LastSeenAt    time.Time
}

// MirrorProxmoxGuestHost creates or updates the Hosts row for an active LXC
// guest (source=proxmox, source_id=<connection>:lxc:<vmid>) and links the
// guest to that host/entity. Recreated guests without links get a fresh host
// row; retired guests have their mirrored host removed by SyncProxmoxGuests.
func (s *Store) MirrorProxmoxGuestHost(ctx context.Context, connectionID string, guest ProxmoxGuest, in ProxmoxHostMirror) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	if guest.Kind != "lxc" || guest.VMID <= 0 || connectionID == "" {
		return "", ErrInvalid
	}
	switch in.Status {
	case "up", "warn", "down", "off", "pending":
	default:
		return "", ErrInvalid
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "lxc-" + strconv.Itoa(guest.VMID)
	}
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	if in.LastSeenAt.IsZero() {
		in.LastSeenAt = time.Now().UTC()
	}
	if len(in.LatestMetrics) == 0 || !json.Valid(in.LatestMetrics) {
		in.LatestMetrics = json.RawMessage(`{}`)
	}
	sourceID := connectionID + ":lxc:" + strconv.Itoa(guest.VMID)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var hostID, entityID string
	err = tx.QueryRow(ctx, `
		SELECT id, entity_id FROM hosts
		WHERE project_id = $1 AND source = 'proxmox' AND source_id = $2
		FOR UPDATE`, projectID, sourceID).Scan(&hostID, &entityID)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		for attempt := 0; attempt < 3; attempt++ {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hosts WHERE project_id = $1 AND name = $2)`, projectID, name).Scan(&exists); err != nil {
				return "", err
			}
			if !exists {
				break
			}
			if attempt == 0 {
				name = strings.TrimSpace(name) + " (lxc " + strconv.Itoa(guest.VMID) + ")"
			} else {
				name = strings.TrimSpace(name) + " [" + connectionID + "]"
			}
		}
		hostID = id.New("host")
		entityID = hEntityID(hostID)
		if _, err := tx.Exec(ctx, `
			INSERT INTO hosts
				(id, project_id, entity_id, name, hostname, role, source, source_id, status,
				 os, arch, kernel, cores, memory_bytes, uptime_seconds, agent_version,
				 latest_metrics, last_seen_at)
			VALUES ($1,$2,$3,$4,$5,'Proxmox LXC','proxmox',$6,$7,'linux','','',$8,$9,$10,'proxmox',$11::jsonb,$12)`,
			hostID, projectID, entityID, name, strings.TrimSpace(in.Node), sourceID, in.Status,
			int(max(in.CPUs, 0)), max(in.MemoryBytes, 0), max(in.UptimeSeconds, 0),
			string(in.LatestMetrics), in.LastSeenAt.UTC()); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	} else {
		var nameTaken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hosts WHERE project_id = $1 AND name = $2 AND id <> $3)`, projectID, name, hostID).Scan(&nameTaken); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE hosts SET
				name = CASE WHEN $4 THEN name ELSE $5 END,
				source = 'proxmox', source_id = $3,
				hostname = $6, role = 'Proxmox LXC', status = $7, os = 'linux',
				cores = $8, memory_bytes = $9, uptime_seconds = $10,
				latest_metrics = $11::jsonb, last_seen_at = $12, updated_at = now()
			WHERE id = $1 AND project_id = $2 AND source = 'proxmox'`,
			hostID, projectID, sourceID, nameTaken, name, strings.TrimSpace(in.Node), in.Status,
			int(max(in.CPUs, 0)), max(in.MemoryBytes, 0), max(in.UptimeSeconds, 0),
			string(in.LatestMetrics), in.LastSeenAt.UTC()); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE proxmox_guests SET host_id = $3, entity_id = $4, updated_at = now()
		WHERE project_id = $1 AND connection_id = $5 AND kind = 'lxc' AND vmid = $2 AND status <> 'retired'`,
		projectID, guest.VMID, hostID, entityID, connectionID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return hostID, nil
}
