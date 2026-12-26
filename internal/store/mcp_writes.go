package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

const (
	MCPWritePauseMonitor        = "pause_monitor"
	MCPWriteResumeMonitor       = "resume_monitor"
	MCPWriteResolveIncident     = "resolve_incident"
	MCPWriteAcknowledgeIncident = "acknowledge_incident"
	MCPWriteAddIncidentEvent    = "add_incident_event"
	MCPWriteCreateSilence       = "create_silence"
)

// MCPWriteActor identifies the authenticated automation principal. Cookie
// sessions are deliberately not accepted by ApplyMCPWrite.
type MCPWriteActor struct {
	Type   string
	ID     string
	UserID string
}

type MCPWriteInput struct {
	Actor           MCPWriteActor
	Tool            string
	IdempotencyKey  string
	MonitorID       string
	IncidentID      string
	Text            string
	Confirm         bool
	SilenceName     string
	Matchers        map[string]string
	DurationMinutes int
}

type MCPWriteOutput struct {
	Result   json.RawMessage
	Replayed bool
}

func validMCPWriteKey(key string) bool {
	if key == "" || utf8.RuneCountInString(key) > 128 {
		return false
	}
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("-._:~", r) {
			continue
		}
		return false
	}
	return true
}

func validMCPResourceID(id string) bool {
	if id == "" || utf8.RuneCountInString(id) > 128 || strings.ContainsAny(id, " \t\r\n") {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validMCPWriteText(text string) bool {
	return text != "" && utf8.RuneCountInString(text) <= 2000
}

func validateMCPWriteInput(in MCPWriteInput) error {
	if in.Actor.Type != "api_key" || strings.TrimSpace(in.Actor.ID) == "" || strings.TrimSpace(in.Actor.UserID) == "" {
		return ErrInvalid
	}
	if !validMCPWriteKey(in.IdempotencyKey) {
		return ErrInvalid
	}
	switch in.Tool {
	case MCPWritePauseMonitor:
		if !validMCPResourceID(in.MonitorID) || !in.Confirm {
			return ErrInvalid
		}
	case MCPWriteResumeMonitor:
		if !validMCPResourceID(in.MonitorID) {
			return ErrInvalid
		}
	case MCPWriteResolveIncident:
		if !validMCPResourceID(in.IncidentID) || !in.Confirm || !validMCPWriteText(in.Text) {
			return ErrInvalid
		}
	case MCPWriteAcknowledgeIncident:
		if !validMCPResourceID(in.IncidentID) {
			return ErrInvalid
		}
	case MCPWriteAddIncidentEvent:
		if !validMCPResourceID(in.IncidentID) || !validMCPWriteText(in.Text) {
			return ErrInvalid
		}
	case MCPWriteCreateSilence:
		if !in.Confirm || strings.TrimSpace(in.SilenceName) == "" || utf8.RuneCountInString(strings.TrimSpace(in.SilenceName)) > 120 || utf8.RuneCountInString(in.Text) > 2000 {
			return ErrInvalid
		}
		if in.DurationMinutes != 0 && (in.DurationMinutes < 5 || in.DurationMinutes > 60*24*30) {
			return ErrInvalid
		}
		if len(in.Matchers) > 20 {
			return ErrInvalid
		}
		for k, v := range in.Matchers {
			if strings.TrimSpace(k) == "" || utf8.RuneCountInString(k) > 100 || utf8.RuneCountInString(v) > 500 {
				return ErrInvalid
			}
		}
	default:
		return ErrInvalid
	}
	return nil
}

func mcpWriteRequestHash(in MCPWriteInput, projectID string) string {
	payload := struct {
		Tool        string            `json:"tool"`
		MonitorID   string            `json:"monitorId,omitempty"`
		IncidentID  string            `json:"incidentId,omitempty"`
		Text        string            `json:"text,omitempty"`
		Confirm     bool              `json:"confirm"`
		SilenceName string            `json:"silenceName,omitempty"`
		Matchers    map[string]string `json:"matchers,omitempty"`
		Duration    int               `json:"durationMinutes,omitempty"`
		ProjectID   string            `json:"projectId,omitempty"`
	}{in.Tool, in.MonitorID, in.IncidentID, in.Text, in.Confirm, in.SilenceName, in.Matchers, in.DurationMinutes, ""}
	if projectID != DefaultProjectID {
		payload.ProjectID = projectID
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func mcpWriteResult(value map[string]any, replayed bool) (json.RawMessage, error) {
	value["replayed"] = replayed
	return json.Marshal(value)
}

func replayMCPWriteResult(raw json.RawMessage) (json.RawMessage, error) {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return mcpWriteResult(value, true)
}

// ApplyMCPWrite executes one allowlisted operation and its audit record in a
// single transaction. A persisted receipt makes retries safe even when the
// original response was lost. The advisory lock serializes retries across
// processes using the same database.
func (s *Store) ApplyMCPWrite(ctx context.Context, in MCPWriteInput) (MCPWriteOutput, error) {
	in.Actor.ID = strings.TrimSpace(in.Actor.ID)
	in.Actor.UserID = strings.TrimSpace(in.Actor.UserID)
	in.MonitorID = strings.TrimSpace(in.MonitorID)
	in.IncidentID = strings.TrimSpace(in.IncidentID)
	in.Text = strings.TrimSpace(in.Text)
	in.SilenceName = strings.TrimSpace(in.SilenceName)
	if err := validateMCPWriteInput(in); err != nil {
		return MCPWriteOutput{}, err
	}
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MCPWriteOutput{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return MCPWriteOutput{}, err
	}
	requestHash := mcpWriteRequestHash(in, projectID)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return MCPWriteOutput{}, err
	}
	defer tx.Rollback(ctx)
	actorKey := in.Actor.Type + "|" + in.Actor.ID + "|" + in.Actor.UserID
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, actorKey, in.IdempotencyKey); err != nil {
		return MCPWriteOutput{}, err
	}

	var previousHash string
	var previousResult json.RawMessage
	err = tx.QueryRow(ctx, `
		SELECT request_hash, result FROM mcp_write_receipts
		WHERE actor_type = $1 AND actor_id = $2 AND user_id = $3 AND idempotency_key = $4 AND workspace_id = $5`,
		in.Actor.Type, in.Actor.ID, in.Actor.UserID, in.IdempotencyKey, workspaceID).Scan(&previousHash, &previousResult)
	if err == nil {
		if previousHash != requestHash {
			return MCPWriteOutput{}, fmt.Errorf("%w: idempotency key was already used for a different request", ErrExists)
		}
		result, err := replayMCPWriteResult(previousResult)
		if err != nil {
			return MCPWriteOutput{}, err
		}
		return MCPWriteOutput{Result: result, Replayed: true}, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return MCPWriteOutput{}, err
	}

	var result json.RawMessage
	subjectType, subjectID := "monitor", in.MonitorID
	switch in.Tool {
	case MCPWritePauseMonitor:
		result, err = pauseResumeMonitorTx(ctx, tx, in.MonitorID, true, projectID)
	case MCPWriteResumeMonitor:
		result, err = pauseResumeMonitorTx(ctx, tx, in.MonitorID, false, projectID)
	case MCPWriteResolveIncident:
		subjectType, subjectID = "incident", in.IncidentID
		result, err = resolveIncidentTx(ctx, tx, in.IncidentID, in.Text, projectID)
	case MCPWriteAcknowledgeIncident:
		subjectType, subjectID = "incident", in.IncidentID
		result, err = acknowledgeIncidentTx(ctx, tx, in.IncidentID, in.Actor.UserID, projectID)
	case MCPWriteAddIncidentEvent:
		subjectType, subjectID = "incident", in.IncidentID
		result, err = addIncidentEventTx(ctx, tx, in.IncidentID, in.Text, projectID)
	case MCPWriteCreateSilence:
		subjectType, subjectID = "silence", ""
		result, err = createSilenceTx(ctx, tx, in, projectID, workspaceID, &subjectID)
	}
	if err != nil {
		return MCPWriteOutput{}, err
	}

	auditPayload := map[string]any{
		"actorType": in.Actor.Type, "actorId": in.Actor.ID, "userId": in.Actor.UserID,
		"tool": in.Tool, "idempotencyKey": in.IdempotencyKey, "requestHash": requestHash,
		"projectId": projectID,
	}
	rawAudit, err := json.Marshal(auditPayload)
	if err != nil {
		return MCPWriteOutput{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO events (type, subject_type, subject_id, data, workspace_id) VALUES ($1, $2, $3, $4::jsonb, $5)`,
		"mcp.write", subjectType, subjectID, string(rawAudit), workspaceID); err != nil {
		return MCPWriteOutput{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mcp_write_receipts
			(actor_type, actor_id, user_id, idempotency_key, tool, subject_type, subject_id, request_hash, result, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10)`,
		in.Actor.Type, in.Actor.ID, in.Actor.UserID, in.IdempotencyKey, in.Tool, subjectType, subjectID, requestHash, string(result), workspaceID); err != nil {
		return MCPWriteOutput{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MCPWriteOutput{}, err
	}
	return MCPWriteOutput{Result: result}, nil
}

func pauseResumeMonitorTx(ctx context.Context, tx pgx.Tx, monitorID string, paused bool, projectID string) (json.RawMessage, error) {
	var status string
	var pausedAt *time.Time
	err := tx.QueryRow(ctx, `SELECT status, paused_at FROM monitors WHERE id = $1 AND project_id = $2 FOR UPDATE`, monitorID, projectID).Scan(&status, &pausedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	currentlyPaused := status == "paused" || pausedAt != nil
	changed := currentlyPaused != paused
	if changed {
		var tag pgconnCommandTag
		if paused {
			tag, err = tx.Exec(ctx, `UPDATE monitors SET status = 'paused', paused_at = now(), updated_at = now() WHERE id = $1 AND project_id = $2`, monitorID, projectID)
		} else {
			tag, err = tx.Exec(ctx, `UPDATE monitors SET status = 'up', paused_at = NULL, next_run_at = now(), updated_at = now() WHERE id = $1 AND project_id = $2`, monitorID, projectID)
		}
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, ErrNotFound
		}
	}
	monitor, err := scanMonitor(tx.QueryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = $1 AND project_id = $2`, monitorID, projectID))
	if err != nil {
		return nil, err
	}
	return mcpWriteResult(map[string]any{
		"ok": true, "monitorId": monitor.ID, "status": monitor.Status,
		"pausedAt": monitor.PausedAt, "changed": changed,
	}, false)
}

func createSilenceTx(ctx context.Context, tx pgx.Tx, in MCPWriteInput, projectID, workspaceID string, subjectID *string) (json.RawMessage, error) {
	matchers := in.Matchers
	if matchers == nil {
		matchers = map[string]string{}
	}
	raw, err := json.Marshal(matchers)
	if err != nil {
		return nil, err
	}
	duration := in.DurationMinutes
	if duration == 0 {
		duration = 120
	}
	now := time.Now().UTC()
	endsAt := now.Add(time.Duration(duration) * time.Minute)
	silenceID := id.New("sil")
	createdBy := in.Actor.Type + ":" + in.Actor.ID
	if _, err := tx.Exec(ctx, `
		INSERT INTO alert_silences (id, project_id, workspace_id, name, matchers, comment, starts_at, ends_at, created_by)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9)`,
		silenceID, projectID, workspaceID, in.SilenceName, string(raw), in.Text, now, endsAt, createdBy); err != nil {
		return nil, err
	}
	*subjectID = silenceID
	return mcpWriteResult(map[string]any{
		"ok": true, "silenceId": silenceID, "name": in.SilenceName,
		"startsAt": now, "endsAt": endsAt, "changed": true,
	}, false)
}

// pgconnCommandTag is the small command-tag surface used by the transactional
// write helpers, kept local to avoid exposing pgconn in the MCP package.
type pgconnCommandTag interface{ RowsAffected() int64 }

func resolveIncidentTx(ctx context.Context, tx pgx.Tx, incidentID, text string, projectID string) (json.RawMessage, error) {
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM incidents WHERE id = $1 AND project_id = $2 FOR UPDATE`, incidentID, projectID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if state != "open" {
		return nil, fmt.Errorf("%w: incident is already resolved", ErrExists)
	}
	var resolvedAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE incidents SET state = 'resolved', resolved_at = now(), updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING resolved_at`, incidentID, projectID).Scan(&resolvedAt); err != nil {
		return nil, err
	}
	var eventID int64
	var eventCreatedAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3) RETURNING id, created_at`,
		incidentID, text, projectID).Scan(&eventID, &eventCreatedAt); err != nil {
		return nil, err
	}
	return mcpWriteResult(map[string]any{
		"ok": true, "incidentId": incidentID, "state": "resolved", "resolvedAt": resolvedAt,
		"eventId": eventID, "eventCreatedAt": eventCreatedAt, "changed": true,
	}, false)
}

func addIncidentEventTx(ctx context.Context, tx pgx.Tx, incidentID, text string, projectID string) (json.RawMessage, error) {
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM incidents WHERE id = $1 AND project_id = $2 FOR UPDATE`, incidentID, projectID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var eventID int64
	var eventCreatedAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3) RETURNING id, created_at`,
		incidentID, text, projectID).Scan(&eventID, &eventCreatedAt); err != nil {
		return nil, err
	}
	return mcpWriteResult(map[string]any{
		"ok": true, "incidentId": incidentID, "state": state,
		"eventId": eventID, "eventCreatedAt": eventCreatedAt, "changed": true,
	}, false)
}

func acknowledgeIncidentTx(ctx context.Context, tx pgx.Tx, incidentID, userID, projectID string) (json.RawMessage, error) {
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM incidents WHERE id = $1 AND project_id = $2 FOR UPDATE`, incidentID, projectID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var acknowledgedAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE incidents SET escalated_at = coalesce(escalated_at, now()), acknowledged_at = coalesce(acknowledged_at, now())
		WHERE id = $1 AND project_id = $2 RETURNING acknowledged_at`, incidentID, projectID).Scan(&acknowledgedAt); err != nil {
		return nil, err
	}
	text := "Acknowledged via MCP by user " + userID
	var eventID int64
	var eventCreatedAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3) RETURNING id, created_at`,
		incidentID, text, projectID).Scan(&eventID, &eventCreatedAt); err != nil {
		return nil, err
	}
	return mcpWriteResult(map[string]any{
		"ok": true, "incidentId": incidentID, "state": state, "acknowledgedAt": acknowledgedAt,
		"eventId": eventID, "eventCreatedAt": eventCreatedAt, "changed": true,
	}, false)
}
