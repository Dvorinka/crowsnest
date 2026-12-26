package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

var proxmoxActionOrder = []string{"start", "shutdown", "reboot"}

// ErrProxmoxActionInFlight reports that one guest already has a pending or
// running action task.
var ErrProxmoxActionInFlight = errors.New("proxmox action already in flight")

// ProxmoxActionDeniedError records that an action was refused by the
// server-side policy, after the denial was written to audit history.
type ProxmoxActionDeniedError struct {
	Reason string
	TaskID string
}

func (e *ProxmoxActionDeniedError) Error() string { return e.Reason }

// ProxmoxGuestAvailableActions computes the actions an operator may dispatch
// for one guest from the connection configuration and guest state. It is the
// single policy used by the API list, the submission guard and the UI.
func ProxmoxGuestAvailableActions(conn ProxmoxConnection, guest ProxmoxGuest) []string {
	out := []string{}
	if guest.RetiredAt != nil || guest.Status == "retired" {
		return out
	}
	if !conn.ActionsEnabled || strings.TrimSpace(conn.ActionTokenEnv) == "" {
		return out
	}
	if strings.TrimSpace(conn.ActionTokenEnv) == strings.TrimSpace(conn.MonitorTokenEnv) {
		return out
	}
	if len(conn.AllowedVMIDs) > 0 && !intSliceContains(conn.AllowedVMIDs, guest.VMID) {
		return out
	}
	if !intSliceContains(conn.ActionGuestVMIDs, guest.VMID) {
		return out
	}
	for _, action := range proxmoxActionOrder {
		if allow, _ := proxmoxActionPolicy(conn, guest, action); allow {
			out = append(out, action)
		}
	}
	return out
}

func intSliceContains(list []int, value int) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

func stringSliceContains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

func proxmoxActionPolicy(conn ProxmoxConnection, guest ProxmoxGuest, action string) (bool, string) {
	switch action {
	case "start", "shutdown", "reboot":
	default:
		return false, "That guest action is not supported."
	}
	if guest.RetiredAt != nil || guest.Status == "retired" {
		return false, "This guest is retired and no longer managed."
	}
	if !conn.ActionsEnabled {
		return false, "Power actions are disabled on this connection."
	}
	if strings.TrimSpace(conn.ActionTokenEnv) == "" {
		return false, "No separate action credential is configured for this connection."
	}
	if strings.TrimSpace(conn.ActionTokenEnv) == strings.TrimSpace(conn.MonitorTokenEnv) {
		return false, "The action credential must be separate from the monitoring credential."
	}
	if !stringSliceContains(conn.AllowedActions, action) {
		return false, "That action is not allowed on this connection."
	}
	if len(conn.AllowedVMIDs) > 0 && !intSliceContains(conn.AllowedVMIDs, guest.VMID) {
		return false, "This guest is outside the connection's allowed VMID scope."
	}
	if !intSliceContains(conn.ActionGuestVMIDs, guest.VMID) {
		return false, "This guest is not in the connection's action allowlist."
	}
	switch guest.Status {
	case "running":
		if action == "start" {
			return false, "This guest is already running."
		}
		return true, ""
	case "stopped":
		if action != "start" {
			return false, "This guest is not running."
		}
		return true, ""
	default:
		return false, "The guest state is not known; refresh a poll before acting."
	}
}

// ProxmoxTask is one audited guest action attempt. TaskNode and UPID are the
// provider task returned by Proxmox; polling uses TaskNode even if the guest
// moves later.
type ProxmoxTask struct {
	ID           string     `json:"id"`
	ProjectID    string     `json:"projectId"`
	ConnectionID string     `json:"connectionId"`
	GuestID      string     `json:"guestId"`
	RequestKey   string     `json:"requestKey,omitempty"`
	ActorID      string     `json:"actorId"`
	ActorEmail   string     `json:"actorEmail,omitempty"`
	Action       string     `json:"action"`
	TaskNode     string     `json:"taskNode,omitempty"`
	UPID         string     `json:"upid,omitempty"`
	State        string     `json:"state"`
	Outcome      string     `json:"outcome,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
}

const proxmoxTaskColumns = `id, project_id, connection_id, guest_id, request_key, actor_id, actor_email,
	action, task_node, upid, state, outcome, created_at, finished_at`

func scanProxmoxTask(row interface{ Scan(...any) error }) (ProxmoxTask, error) {
	var t ProxmoxTask
	err := row.Scan(&t.ID, &t.ProjectID, &t.ConnectionID, &t.GuestID, &t.RequestKey, &t.ActorID, &t.ActorEmail,
		&t.Action, &t.TaskNode, &t.UPID, &t.State, &t.Outcome, &t.CreatedAt, &t.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProxmoxTask{}, ErrNotFound
	}
	return t, err
}

// ProxmoxActionInput carries one operator action submission for the current
// project's guest.
type ProxmoxActionInput struct {
	GuestID    string
	Action     string
	RequestKey string
	ActorID    string
	ActorEmail string
}

func cleanProxmoxRequestKey(key string) (string, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", true
	}
	if utf8.RuneCountInString(key) > 200 {
		return "", false
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return key, true
}

// SubmitProxmoxAction validates the guest scope and state policy, records
// authorization denials, deduplicates by request key and reserves the guest's
// single in-flight action slot. It returns duplicate=true when the request
// key already produced a task.
func (s *Store) SubmitProxmoxAction(ctx context.Context, in ProxmoxActionInput) (ProxmoxTask, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxTask{}, false, err
	}
	in.GuestID = strings.TrimSpace(in.GuestID)
	in.Action = strings.ToLower(strings.TrimSpace(in.Action))
	in.ActorID = strings.TrimSpace(in.ActorID)
	in.ActorEmail = strings.TrimSpace(in.ActorEmail)
	if in.GuestID == "" || in.ActorID == "" || len(in.ActorID) > 120 || len(in.ActorEmail) > 200 {
		return ProxmoxTask{}, false, ErrInvalid
	}
	if !stringSliceContains(proxmoxActionOrder, in.Action) {
		return ProxmoxTask{}, false, ErrInvalid
	}
	requestKey, ok := cleanProxmoxRequestKey(in.RequestKey)
	if !ok {
		return ProxmoxTask{}, false, ErrInvalid
	}
	in.RequestKey = requestKey

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return ProxmoxTask{}, false, err
	}
	defer tx.Rollback(ctx)

	guest, err := scanProxmoxGuest(tx.QueryRow(ctx, `SELECT `+proxmoxGuestColumns+`
		FROM proxmox_guests WHERE id = $1 AND project_id = $2 FOR UPDATE`, in.GuestID, projectID))
	if err != nil {
		return ProxmoxTask{}, false, err
	}
	conn, err := scanProxmoxConnection(tx.QueryRow(ctx, `SELECT `+proxmoxConnectionColumns+`
		FROM proxmox_connections WHERE id = $1 AND project_id = $2`, guest.ConnectionID, projectID))
	if err != nil {
		return ProxmoxTask{}, false, err
	}

	if in.RequestKey != "" {
		existing, err := scanProxmoxTask(tx.QueryRow(ctx, `SELECT `+proxmoxTaskColumns+`
			FROM proxmox_tasks WHERE project_id = $1 AND guest_id = $2 AND request_key = $3`,
			projectID, guest.ID, in.RequestKey))
		if err == nil {
			if err := tx.Commit(ctx); err != nil {
				return ProxmoxTask{}, false, err
			}
			return existing, true, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return ProxmoxTask{}, false, err
		}
	}

	if allow, reason := proxmoxActionPolicy(conn, guest, in.Action); !allow {
		deniedID := id.New("pxt")
		_, err := tx.Exec(ctx, `
			INSERT INTO proxmox_tasks
				(id, project_id, connection_id, guest_id, request_key, actor_id, actor_email,
				 action, task_node, state, outcome, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'denied',$10,now())`,
			deniedID, projectID, conn.ID, guest.ID, in.RequestKey, in.ActorID, in.ActorEmail,
			in.Action, guest.Node, reason)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && in.RequestKey != "" {
				_ = tx.Rollback(ctx)
				existing, gerr := scanProxmoxTask(s.db.QueryRow(ctx, `SELECT `+proxmoxTaskColumns+`
					FROM proxmox_tasks WHERE project_id = $1 AND guest_id = $2 AND request_key = $3`,
					projectID, guest.ID, in.RequestKey))
				if gerr == nil {
					return existing, true, nil
				}
			}
			return ProxmoxTask{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return ProxmoxTask{}, false, err
		}
		return ProxmoxTask{}, false, &ProxmoxActionDeniedError{Reason: reason, TaskID: deniedID}
	}

	var inflight string
	err = tx.QueryRow(ctx, `SELECT id FROM proxmox_tasks
		WHERE project_id = $1 AND guest_id = $2 AND state IN ('pending', 'running') LIMIT 1`,
		projectID, guest.ID).Scan(&inflight)
	if err == nil {
		return ProxmoxTask{}, false, ErrProxmoxActionInFlight
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ProxmoxTask{}, false, err
	}

	task, err := scanProxmoxTask(tx.QueryRow(ctx, `
		INSERT INTO proxmox_tasks
			(id, project_id, connection_id, guest_id, request_key, actor_id, actor_email, action, task_node, state)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending')
		RETURNING `+proxmoxTaskColumns,
		id.New("pxt"), projectID, conn.ID, guest.ID, in.RequestKey, in.ActorID, in.ActorEmail, in.Action, guest.Node))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if in.RequestKey != "" {
				_ = tx.Rollback(ctx)
				existing, gerr := scanProxmoxTask(s.db.QueryRow(ctx, `SELECT `+proxmoxTaskColumns+`
					FROM proxmox_tasks WHERE project_id = $1 AND guest_id = $2 AND request_key = $3`,
					projectID, guest.ID, in.RequestKey))
				if gerr == nil {
					return existing, true, nil
				}
			}
			return ProxmoxTask{}, false, ErrProxmoxActionInFlight
		}
		return ProxmoxTask{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ProxmoxTask{}, false, err
	}
	return task, false, nil
}

// MarkProxmoxTaskDispatched records the provider task UPID and node after a
// successful action dispatch.
func (s *Store) MarkProxmoxTaskDispatched(ctx context.Context, taskID, node, upid string) (ProxmoxTask, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxTask{}, err
	}
	node = strings.TrimSpace(node)
	upid = strings.TrimSpace(upid)
	if node == "" || upid == "" || len(node) > 253 || len(upid) > 512 {
		return ProxmoxTask{}, ErrInvalid
	}
	return scanProxmoxTask(s.db.QueryRow(ctx, `
		UPDATE proxmox_tasks SET task_node = $3, upid = $4, state = 'running'
		WHERE id = $1 AND project_id = $2 AND state = 'pending'
		RETURNING `+proxmoxTaskColumns, taskID, projectID, node, upid))
}

// FinishProxmoxTask transitions an active task to succeeded, failed or
// unknown with a bounded sanitized outcome.
func (s *Store) FinishProxmoxTask(ctx context.Context, taskID, state, outcome string) (ProxmoxTask, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxTask{}, err
	}
	switch state {
	case "succeeded", "failed", "unknown":
	default:
		return ProxmoxTask{}, ErrInvalid
	}
	outcome = strings.TrimSpace(outcome)
	if runes := []rune(outcome); len(runes) > 500 {
		outcome = string(runes[:500])
	}
	return scanProxmoxTask(s.db.QueryRow(ctx, `
		UPDATE proxmox_tasks SET state = $3, outcome = $4, finished_at = now()
		WHERE id = $1 AND project_id = $2 AND state IN ('pending', 'running')
		RETURNING `+proxmoxTaskColumns, taskID, projectID, state, outcome))
}

// GetProxmoxTask loads one task for the current project.
func (s *Store) GetProxmoxTask(ctx context.Context, taskID string) (ProxmoxTask, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProxmoxTask{}, err
	}
	return scanProxmoxTask(s.db.QueryRow(ctx, `SELECT `+proxmoxTaskColumns+`
		FROM proxmox_tasks WHERE id = $1 AND project_id = $2`, taskID, projectID))
}

// ListProxmoxTasks lists task history for the current project, optionally
// filtered by guest or connection.
func (s *Store) ListProxmoxTasks(ctx context.Context, guestID, connectionID string, limit int) ([]ProxmoxTask, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.Query(ctx, `SELECT `+proxmoxTaskColumns+` FROM proxmox_tasks
		WHERE project_id = $1 AND ($2 = '' OR guest_id = $2) AND ($3 = '' OR connection_id = $3)
		ORDER BY created_at DESC, id DESC LIMIT $4`,
		projectID, strings.TrimSpace(guestID), strings.TrimSpace(connectionID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProxmoxTask{}
	for rows.Next() {
		t, err := scanProxmoxTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListAllActiveProxmoxTasks lists pending and running tasks across projects
// for the worker poller.
func (s *Store) ListAllActiveProxmoxTasks(ctx context.Context) ([]ProxmoxTask, error) {
	rows, err := s.db.Query(ctx, `SELECT `+proxmoxTaskColumns+` FROM proxmox_tasks
		WHERE state IN ('pending', 'running') ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProxmoxTask{}
	for rows.Next() {
		t, err := scanProxmoxTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordProxmoxConnectionCheck stores the sanitized outcome of an explicit
// connection check without changing the last successful poll time.
func (s *Store) RecordProxmoxConnectionCheck(ctx context.Context, connectionID string, lastError string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	lastError = strings.TrimSpace(lastError)
	if runes := []rune(lastError); len(runes) > 500 {
		lastError = string(runes[:500])
	}
	tag, err := s.db.Exec(ctx, `UPDATE proxmox_connections SET last_error = $3 WHERE id = $1 AND project_id = $2`,
		connectionID, projectID, lastError)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
