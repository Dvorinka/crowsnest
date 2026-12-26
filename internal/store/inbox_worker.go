package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// InboxModuleSettings returns the JSON settings object of the current
// project's inbox module.
func (s *Store) InboxModuleSettings(ctx context.Context) (map[string]any, error) {
	pm, err := s.ProjectModuleByModule(ctx, "inbox")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(pm.Settings) > 0 {
		_ = json.Unmarshal(pm.Settings, &out)
	}
	return out, nil
}

// RecordInboxMissNotices stores deduplicated miss notices for misses that have
// not been recorded yet and returns only the newly recorded ones.
func (s *Store) RecordInboxMissNotices(ctx context.Context, misses []InboxMiss) ([]InboxMiss, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	fresh := []InboxMiss{}
	for _, m := range misses {
		if m.Conversation.ID == "" || (m.Kind != "reply" && m.Kind != "resolve") {
			continue
		}
		tag, err := s.db.Exec(ctx, `
			INSERT INTO inbox_miss_notices (id, project_id, conversation_id, kind, due_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (conversation_id, kind, due_at) DO NOTHING`,
			id.New("imiss"), projectID, m.Conversation.ID, m.Kind, m.DueAt)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			fresh = append(fresh, m)
		}
	}
	return fresh, nil
}

// RetryableInboxOutbox lists failed (or stale pending) email outbox rows that
// still have delivery attempts left.
func (s *Store) RetryableInboxOutbox(ctx context.Context, limit int) ([]InboxOutboxItem, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(ctx, `SELECT `+inboxOutboxColumns+` FROM inbox_outbox
		WHERE project_id = $1 AND channel = 'email' AND recipient <> '' AND attempts < 5
		  AND (status = 'failed' OR (status = 'pending' AND created_at < now() - interval '1 minute'))
		ORDER BY created_at, id LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxOutboxItem{}
	for rows.Next() {
		o, err := scanInboxOutbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// RouteInboxConversation re-applies first-match routing using the latest
// customer message and stored Lite context. First-match routing actions are
// idempotent so worker retries converge.
func (s *Store) RouteInboxConversation(ctx context.Context, convID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, convID, projectID))
	if err != nil {
		return err
	}
	var body, authorName string
	if err := tx.QueryRow(ctx, `SELECT body, author_name FROM messages WHERE conversation_id = $1 AND project_id = $2 AND author_kind = 'customer' ORDER BY created_at DESC, id DESC LIMIT 1`, convID, projectID).Scan(&body, &authorName); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	var ctxMap map[string]any
	_ = json.Unmarshal(conv.Context, &ctxMap)
	urlValue, _ := ctxMap["url"].(string)
	fingerprint, _ := ctxMap["fingerprint"].(string)
	customer, err := scanCustomer(tx.QueryRow(ctx, `SELECT `+customerColumns+` FROM customers WHERE id = $1`, conv.CustomerID))
	if err != nil {
		return err
	}
	workspaceID, err := projectWorkspaceID(ctx, tx, projectID)
	if err != nil {
		return err
	}
	in := InboxReportInput{
		Channel: conv.Channel, Subject: conv.Subject, Body: body, Name: authorName,
		Email: customer.Email, ExternalID: customer.ExternalID, Company: customer.Company,
		Tier: customer.Tier, URL: urlValue, Fingerprint: fingerprint,
	}
	if err := applyInboxRouting(ctx, tx, projectID, workspaceID, conv.ID, in, customer); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RelinkInboxConversation re-evaluates issue fingerprint and incident URL
// links from the stored Lite context without overwriting explicit links.
func (s *Store) RelinkInboxConversation(ctx context.Context, convID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2 FOR UPDATE`, convID, projectID))
	if err != nil {
		return err
	}
	var ctxMap map[string]any
	_ = json.Unmarshal(conv.Context, &ctxMap)
	linkedIssue := conv.LinkedIssueID
	linkedIncident := conv.LinkedIncidentID
	if linkedIssue == nil {
		if fp, _ := ctxMap["fingerprint"].(string); strings.TrimSpace(fp) != "" {
			var issueID string
			if err := tx.QueryRow(ctx, `SELECT id FROM issues WHERE project_id = $1 AND (group_key = $2 OR last_event_id = $2 OR id = $2) LIMIT 1`, projectID, strings.TrimSpace(fp)).Scan(&issueID); err == nil {
				linkedIssue = &issueID
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
	}
	if linkedIncident == nil {
		if rawURL, _ := ctxMap["url"].(string); strings.TrimSpace(rawURL) != "" {
			if host, herr := urlHost(rawURL); herr == nil && host != "" {
				var incID string
				if err := tx.QueryRow(ctx, `
					SELECT i.id FROM incidents i JOIN monitors m ON m.id = i.monitor_id
					WHERE i.project_id = $1 AND i.state = 'open' AND m.target ILIKE '%' || $2 || '%'
					ORDER BY i.started_at DESC LIMIT 1`, projectID, host).Scan(&incID); err == nil {
					linkedIncident = &incID
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET linked_issue_id = $3, linked_incident_id = $4 WHERE id = $1 AND project_id = $2`, convID, projectID, linkedIssue, linkedIncident); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MarkInboxAssigneeNotified records the last assignee notified in the
// conversation context and reports whether this call changed it.
func (s *Store) MarkInboxAssigneeNotified(ctx context.Context, convID, assigneeID string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2 FOR UPDATE`, convID, projectID))
	if err != nil {
		return false, err
	}
	ctxMap := map[string]any{}
	_ = json.Unmarshal(conv.Context, &ctxMap)
	if prev, _ := ctxMap["_notifiedAssignee"].(string); prev == assigneeID {
		return false, nil
	}
	ctxMap["_notifiedAssignee"] = assigneeID
	raw, err := json.Marshal(ctxMap)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET context = $3::jsonb WHERE id = $1 AND project_id = $2`, convID, projectID, string(raw)); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// InboxAssigneeNotified reports whether the assignee was already notified.
func (s *Store) InboxAssigneeNotified(ctx context.Context, conv Conversation, assigneeID string) bool {
	ctxMap := map[string]any{}
	_ = json.Unmarshal(conv.Context, &ctxMap)
	prev, _ := ctxMap["_notifiedAssignee"].(string)
	return prev == assigneeID
}

// InboxAutoReplyCandidates lists conversations in the current project that
// have a prepared reply whose linked issue or incident is resolved and have
// not had the automatic reply stored yet.
func (s *Store) InboxAutoReplyCandidates(ctx context.Context) ([]Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+conversationColumns+` FROM conversations
		WHERE project_id = $1 AND status <> 'resolved'
		  AND (linked_issue_id IS NOT NULL OR linked_incident_id IS NOT NULL)
		ORDER BY updated_at LIMIT 100`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		conv, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		if conv.LinkedIssueID != nil && *conv.LinkedIssueID != "" {
			var has bool
			if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE project_id = $1 AND conversation_id = $2 AND channel = $3 AND channel_message_id = $4)`,
				projectID, conv.ID, conv.Channel, inboxAutoReplyKey(conv)).Scan(&has); err == nil && has {
				continue
			}
		} else if conv.LinkedIncidentID != nil && *conv.LinkedIncidentID != "" {
			var has bool
			if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE project_id = $1 AND conversation_id = $2 AND channel = $3 AND channel_message_id = $4)`,
				projectID, conv.ID, conv.Channel, inboxAutoReplyKey(conv)).Scan(&has); err == nil && has {
				continue
			}
		}
		if s.preparedInboxReply(ctx, projectID, conv) == "" {
			continue
		}
		out = append(out, conv)
	}
	return out, rows.Err()
}

// InboxAutoReplyKey is the stable idempotency key for a conversation's
// automatic closing reply.
func InboxAutoReplyKey(conv Conversation) string {
	entity := ""
	if conv.LinkedIssueID != nil {
		entity = *conv.LinkedIssueID
	} else if conv.LinkedIncidentID != nil {
		entity = *conv.LinkedIncidentID
	}
	return fmt.Sprintf("auto:%s:%s", conv.ID, entity)
}

func inboxAutoReplyKey(conv Conversation) string { return InboxAutoReplyKey(conv) }
