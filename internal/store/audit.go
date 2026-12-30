package store

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// AuditEntry is one admin audit row shown in Settings. Its JSON shape matches
// OpenAPI AuditEntry.
type AuditEntry struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Action     string         `json:"action"`
	Actor      string         `json:"actor"`
	ActorEmail string         `json:"actorEmail"`
	ProjectID  string         `json:"projectId"`
	Target     string         `json:"target"`
	Detail     string         `json:"detail"`
	Status     string         `json:"status"`
	At         time.Time      `json:"at"`
	Metadata   map[string]any `json:"metadata"`
}

const auditDetailMaxRunes = 260

var auditEventTypes = []string{"telemetry.sql", "mcp.write", "agent.write", "privacy.delete", "settings.update", "config.apply"}

func auditEventKind(typ string) string {
	switch typ {
	case "telemetry.sql":
		return "sql_console"
	case "mcp.write":
		return "mcp_write"
	case "agent.write":
		return "agent_write"
	case "privacy.delete":
		return "deletion"
	case "settings.update", "config.apply":
		return "config"
	default:
		return ""
	}
}

func auditKindsForTypeFilter(kind string) []string {
	switch kind {
	case "":
		return append([]string(nil), auditEventTypes...)
	case "sql_console":
		return []string{"telemetry.sql"}
	case "mcp_write":
		return []string{"mcp.write"}
	case "agent_write":
		return []string{"agent.write"}
	case "deletion":
		return []string{"privacy.delete"}
	case "config":
		return []string{"settings.update", "config.apply"}
	default:
		return nil
	}
}

func auditClean(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\x00' || r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(out) > auditDetailMaxRunes {
		runes := []rune(out)
		out = string(runes[:auditDetailMaxRunes-3]) + "..."
	}
	return out
}

func auditStringValue(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func auditFirstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := auditStringValue(m[key]); s != "" {
			return s
		}
	}
	return ""
}

func auditPayload(raw json.RawMessage) map[string]any {
	out := map[string]any{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

func auditTarget(subjectType, subjectID string) string {
	subjectType = auditClean(subjectType)
	subjectID = auditClean(subjectID)
	switch {
	case subjectType != "" && subjectID != "":
		return subjectType + ":" + subjectID
	case subjectID != "":
		return subjectID
	default:
		return subjectType
	}
}

func auditEventActor(m map[string]any) (string, string) {
	email := auditStringValue(m["actorEmail"])
	actor := auditFirstString(m, "actorUserId", "userId", "actorId", "requestedBy", "actorEmail")
	if email == "" && strings.Contains(actor, "@") {
		email = actor
	}
	return auditClean(actor), auditClean(email)
}

func auditEventStatus(m map[string]any) string {
	if auditStringValue(m["error"]) != "" {
		return "error"
	}
	switch strings.ToLower(auditStringValue(m["status"])) {
	case "error", "failed":
		return "error"
	default:
		return "ok"
	}
}

func summarizeAuditStores(v any) []map[string]any {
	items, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		row := map[string]any{}
		if s := auditStringValue(m["store"]); s != "" {
			row["store"] = s
		}
		if s := auditStringValue(m["status"]); s != "" {
			row["status"] = s
		}
		if deleted, ok := m["deleted"].(float64); ok {
			row["deleted"] = deleted
		}
		if len(row) > 0 {
			out = append(out, row)
		}
	}
	return out
}

func auditEntryFromEvent(eventID, typ, subjectType, subjectID string, raw json.RawMessage, at time.Time) AuditEntry {
	m := auditPayload(raw)
	kind := auditEventKind(typ)
	actor, actorEmail := auditEventActor(m)
	entry := AuditEntry{
		ID:         "evt:" + eventID,
		Kind:       kind,
		Action:     typ,
		Actor:      actor,
		ActorEmail: actorEmail,
		ProjectID:  auditStringValue(m["projectId"]),
		Target:     auditTarget(subjectType, subjectID),
		Status:     auditEventStatus(m),
		At:         at,
		Metadata:   map[string]any{},
	}
	if entry.ProjectID == "" && subjectType == "project" {
		entry.ProjectID = subjectID
	}
	switch typ {
	case "telemetry.sql":
		entry.Kind = "sql_console"
		entry.Action = typ
		entry.Detail = "Read-only SQL query succeeded"
		if entry.Status == "error" {
			entry.Detail = "Read-only SQL query failed"
		} else if rowCount, ok := m["rowCount"]; ok {
			entry.Detail += " ("
			if elapsed, ok := m["elapsedMs"]; ok {
				entry.Detail += auditScalar(elapsed) + " ms, "
			}
			entry.Detail += auditScalar(rowCount) + " rows)"
			entry.Metadata["rowCount"] = rowCount
			if elapsed, ok := m["elapsedMs"]; ok {
				entry.Metadata["elapsedMs"] = elapsed
			}
		} else if elapsed, ok := m["elapsedMs"]; ok {
			entry.Detail += " (" + auditScalar(elapsed) + " ms)"
			entry.Metadata["elapsedMs"] = elapsed
		}
		if rowCount, ok := m["rowCount"]; ok {
			entry.Metadata["rowCount"] = rowCount
		}
		if elapsed, ok := m["elapsedMs"]; ok {
			entry.Metadata["elapsedMs"] = elapsed
		}
	case "mcp.write":
		entry.Kind = "mcp_write"
		tool := auditFirstString(m, "tool")
		if tool == "" {
			tool = "mcp.write"
		}
		entry.Action = tool
		entry.Detail = "MCP tool " + tool + " on " + entry.Target
		entry.Metadata["tool"] = tool
		if actorType := auditStringValue(m["actorType"]); actorType != "" {
			entry.Metadata["actorType"] = actorType
		}
		entry.Status = "ok"
	case "agent.write":
		entry.Kind = "agent_write"
		entry.Action = typ
		method := strings.ToUpper(auditStringValue(m["method"]))
		if method == "" {
			method = "UNKNOWN"
		}
		route := auditStringValue(m["route"])
		if route == "" {
			route = "unmatched"
		}
		status := auditScalar(m["status"])
		requestID := auditStringValue(m["requestId"])
		entry.Detail = method + " " + route
		if status != "" {
			entry.Detail += " -> " + status
		}
		if requestID != "" {
			entry.Detail += " (request " + requestID + ")"
		}
		entry.Metadata["method"] = method
		entry.Metadata["route"] = route
		if status != "" {
			entry.Metadata["status"] = status
		}
		if requestID != "" {
			entry.Metadata["requestId"] = requestID
		}
		actorType := auditStringValue(m["actorType"])
		actorID := auditStringValue(m["actorId"])
		userID := auditStringValue(m["userId"])
		if actorType != "" {
			entry.Metadata["actorType"] = actorType
		}
		if actorID != "" {
			entry.Metadata["actorId"] = actorID
		}
		if userID != "" {
			entry.Metadata["userId"] = userID
		}
		if actorType == "api_key" && actorID != "" {
			entry.Actor = auditClean(actorID)
			entry.Metadata["tokenIdentity"] = "api_key:" + actorID
		}
		entry.Status = "ok"
	case "privacy.delete":
		entry.Kind = "deletion"
		entry.Action = typ
		operation := strings.ToLower(auditStringValue(m["operation"]))
		if operation == "" {
			operation = "create"
		}
		requestID := auditStringValue(m["requestId"])
		distinctID := auditStringValue(m["distinctId"])
		requestStatus := auditStringValue(m["status"])
		verb := "Deletion request"
		if operation == "retry" {
			verb = "Deletion retry"
		}
		entry.Detail = verb + " " + requestID + " for " + distinctID + ": " + requestStatus
		if requestStatus == "" {
			entry.Detail = verb + " " + requestID + " for " + distinctID
		}
		entry.Metadata["requestId"] = requestID
		entry.Metadata["distinctId"] = distinctID
		entry.Metadata["requestStatus"] = requestStatus
		entry.Metadata["operation"] = operation
		if stores := summarizeAuditStores(m["stores"]); len(stores) > 0 {
			entry.Metadata["stores"] = stores
		}
		if requestStatus == "failed" || requestStatus == "error" {
			entry.Status = "error"
		} else {
			entry.Status = "ok"
		}
	case "settings.update":
		entry.Kind = "config"
		entry.Action = typ
		entry.Detail = "Settings updated"
		if runtimeKey := auditStringValue(m["runtimeKey"]); runtimeKey != "" {
			if unset, _ := m["runtimeUnset"].(bool); unset {
				entry.Detail = "Runtime setting reset " + runtimeKey
				entry.Metadata["runtimeUnset"] = true
			} else {
				entry.Detail = "Runtime setting updated " + runtimeKey
			}
			entry.Metadata["runtimeKey"] = runtimeKey
			if restart, ok := m["restartRequired"].(bool); ok {
				entry.Metadata["restartRequired"] = restart
			}
			if secret, ok := m["secret"].(bool); ok {
				entry.Metadata["secret"] = secret
			}
		} else if syncStatus := auditStringValue(m["runtimeEnvSync"]); syncStatus != "" {
			entry.Detail = "Runtime settings managed ENV sync: " + syncStatus
			entry.Metadata["runtimeEnvSync"] = syncStatus
			if repaired, ok := m["repaired"].([]any); ok {
				entry.Metadata["repaired"] = repaired
			}
		}
		if org := auditStringValue(m["orgName"]); org != "" {
			entry.Detail += ": org " + org
			entry.Metadata["orgName"] = org
		}
		if retention, ok := m["retentionDays"]; ok {
			entry.Detail += ", retention " + auditScalar(retention) + " days"
			entry.Metadata["retentionDays"] = retention
		}
		if changed, ok := m["quietHoursChanged"].(bool); ok {
			if changed {
				entry.Detail += ", quiet hours changed"
			}
			entry.Metadata["quietHoursChanged"] = changed
		}
		if auditEventStatus(m) == "error" {
			entry.Status = "error"
			if msg := auditStringValue(m["error"]); msg != "" {
				entry.Detail += " (error)"
			}
		} else {
			entry.Status = "ok"
		}
	case "config.apply":
		entry.Kind = "config"
		entry.Action = typ
		entry.Detail = "Configuration applied"
		entry.Status = "ok"
	}
	entry.Action = auditClean(entry.Action)
	entry.Actor = auditClean(entry.Actor)
	entry.ActorEmail = auditClean(entry.ActorEmail)
	entry.ProjectID = auditClean(entry.ProjectID)
	entry.Target = auditClean(entry.Target)
	entry.Detail = auditClean(entry.Detail)
	return entry
}

func auditScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}

// ListAdminAudit unions admin-relevant audit sources for the caller's
// workspace, newest first. kind filters to one audit kind when non-empty.
func (s *Store) ListAdminAudit(ctx context.Context, limit int, kind string) ([]AuditEntry, error) {
	return s.listAdminAudit(ctx, "", limit, kind)
}

// ListAdminAuditForProject restricts the same audit view to one project so a
// project-pinned principal never sees another project's entries.
func (s *Store) ListAdminAuditForProject(ctx context.Context, projectID string, limit int, kind string) ([]AuditEntry, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrInvalid
	}
	return s.listAdminAudit(ctx, projectID, limit, kind)
}

func (s *Store) listAdminAudit(ctx context.Context, projectFilter string, limit int, kind string) ([]AuditEntry, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	entries := []AuditEntry{}
	seenDeletionRequests := map[string]struct{}{}

	if types := auditKindsForTypeFilter(kind); len(types) > 0 {
		rows, err := s.db.Query(ctx, `
			SELECT e.id::text, e.type, e.subject_type, e.subject_id, e.data, e.created_at
			FROM events e
			WHERE e.workspace_id = $1 AND e.type = ANY($2::text[])
			  AND ($4::text = '' OR
			    (e.subject_type = 'project' AND e.subject_id = $4) OR
			    e.data->>'projectId' = $4 OR
			    (e.subject_type = 'monitor' AND EXISTS (SELECT 1 FROM monitors m WHERE m.id = e.subject_id AND m.project_id = $4)) OR
			    (e.subject_type = 'incident' AND EXISTS (SELECT 1 FROM incidents i WHERE i.id = e.subject_id AND i.project_id = $4)) OR
			    (e.subject_type = 'silence' AND EXISTS (SELECT 1 FROM alert_silences s WHERE s.id = e.subject_id AND s.project_id = $4)))
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $3`, workspaceID, types, limit, projectFilter)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var eventID, typ, subjectType, subjectID string
			var raw json.RawMessage
			var at time.Time
			if err := rows.Scan(&eventID, &typ, &subjectType, &subjectID, &raw, &at); err != nil {
				rows.Close()
				return nil, err
			}
			entry := auditEntryFromEvent(eventID, typ, subjectType, subjectID, raw, at)
			entries = append(entries, entry)
			if typ == "privacy.delete" && entry.Metadata != nil {
				if requestID, ok := entry.Metadata["requestId"].(string); ok && requestID != "" {
					seenDeletionRequests[requestID] = struct{}{}
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if kind == "" || kind == "proxmox" {
		rows, err := s.db.Query(ctx, `
			SELECT t.id, t.project_id, t.actor_id, t.actor_email, t.action,
			       t.connection_id, t.guest_id, COALESCE(g.name, ''), COALESCE(g.vmid, 0),
			       COALESCE(c.name, ''), t.task_node, t.state, t.outcome, t.created_at
			FROM proxmox_tasks t
			JOIN project p ON p.id = t.project_id
			LEFT JOIN proxmox_guests g ON g.id = t.guest_id
			LEFT JOIN proxmox_connections c ON c.id = t.connection_id
			WHERE p.workspace_id = $1 AND ($3::text = '' OR t.project_id = $3)
			ORDER BY t.created_at DESC, t.id DESC
			LIMIT $2`, workspaceID, limit, projectFilter)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var taskID, projectID, actorID, actorEmail, action, connectionID, guestID string
			var guestName, connectionName, node, state, outcome string
			var vmid int
			var at time.Time
			if err := rows.Scan(&taskID, &projectID, &actorID, &actorEmail, &action,
				&connectionID, &guestID, &guestName, &vmid, &connectionName, &node,
				&state, &outcome, &at); err != nil {
				rows.Close()
				return nil, err
			}
			actor := auditFirstString(map[string]any{"actorId": actorID, "actorEmail": actorEmail}, "actorId", "actorEmail")
			email := actorEmail
			if email == "" && strings.Contains(actor, "@") {
				email = actor
			}
			detail := outcome
			if detail == "" {
				detail = state
			}
			meta := map[string]any{
				"connectionId":   connectionID,
				"connectionName": connectionName,
				"guestId":        guestID,
				"guestName":      guestName,
				"vmid":           vmid,
				"action":         action,
				"state":          state,
			}
			if node != "" {
				meta["node"] = node
			}
			entries = append(entries, AuditEntry{
				ID:         "px:" + taskID,
				Kind:       "proxmox",
				Action:     auditClean(action),
				Actor:      auditClean(actor),
				ActorEmail: auditClean(email),
				ProjectID:  auditClean(projectID),
				Target:     auditClean("guest:" + guestID),
				Detail:     auditClean(detail),
				Status:     auditClean(state),
				At:         at,
				Metadata:   meta,
			})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if kind == "" || kind == "deletion" {
		rows, err := s.db.Query(ctx, `
			SELECT id, project_id, distinct_id, status, requested_by, stores, created_at
			FROM deletion_requests
			WHERE project_id IN (SELECT id FROM project WHERE workspace_id = $1)
			  AND ($3::text = '' OR project_id = $3)
			ORDER BY created_at DESC, id DESC
			LIMIT $2`, workspaceID, limit, projectFilter)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var requestID, projectID, distinctID, status, requestedBy string
			var rawStores []byte
			var at time.Time
			if err := rows.Scan(&requestID, &projectID, &distinctID, &status, &requestedBy, &rawStores, &at); err != nil {
				rows.Close()
				return nil, err
			}
			if _, seen := seenDeletionRequests[requestID]; seen {
				continue
			}
			stores := []DeletionStoreProgress{}
			_ = json.Unmarshal(rawStores, &stores)
			storeSummary := make([]map[string]any, 0, len(stores))
			for _, p := range stores {
				storeSummary = append(storeSummary, map[string]any{
					"store":   p.Store,
					"status":  p.Status,
					"deleted": p.Deleted,
				})
			}
			auditStatus := "ok"
			if status == "failed" || status == "error" {
				auditStatus = "error"
			}
			email := ""
			if strings.Contains(requestedBy, "@") {
				email = requestedBy
			}
			meta := map[string]any{
				"requestId":     requestID,
				"distinctId":    distinctID,
				"requestStatus": status,
				"stores":        storeSummary,
			}
			entries = append(entries, AuditEntry{
				ID:         "dr:" + requestID,
				Kind:       "deletion",
				Action:     "privacy.delete",
				Actor:      auditClean(requestedBy),
				ActorEmail: auditClean(email),
				ProjectID:  auditClean(projectID),
				Target:     auditClean("project:" + projectID),
				Detail:     auditClean("Deletion request " + requestID + " for " + distinctID + ": " + status),
				Status:     auditStatus,
				At:         at,
				Metadata:   meta,
			})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].At.Equal(entries[j].At) {
			return entries[i].At.After(entries[j].At)
		}
		return entries[i].ID > entries[j].ID
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	return entries, nil
}
