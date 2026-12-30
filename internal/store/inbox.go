package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// Customer is a workspace-scoped person who sent reports. The same person can
// be matched across projects by external_id then unique email.
type Customer struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"-"`
	ExternalID  string    `json:"externalId,omitempty"`
	Email       string    `json:"email"`
	Name        string    `json:"name"`
	Company     string    `json:"company,omitempty"`
	Tier        string    `json:"tier,omitempty"`
	FirstSeenAt time.Time `json:"firstSeenAt"`
	LastSeenAt  time.Time `json:"lastSeenAt"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Conversation is one project-scoped support thread. It links to issues and
// incidents but never turns into one.
type Conversation struct {
	ID                    string          `json:"id"`
	ProjectID             string          `json:"projectId"`
	CustomerID            string          `json:"customerId"`
	Subject               string          `json:"subject"`
	Status                string          `json:"status"`
	Priority              string          `json:"priority"`
	AssigneeUserID        *string         `json:"assigneeUserId,omitempty"`
	Team                  string          `json:"team,omitempty"`
	Channel               string          `json:"channel"`
	Labels                []string        `json:"labels"`
	LinkedIssueID         *string         `json:"linkedIssueId,omitempty"`
	LinkedIncidentID      *string         `json:"linkedIncidentId,omitempty"`
	Context               json.RawMessage `json:"context"`
	FullContext           json.RawMessage `json:"fullContext,omitempty"`
	LastMessageAt         time.Time       `json:"lastMessageAt"`
	LastCustomerMessageAt time.Time       `json:"lastCustomerMessageAt"`
	ResolvedAt            *time.Time      `json:"resolvedAt,omitempty"`
	CreatedAt             time.Time       `json:"createdAt"`
	UpdatedAt             time.Time       `json:"updatedAt"`
	Customer              *Customer       `json:"customer,omitempty"`
	Messages              []Message       `json:"messages,omitempty"`
	PreparedReply         string          `json:"preparedReply,omitempty"`
}

// Message is one customer, member or system entry in a conversation.
type Message struct {
	ID               string          `json:"id"`
	ProjectID        string          `json:"-"`
	ConversationID   string          `json:"conversationId"`
	AuthorKind       string          `json:"authorKind"`
	AuthorUserID     *string         `json:"authorUserId,omitempty"`
	AuthorName       string          `json:"authorName,omitempty"`
	Body             string          `json:"body"`
	Attachments      json.RawMessage `json:"attachments"`
	Channel          string          `json:"channel,omitempty"`
	ChannelMessageID string          `json:"channelMessageId,omitempty"`
	InReplyTo        string          `json:"inReplyTo,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
}

// RoutingRule is one ordered first-match routing rule for inbox reports.
type RoutingRule struct {
	ID         string          `json:"id"`
	ProjectID  string          `json:"projectId"`
	Name       string          `json:"name"`
	Position   int             `json:"position"`
	Conditions json.RawMessage `json:"conditions"`
	Action     json.RawMessage `json:"action"`
	Enabled    bool            `json:"enabled"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

// ReplyTarget sets response and resolution deadlines for a conversation
// priority, with optional business hours.
type ReplyTarget struct {
	ID               string          `json:"id"`
	ProjectID        string          `json:"projectId"`
	Name             string          `json:"name"`
	Priority         string          `json:"priority"`
	MinutesToReply   int             `json:"minutesToReply"`
	MinutesToResolve int             `json:"minutesToResolve"`
	BusinessHours    json.RawMessage `json:"businessHours"`
	Enabled          bool            `json:"enabled"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

// InboxAddress is the per-project inbound email address used by the email
// webhook. Only the webhook token hash is stored.
type InboxAddress struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Address   string    `json:"address"`
	CreatedAt time.Time `json:"createdAt"`
}

// InboxMiss is one missed reply or resolve target for an open conversation.
type InboxMiss struct {
	Conversation   Conversation `json:"conversation"`
	Kind           string       `json:"kind"`
	DueAt          time.Time    `json:"dueAt"`
	OverdueMinutes int          `json:"overdueMinutes"`
}

// InboxReportInput is the normalised report produced by every intake channel.
type InboxReportInput struct {
	Channel          string
	ChannelMessageID string
	Subject          string
	Body             string
	Attachments      json.RawMessage
	Context          json.RawMessage
	ExternalID       string
	Email            string
	Name             string
	Company          string
	Tier             string
	URL              string
	IssueID          string
	Fingerprint      string
	IncidentID       string
	InReplyTo        string
	References       []string
	OccurredAt       time.Time
}

var (
	inboxScriptStyle = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	inboxHTMLTags    = regexp.MustCompile(`(?s)<[^>]*>`)
	inboxSpaces      = regexp.MustCompile(`\n{4,}`)
	inboxEmailAddr   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
)

// SanitizeInboxBody strips HTML tags and control characters while keeping
// plain markdown-ish text, bounded to 20,000 characters.
func SanitizeInboxBody(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	raw = inboxScriptStyle.ReplaceAllString(raw, "")
	raw = inboxHTMLTags.ReplaceAllString(raw, "")
	var b strings.Builder
	for _, r := range raw {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f && !unicode.IsControl(r)) {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = inboxSpaces.ReplaceAllString(out, "\n\n\n")
	if utf8.RuneCountInString(out) > 20000 {
		out = string([]rune(out)[:20000])
	}
	return out
}

// ParseEmailAddress splits "Name <user@example.com>" into name and lowercased
// address.
func ParseEmailAddress(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	addr := ""
	if m := inboxEmailAddr.FindString(raw); m != "" {
		addr = strings.ToLower(m)
	}
	name := strings.TrimSpace(strings.Replace(raw, addr, "", 1))
	name = strings.TrimSpace(strings.Trim(name, "<>\"'"))
	if i := strings.Index(name, "<"); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	name = strings.Trim(name, "\" ")
	if len(name) > 120 {
		name = string([]rune(name)[:120])
	}
	return name, addr
}

func scanCustomer(row interface{ Scan(...any) error }) (Customer, error) {
	var c Customer
	err := row.Scan(&c.ID, &c.WorkspaceID, &c.ExternalID, &c.Email, &c.Name, &c.Company, &c.Tier,
		&c.FirstSeenAt, &c.LastSeenAt, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, ErrNotFound
	}
	return c, err
}

const customerColumns = `id, workspace_id, external_id, email, name, company, tier, first_seen_at, last_seen_at, created_at, updated_at`

func projectWorkspaceID(ctx context.Context, tx pgx.Tx, projectID string) (string, error) {
	var ws string
	if err := tx.QueryRow(ctx, `SELECT workspace_id FROM project WHERE id = $1`, projectID).Scan(&ws); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	return ws, nil
}

// UpsertInboxCustomer finds a customer by external id, then by unique email in
// the workspace, or creates a new one. Ambiguous shared emails never merge.
func UpsertInboxCustomer(ctx context.Context, tx pgx.Tx, workspaceID, externalID, email, name, company, tier string, now time.Time) (Customer, error) {
	externalID = strings.TrimSpace(externalID)
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	company = strings.TrimSpace(company)
	tier = strings.TrimSpace(tier)
	if utf8.RuneCountInString(externalID) > 200 || utf8.RuneCountInString(email) > 254 ||
		utf8.RuneCountInString(name) > 160 || utf8.RuneCountInString(company) > 160 || utf8.RuneCountInString(tier) > 60 {
		return Customer{}, ErrInvalid
	}
	if externalID == "" && email == "" && name == "" {
		return Customer{}, ErrInvalid
	}
	find := func(query string, args ...any) (*Customer, error) {
		c, err := scanCustomer(tx.QueryRow(ctx, query, args...))
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &c, nil
	}
	var existing *Customer
	var err error
	if externalID != "" {
		existing, err = find(`SELECT `+customerColumns+` FROM customers WHERE workspace_id = $1 AND external_id = $2 LIMIT 1`, workspaceID, externalID)
		if err != nil {
			return Customer{}, err
		}
	}
	if existing == nil && email != "" {
		rows, qerr := tx.Query(ctx, `SELECT `+customerColumns+` FROM customers WHERE workspace_id = $1 AND lower(email) = $2 ORDER BY created_at, id`, workspaceID, email)
		if qerr != nil {
			return Customer{}, qerr
		}
		matches := []Customer{}
		for rows.Next() {
			var c Customer
			if err := rows.Scan(&c.ID, &c.WorkspaceID, &c.ExternalID, &c.Email, &c.Name, &c.Company, &c.Tier, &c.FirstSeenAt, &c.LastSeenAt, &c.CreatedAt, &c.UpdatedAt); err != nil {
				rows.Close()
				return Customer{}, err
			}
			matches = append(matches, c)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return Customer{}, err
		}
		rows.Close()
		// A different non-empty external id must never merge two distinct people
		// who happen to share an email address.
		filtered := matches[:0]
		for _, c := range matches {
			if externalID != "" && c.ExternalID != "" && c.ExternalID != externalID {
				continue
			}
			filtered = append(filtered, c)
		}
		matches = filtered
		if len(matches) == 1 {
			existing = &matches[0]
		} else if len(matches) > 1 && externalID == "" {
			var anonymous []Customer
			for _, c := range matches {
				if c.ExternalID == "" {
					anonymous = append(anonymous, c)
				}
			}
			if len(anonymous) == 1 {
				existing = &anonymous[0]
			}
		}
	}
	if existing == nil {
		created, err := scanCustomer(tx.QueryRow(ctx, `
			INSERT INTO customers (id, workspace_id, external_id, email, name, company, tier, first_seen_at, last_seen_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)
			RETURNING `+customerColumns,
			id.New("cust"), workspaceID, externalID, email, name, company, tier, now.UTC()))
		if err != nil {
			if isUniqueViolation(err) && externalID != "" {
				// Concurrent create with the same external id: load the winner.
				c, ferr := scanCustomer(tx.QueryRow(ctx, `SELECT `+customerColumns+` FROM customers WHERE workspace_id = $1 AND external_id = $2`, workspaceID, externalID))
				if ferr == nil {
					return c, nil
				}
			}
			return Customer{}, err
		}
		return created, nil
	}
	// Update only supplied fields, keeping prior identity details.
	if externalID != "" && existing.ExternalID == "" {
		existing.ExternalID = externalID
	}
	if email != "" {
		existing.Email = email
	}
	if name != "" {
		existing.Name = name
	}
	if company != "" {
		existing.Company = company
	}
	if tier != "" {
		existing.Tier = tier
	}
	updated, err := scanCustomer(tx.QueryRow(ctx, `
		UPDATE customers SET external_id = $2, email = $3, name = $4, company = $5, tier = $6,
			last_seen_at = $7, updated_at = now()
		WHERE id = $1 RETURNING `+customerColumns,
		existing.ID, existing.ExternalID, existing.Email, existing.Name, existing.Company, existing.Tier, now.UTC()))
	if err != nil && isUniqueViolation(err) {
		return Customer{}, ErrExists
	}
	return updated, err
}

func inboxJSON(raw json.RawMessage, fallback string) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return json.RawMessage(fallback)
	}
	return raw
}

const conversationColumns = `id, project_id, customer_id, subject, status, priority, assignee_user_id, team,
	channel, labels, linked_issue_id, linked_incident_id, context, last_message_at, last_customer_message_at,
	resolved_at, created_at, updated_at`

func scanConversation(row interface{ Scan(...any) error }) (Conversation, error) {
	var c Conversation
	var labelsRaw []byte
	err := row.Scan(&c.ID, &c.ProjectID, &c.CustomerID, &c.Subject, &c.Status, &c.Priority, &c.AssigneeUserID,
		&c.Team, &c.Channel, &labelsRaw, &c.LinkedIssueID, &c.LinkedIncidentID, &c.Context,
		&c.LastMessageAt, &c.LastCustomerMessageAt, &c.ResolvedAt, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Conversation{}, ErrNotFound
	}
	if err != nil {
		return Conversation{}, err
	}
	c.Labels = []string{}
	if len(labelsRaw) > 0 {
		_ = json.Unmarshal(labelsRaw, &c.Labels)
	}
	return c, nil
}

const messageColumns = `id, project_id, conversation_id, author_kind, author_user_id, author_name, body,
	attachments, channel, channel_message_id, in_reply_to, created_at`

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var m Message
	err := row.Scan(&m.ID, &m.ProjectID, &m.ConversationID, &m.AuthorKind, &m.AuthorUserID, &m.AuthorName,
		&m.Body, &m.Attachments, &m.Channel, &m.ChannelMessageID, &m.InReplyTo, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	return m, err
}

var inboxPriorities = map[string]bool{"low": true, "normal": true, "high": true, "urgent": true}

// IngestInboxReport normalises one report, deduplicates by channel message id,
// identifies the customer, creates or reopens a conversation, stores the
// sanitised message and context, links issues/incidents and applies the first
// matching routing rule. It is safe to retry.
func (s *Store) IngestInboxReport(ctx context.Context, in InboxReportInput) (Conversation, Message, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, Message{}, false, err
	}
	in.Channel = strings.ToLower(strings.TrimSpace(in.Channel))
	if in.Channel == "" {
		in.Channel = "api"
	}
	in.Body = SanitizeInboxBody(in.Body)
	if in.Body == "" && in.Channel != "snippet" {
		return Conversation{}, Message{}, false, ErrInvalid
	}
	if in.Body == "" {
		in.Body = "Customer report"
	}
	in.Subject = strings.TrimSpace(in.Subject)
	if in.Subject == "" {
		if in.Name != "" {
			in.Subject = "Report from " + in.Name
		} else if in.Email != "" {
			in.Subject = "Report from " + in.Email
		} else {
			in.Subject = "Customer report"
		}
	}
	if utf8.RuneCountInString(in.Subject) > 200 {
		in.Subject = string([]rune(in.Subject)[:200])
	}
	if utf8.RuneCountInString(in.ChannelMessageID) > 300 {
		return Conversation{}, Message{}, false, ErrInvalid
	}
	now := time.Now().UTC()
	if !in.OccurredAt.IsZero() {
		now = in.OccurredAt.UTC()
	}
	in.Context = inboxJSON(in.Context, `{}`)
	in.Attachments = inboxJSON(in.Attachments, `[]`)

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Conversation{}, Message{}, false, err
	}
	defer tx.Rollback(ctx)
	workspaceID, err := projectWorkspaceID(ctx, tx, projectID)
	if err != nil {
		return Conversation{}, Message{}, false, err
	}
	if in.ChannelMessageID != "" {
		existing, err := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messages
			WHERE project_id = $1 AND channel = $2 AND channel_message_id = $3`,
			projectID, in.Channel, in.ChannelMessageID))
		if err == nil {
			conv, cerr := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, existing.ConversationID, projectID))
			if cerr != nil {
				return Conversation{}, Message{}, false, cerr
			}
			if err := tx.Commit(ctx); err != nil {
				return Conversation{}, Message{}, false, err
			}
			return conv, existing, true, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Conversation{}, Message{}, false, err
		}
	}
	customer, err := UpsertInboxCustomer(ctx, tx, workspaceID, in.ExternalID, in.Email, in.Name, in.Company, in.Tier, now)
	if err != nil {
		return Conversation{}, Message{}, false, err
	}

	var conversation Conversation
	found := false
	if in.Channel == "email" {
		refs := append([]string{}, in.InReplyTo)
		refs = append(refs, in.References...)
		for _, ref := range refs {
			ref = strings.TrimSpace(ref)
			if ref == "" || len(ref) > 300 {
				continue
			}
			var convID string
			err := tx.QueryRow(ctx, `SELECT conversation_id FROM messages WHERE project_id = $1 AND channel = 'email' AND channel_message_id = $2 LIMIT 1`, projectID, ref).Scan(&convID)
			if err == nil {
				conv, cerr := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, convID, projectID))
				if cerr == nil {
					conversation = conv
					found = true
					break
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return Conversation{}, Message{}, false, err
			}
		}
	} else if in.Channel == "snippet" || in.Channel == "sentry_feedback" {
		conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations
			WHERE project_id = $1 AND customer_id = $2 AND channel = $3 AND status <> 'resolved'
			  AND last_message_at >= $4
			ORDER BY last_message_at DESC, id DESC LIMIT 1`,
			projectID, customer.ID, in.Channel, now.Add(-24*time.Hour)))
		if err == nil {
			conversation = conv
			found = true
		} else if !errors.Is(err, ErrNotFound) {
			return Conversation{}, Message{}, false, err
		}
	}
	if !found {
		labels := []string{}
		labelsJSON, _ := json.Marshal(labels)
		ctxRaw := in.Context
		if len(ctxRaw) == 0 {
			ctxRaw = json.RawMessage(`{}`)
		}
		conversation, err = scanConversation(tx.QueryRow(ctx, `
			INSERT INTO conversations (id, project_id, customer_id, subject, status, priority, channel, labels, context,
				last_message_at, last_customer_message_at, created_at, updated_at)
			VALUES ($1,$2,$3,$4,'open','normal',$5,$6::jsonb,$7::jsonb,$8,$8,$8,$8)
			RETURNING `+conversationColumns,
			id.New("conv"), projectID, customer.ID, in.Subject, in.Channel, string(labelsJSON), string(ctxRaw), now))
		if err != nil {
			return Conversation{}, Message{}, false, err
		}
	} else {
		// Merge incoming Lite context keys and reopen a resolved conversation.
		merged := map[string]any{}
		_ = json.Unmarshal(conversation.Context, &merged)
		incoming := map[string]any{}
		_ = json.Unmarshal(in.Context, &incoming)
		for k, v := range incoming {
			merged[k] = v
		}
		ctxRaw, _ := json.Marshal(merged)
		conversation, err = scanConversation(tx.QueryRow(ctx, `
			UPDATE conversations SET context = $3::jsonb,
				status = CASE WHEN status = 'resolved' THEN 'open' ELSE status END,
				resolved_at = CASE WHEN status = 'resolved' THEN NULL ELSE resolved_at END,
				updated_at = now()
			WHERE id = $1 AND project_id = $2 RETURNING `+conversationColumns,
			conversation.ID, projectID, string(ctxRaw)))
		if err != nil {
			return Conversation{}, Message{}, false, err
		}
	}

	msg, err := scanMessage(tx.QueryRow(ctx, `
		INSERT INTO messages (id, project_id, conversation_id, author_kind, author_name, body, attachments,
			channel, channel_message_id, in_reply_to, created_at)
		VALUES ($1,$2,$3,'customer',$4,$5,$6::jsonb,$7,$8,$9,$10)
		RETURNING `+messageColumns,
		id.New("msg"), projectID, conversation.ID, firstNonEmpty(customer.Name, customer.Email), in.Body,
		string(in.Attachments), in.Channel, in.ChannelMessageID, in.InReplyTo, now))
	if err != nil {
		if isUniqueViolation(err) && in.ChannelMessageID != "" {
			existing, ferr := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messages WHERE project_id = $1 AND channel = $2 AND channel_message_id = $3`, projectID, in.Channel, in.ChannelMessageID))
			if ferr == nil {
				conv, cerr := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, existing.ConversationID, projectID))
				if cerr == nil {
					_ = tx.Commit(ctx)
					return conv, existing, true, nil
				}
			}
		}
		return Conversation{}, Message{}, false, err
	}

	// Link known issue by explicit id or fingerprint; never fail intake on a miss.
	linkedIssue := conversation.LinkedIssueID
	if in.IssueID != "" {
		var issueID string
		if err := tx.QueryRow(ctx, `SELECT id FROM issues WHERE id = $1 AND project_id = $2`, in.IssueID, projectID).Scan(&issueID); err == nil {
			linkedIssue = &issueID
		}
	} else if in.Fingerprint != "" && linkedIssue == nil {
		var issueID string
		if err := tx.QueryRow(ctx, `SELECT id FROM issues WHERE project_id = $1 AND (group_key = $2 OR last_event_id = $2 OR id = $2) LIMIT 1`, projectID, in.Fingerprint).Scan(&issueID); err == nil {
			linkedIssue = &issueID
		}
	}
	linkedIncident := conversation.LinkedIncidentID
	if in.IncidentID != "" {
		var incID string
		if err := tx.QueryRow(ctx, `SELECT id FROM incidents WHERE id = $1 AND project_id = $2`, in.IncidentID, projectID).Scan(&incID); err == nil {
			linkedIncident = &incID
		}
	} else if in.URL != "" && linkedIncident == nil {
		host := ""
		if u, perr := urlHost(in.URL); perr == nil {
			host = u
		}
		if host != "" {
			var incID string
			if err := tx.QueryRow(ctx, `
				SELECT i.id FROM incidents i JOIN monitors m ON m.id = i.monitor_id
				WHERE i.project_id = $1 AND i.state = 'open' AND m.target ILIKE '%' || $2 || '%'
				ORDER BY i.started_at DESC LIMIT 1`, projectID, host).Scan(&incID); err == nil {
				linkedIncident = &incID
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE conversations SET
			subject = CASE WHEN subject = '' THEN $3 ELSE subject END,
			status = CASE WHEN status = 'resolved' THEN 'open' ELSE status END,
			resolved_at = CASE WHEN status = 'resolved' THEN NULL ELSE resolved_at END,
			linked_issue_id = COALESCE($4, linked_issue_id),
			linked_incident_id = COALESCE($5, linked_incident_id),
			last_message_at = $6,
			last_customer_message_at = $6,
			updated_at = now()
		WHERE id = $1 AND project_id = $2`,
		conversation.ID, projectID, in.Subject, linkedIssue, linkedIncident, now); err != nil {
		return Conversation{}, Message{}, false, err
	}

	if err := applyInboxRouting(ctx, tx, projectID, workspaceID, conversation.ID, in, customer); err != nil {
		return Conversation{}, Message{}, false, err
	}
	conversation, err = scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, conversation.ID, projectID))
	if err != nil {
		return Conversation{}, Message{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Conversation{}, Message{}, false, err
	}
	return conversation, msg, false, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func urlHost(raw string) (string, error) {
	var u struct {
		Host string
	}
	parsed, err := parseURL(raw)
	if err != nil {
		return "", err
	}
	u.Host = parsed
	return u.Host, nil
}

func parseURL(raw string) (string, error) {
	// Minimal host extraction without importing net/url into hot helpers.
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	} else {
		return "", errors.New("not a url")
	}
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		raw = raw[:i]
	}
	if i := strings.Index(raw, "@"); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.Index(raw, ":"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.ToLower(raw)
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("invalid host")
	}
	return raw, nil
}

type inboxRouteConditions struct {
	Channel        string `json:"channel"`
	Keyword        string `json:"keyword"`
	URL            string `json:"url"`
	Service        string `json:"service"`
	CustomerTier   string `json:"customerTier"`
	LinkedIssue    string `json:"linkedIssue"`
	BusinessHours  *bool  `json:"businessHours"`
	SubjectKeyword string `json:"subjectKeyword"`
}

type inboxRouteAction struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

func applyInboxRouting(ctx context.Context, tx pgx.Tx, projectID, workspaceID, conversationID string, in InboxReportInput, customer Customer) error {
	rows, err := tx.Query(ctx, `SELECT id, conditions, action FROM routing_rules
		WHERE project_id = $1 AND enabled = true ORDER BY position, created_at, id`, projectID)
	if err != nil {
		return err
	}
	type rule struct {
		id     string
		cond   inboxRouteConditions
		action inboxRouteAction
	}
	rules := []rule{}
	for rows.Next() {
		var rid string
		var condRaw, actionRaw []byte
		if err := rows.Scan(&rid, &condRaw, &actionRaw); err != nil {
			rows.Close()
			return err
		}
		var r rule
		r.id = rid
		_ = json.Unmarshal(condRaw, &r.cond)
		_ = json.Unmarshal(actionRaw, &r.action)
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, conversationID, projectID))
	if err != nil {
		return err
	}
	bodyLower := strings.ToLower(in.Body)
	subjectLower := strings.ToLower(conv.Subject)
	urlLower := strings.ToLower(in.URL)
	linkedIssue := ""
	if conv.LinkedIssueID != nil {
		linkedIssue = *conv.LinkedIssueID
	}
	for _, r := range rules {
		c := r.cond
		if c.Channel != "" && !strings.EqualFold(c.Channel, in.Channel) {
			continue
		}
		if c.Keyword != "" && !strings.Contains(bodyLower, strings.ToLower(c.Keyword)) && !strings.Contains(subjectLower, strings.ToLower(c.Keyword)) {
			continue
		}
		if c.SubjectKeyword != "" && !strings.Contains(subjectLower, strings.ToLower(c.SubjectKeyword)) {
			continue
		}
		if c.URL != "" && !strings.Contains(urlLower, strings.ToLower(c.URL)) {
			continue
		}
		if c.Service != "" && !strings.Contains(bodyLower, strings.ToLower(c.Service)) && !strings.Contains(urlLower, strings.ToLower(c.Service)) {
			continue
		}
		if c.CustomerTier != "" && !strings.EqualFold(c.CustomerTier, customer.Tier) {
			continue
		}
		if c.LinkedIssue != "" && linkedIssue != c.LinkedIssue {
			continue
		}
		if c.BusinessHours != nil {
			// Evaluate with UTC default when no timezone is supplied.
			inside := inboxBusinessHoursNow(time.Now().UTC(), inboxBusinessHours{Enabled: true})
			if inside != *c.BusinessHours {
				continue
			}
		}
		// First match wins: apply exactly one action and stop.
		action := r.action
		switch strings.ToLower(strings.TrimSpace(action.Type)) {
		case "assign_member":
			value := strings.TrimSpace(action.Value)
			var uid string
			err := tx.QueryRow(ctx, `
				SELECT u.id FROM users u JOIN workspace_member wm ON wm.user_id = u.id
				WHERE wm.workspace_id = $1 AND (u.id = $2 OR lower(u.email) = lower($2) OR lower(u.name) = lower($2))
				LIMIT 1`, workspaceID, value).Scan(&uid)
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE conversations SET assignee_user_id = $3 WHERE id = $1 AND project_id = $2`, conversationID, projectID, uid); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		case "assign_team":
			team := strings.TrimSpace(action.Value)
			if team != "" {
				if conv.Team == team && conv.AssigneeUserID != nil {
					break
				}
				var uid string
				err := tx.QueryRow(ctx, `
					SELECT wm.user_id FROM workspace_member wm
					LEFT JOIN conversations c ON c.assignee_user_id = wm.user_id AND c.project_id = $2 AND c.team = $3 AND c.status <> 'resolved'
					WHERE wm.workspace_id = $1
					GROUP BY wm.user_id
					ORDER BY count(c.id), wm.user_id
					LIMIT 1`, workspaceID, projectID, team).Scan(&uid)
				if err == nil {
					if _, err := tx.Exec(ctx, `UPDATE conversations SET team = $3, assignee_user_id = $4 WHERE id = $1 AND project_id = $2`, conversationID, projectID, team, uid); err != nil {
						return err
					}
				} else if errors.Is(err, pgx.ErrNoRows) {
					if _, err := tx.Exec(ctx, `UPDATE conversations SET team = $3 WHERE id = $1 AND project_id = $2`, conversationID, projectID, team); err != nil {
						return err
					}
				} else {
					return err
				}
			}
		case "assign_oncall":
			uid, err := resolveOnCallUserIDTx(ctx, tx, workspaceID, projectID, time.Now().UTC())
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.QueryRow(ctx, `
					SELECT u.id FROM users u JOIN workspace_member wm ON wm.user_id = u.id
					WHERE wm.workspace_id = $1 AND wm.role = 'owner'
					ORDER BY u.created_at, u.id LIMIT 1`, workspaceID).Scan(&uid)
			}
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE conversations SET assignee_user_id = $3 WHERE id = $1 AND project_id = $2`, conversationID, projectID, uid); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		case "set_priority":
			priority := strings.ToLower(strings.TrimSpace(action.Value))
			if inboxPriorities[priority] {
				if _, err := tx.Exec(ctx, `UPDATE conversations SET priority = $3 WHERE id = $1 AND project_id = $2`, conversationID, projectID, priority); err != nil {
					return err
				}
			}
		case "add_label":
			label := strings.TrimSpace(action.Value)
			labels := append([]string{}, conv.Labels...)
			if label != "" && !stringSliceContains(labels, label) {
				labels = append(labels, label)
				raw, _ := json.Marshal(labels)
				if _, err := tx.Exec(ctx, `UPDATE conversations SET labels = $3::jsonb WHERE id = $1 AND project_id = $2`, conversationID, projectID, string(raw)); err != nil {
					return err
				}
			}
		}
		break
	}
	return nil
}

func (s *Store) ListConversations(ctx context.Context, status, assignee, channel, search string, limit int) ([]Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := `SELECT ` + conversationColumns + ` FROM conversations c`
	args := []any{projectID}
	where := []string{"c.project_id = $1"}
	if status = strings.TrimSpace(status); status != "" {
		if status != "open" && status != "waiting" && status != "resolved" {
			return nil, ErrInvalid
		}
		args = append(args, status)
		where = append(where, fmt.Sprintf("c.status = $%d", len(args)))
	}
	if assignee = strings.TrimSpace(assignee); assignee != "" {
		if assignee == "unassigned" {
			where = append(where, "c.assignee_user_id IS NULL")
		} else {
			args = append(args, assignee)
			where = append(where, fmt.Sprintf("c.assignee_user_id = $%d", len(args)))
		}
	}
	if channel = strings.TrimSpace(channel); channel != "" {
		args = append(args, channel)
		where = append(where, fmt.Sprintf("c.channel = $%d", len(args)))
	}
	if search = strings.TrimSpace(search); search != "" {
		args = append(args, "%"+strings.ToLower(search)+"%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(lower(c.subject) LIKE $%d OR EXISTS (
			SELECT 1 FROM customers cu WHERE cu.id = c.customer_id AND (lower(cu.name) LIKE $%d OR lower(cu.email) LIKE $%d)))`, n, n, n))
	}
	args = append(args, limit)
	query += ` WHERE ` + strings.Join(where, " AND ") + ` ORDER BY c.updated_at DESC, c.id DESC LIMIT $` + fmt.Sprint(len(args))
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	// Load every conversation's customer in one query instead of one query per row.
	ids := make([]string, 0, len(out))
	seen := map[string]bool{}
	for _, conv := range out {
		if conv.CustomerID == "" || seen[conv.CustomerID] {
			continue
		}
		seen[conv.CustomerID] = true
		ids = append(ids, conv.CustomerID)
	}
	if len(ids) == 0 {
		return out, nil
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return out, nil
	}
	custRows, err := s.db.Query(ctx, `SELECT `+customerColumns+` FROM customers WHERE workspace_id = $1 AND id = ANY($2)`, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Customer, len(ids))
	for custRows.Next() {
		cust, err := scanCustomer(custRows)
		if err != nil {
			custRows.Close()
			return nil, err
		}
		byID[cust.ID] = cust
	}
	if err := custRows.Err(); err != nil {
		custRows.Close()
		return nil, err
	}
	custRows.Close()
	for i := range out {
		if cust, ok := byID[out[i].CustomerID]; ok {
			out[i].Customer = &cust
		}
	}
	return out, nil
}

// GetConversation loads one conversation with its customer, messages and any
// prepared close-the-loop reply.
func (s *Store) GetConversation(ctx context.Context, conversationID string) (Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, err
	}
	conv, err := scanConversation(s.db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, conversationID, projectID))
	if err != nil {
		return Conversation{}, err
	}
	if cust, err := s.GetCustomer(ctx, conv.CustomerID); err == nil {
		conv.Customer = &cust
	}
	rows, err := s.db.Query(ctx, `SELECT `+messageColumns+` FROM messages WHERE conversation_id = $1 AND project_id = $2 ORDER BY created_at, id`, conversationID, projectID)
	if err != nil {
		return Conversation{}, err
	}
	conv.Messages = []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return Conversation{}, err
		}
		conv.Messages = append(conv.Messages, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Conversation{}, err
	}
	rows.Close()
	conv.PreparedReply = s.preparedInboxReply(ctx, projectID, conv)
	return conv, nil
}

func (s *Store) preparedInboxReply(ctx context.Context, projectID string, conv Conversation) string {
	if conv.LinkedIssueID != nil && *conv.LinkedIssueID != "" {
		var status, release string
		var resolvedAt *time.Time
		var title string
		if err := s.db.QueryRow(ctx, `SELECT status, resolved_in_release, resolved_at, title FROM issues WHERE id = $1 AND project_id = $2`, *conv.LinkedIssueID, projectID).
			Scan(&status, &release, &resolvedAt, &title); err == nil && (status == "resolved" || release != "") {
			when := conv.UpdatedAt.UTC().Format("15:04")
			if resolvedAt != nil {
				when = resolvedAt.UTC().Format("15:04")
			}
			if release != "" {
				return fmt.Sprintf("Fixed in %s, live since %s UTC.", release, when)
			}
			return fmt.Sprintf("%s is marked resolved as of %s UTC.", title, when)
		}
	}
	if conv.LinkedIncidentID != nil && *conv.LinkedIncidentID != "" {
		var state, title string
		var resolvedAt *time.Time
		if err := s.db.QueryRow(ctx, `SELECT state, title, resolved_at FROM incidents WHERE id = $1 AND project_id = $2`, *conv.LinkedIncidentID, projectID).
			Scan(&state, &title, &resolvedAt); err == nil && state == "resolved" {
			when := conv.UpdatedAt.UTC().Format("15:04")
			if resolvedAt != nil {
				when = resolvedAt.UTC().Format("15:04")
			}
			return fmt.Sprintf("Incident %q resolved at %s UTC.", title, when)
		}
	}
	return ""
}

func (s *Store) GetCustomer(ctx context.Context, customerID string) (Customer, error) {
	var workspaceID string
	projectID, err := s.projectFor(ctx)
	if err == nil {
		_ = s.db.QueryRow(ctx, `SELECT workspace_id FROM project WHERE id = $1`, projectID).Scan(&workspaceID)
	}
	if workspaceID != "" {
		cust, err := scanCustomer(s.db.QueryRow(ctx, `SELECT `+customerColumns+` FROM customers WHERE id = $1 AND workspace_id = $2`, customerID, workspaceID))
		if err == nil {
			return cust, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Customer{}, err
		}
	}
	return scanCustomer(s.db.QueryRow(ctx, `SELECT `+customerColumns+` FROM customers WHERE id = $1`, customerID))
}

// UpdateConversation updates workflow fields for the current project.
func (s *Store) UpdateConversation(ctx context.Context, convID string, status, priority *string, assignee *string, clearAssignee bool, team *string, labels *[]string) (Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, err
	}
	cur, err := scanConversation(s.db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, convID, projectID))
	if err != nil {
		return Conversation{}, err
	}
	next := cur
	if status != nil {
		st := strings.ToLower(strings.TrimSpace(*status))
		if st != "open" && st != "waiting" && st != "resolved" {
			return Conversation{}, ErrInvalid
		}
		next.Status = st
	}
	if priority != nil {
		pr := strings.ToLower(strings.TrimSpace(*priority))
		if !inboxPriorities[pr] {
			return Conversation{}, ErrInvalid
		}
		next.Priority = pr
	}
	if assignee != nil {
		uid := strings.TrimSpace(*assignee)
		if uid != "" {
			next.AssigneeUserID = &uid
		} else {
			next.AssigneeUserID = nil
		}
	}
	if clearAssignee {
		next.AssigneeUserID = nil
	}
	if team != nil {
		next.Team = strings.TrimSpace(*team)
	}
	if labels != nil {
		next.Labels = append([]string{}, (*labels)...)
	}
	labelsJSON, _ := json.Marshal(next.Labels)
	updated, err := scanConversation(s.db.QueryRow(ctx, `
		UPDATE conversations SET status = $3, priority = $4, assignee_user_id = $5, team = $6, labels = $7::jsonb,
			resolved_at = CASE WHEN $3 = 'resolved' AND resolved_at IS NULL THEN now() WHEN $3 <> 'resolved' THEN NULL ELSE resolved_at END,
			updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+conversationColumns,
		convID, projectID, next.Status, next.Priority, next.AssigneeUserID, next.Team, string(labelsJSON)))
	if err != nil {
		return Conversation{}, err
	}
	return updated, nil
}

// LinkConversation links or clears the issue and incident on a conversation.
func (s *Store) LinkConversation(ctx context.Context, convID string, issueID *string, clearIssue bool, incidentID *string, clearIncident bool) (Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, err
	}
	cur, err := scanConversation(s.db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, convID, projectID))
	if err != nil {
		return Conversation{}, err
	}
	nextIssue := cur.LinkedIssueID
	if clearIssue {
		nextIssue = nil
	}
	if issueID != nil && strings.TrimSpace(*issueID) != "" {
		var exists string
		if err := s.db.QueryRow(ctx, `SELECT id FROM issues WHERE id = $1 AND project_id = $2`, strings.TrimSpace(*issueID), projectID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
			return Conversation{}, ErrNotFound
		} else if err != nil {
			return Conversation{}, err
		}
		nextIssue = &exists
	}
	nextIncident := cur.LinkedIncidentID
	if clearIncident {
		nextIncident = nil
	}
	if incidentID != nil && strings.TrimSpace(*incidentID) != "" {
		var exists string
		if err := s.db.QueryRow(ctx, `SELECT id FROM incidents WHERE id = $1 AND project_id = $2`, strings.TrimSpace(*incidentID), projectID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
			return Conversation{}, ErrNotFound
		} else if err != nil {
			return Conversation{}, err
		}
		nextIncident = &exists
	}
	return scanConversation(s.db.QueryRow(ctx, `
		UPDATE conversations SET linked_issue_id = $3, linked_incident_id = $4, updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+conversationColumns,
		convID, projectID, nextIssue, nextIncident))
}

// UpdateConversationContext merges fields into the stored context JSON of one
// conversation in the resolved project. It preserves the Lite keys already
// present and bounds the merged document size.
func (s *Store) UpdateConversationContext(ctx context.Context, convID string, fields map[string]any) (Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, err
	}
	if len(fields) == 0 {
		return scanConversation(s.db.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2`, convID, projectID))
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Conversation{}, err
	}
	defer tx.Rollback(ctx)
	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2 FOR UPDATE`, convID, projectID))
	if err != nil {
		return Conversation{}, err
	}
	ctxMap := map[string]any{}
	if len(conv.Context) > 0 {
		_ = json.Unmarshal(conv.Context, &ctxMap)
		if ctxMap == nil {
			ctxMap = map[string]any{}
		}
	}
	for k, v := range fields {
		if strings.TrimSpace(k) == "" {
			continue
		}
		ctxMap[k] = v
	}
	raw, err := json.Marshal(ctxMap)
	if err != nil {
		return Conversation{}, err
	}
	if len(raw) > 256*1024 {
		return Conversation{}, ErrInvalid
	}
	updated, err := scanConversation(tx.QueryRow(ctx, `
		UPDATE conversations SET context = $3::jsonb
		WHERE id = $1 AND project_id = $2 RETURNING `+conversationColumns,
		convID, projectID, string(raw)))
	if err != nil {
		return Conversation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Conversation{}, err
	}
	return updated, nil
}

// AddInboxMessage appends a member or system message. Member email replies
// enqueue one outbox row keyed by the message id (idempotent).
func (s *Store) AddInboxMessage(ctx context.Context, convID, authorKind, authorUserID, authorName, body string, attachments json.RawMessage, requestKey string) (Conversation, Message, InboxOutboxItem, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	authorKind = strings.ToLower(strings.TrimSpace(authorKind))
	if authorKind != "member" && authorKind != "system" {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, ErrInvalid
	}
	body = SanitizeInboxBody(body)
	if body == "" {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, ErrInvalid
	}
	attachments = inboxJSON(attachments, `[]`)
	requestKey = strings.TrimSpace(requestKey)
	if len(requestKey) > 300 {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	defer tx.Rollback(ctx)
	conv, err := scanConversation(tx.QueryRow(ctx, `SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND project_id = $2 FOR UPDATE`, convID, projectID))
	if err != nil {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	if requestKey != "" {
		existing, serr := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messages WHERE project_id = $1 AND channel = $2 AND channel_message_id = $3`, projectID, conv.Channel, requestKey))
		if serr == nil {
			out, _ := scanInboxOutbox(tx.QueryRow(ctx, `SELECT `+inboxOutboxColumns+` FROM inbox_outbox WHERE message_id = $1`, existing.ID))
			_ = tx.Commit(ctx)
			return conv, existing, out, true, nil
		}
		if !errors.Is(serr, ErrNotFound) {
			return Conversation{}, Message{}, InboxOutboxItem{}, false, serr
		}
	}
	var userID *string
	if authorKind == "member" && strings.TrimSpace(authorUserID) != "" {
		u := strings.TrimSpace(authorUserID)
		userID = &u
	}
	inReplyTo := ""
	if conv.Channel == "email" {
		_ = tx.QueryRow(ctx, `SELECT channel_message_id FROM messages WHERE conversation_id = $1 AND project_id = $2 AND author_kind = 'customer' AND channel_message_id <> '' ORDER BY created_at DESC, id DESC LIMIT 1`, conv.ID, projectID).Scan(&inReplyTo)
	}
	msg, err := scanMessage(tx.QueryRow(ctx, `
		INSERT INTO messages (id, project_id, conversation_id, author_kind, author_user_id, author_name, body, attachments, channel, channel_message_id, in_reply_to)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11) RETURNING `+messageColumns,
		id.New("msg"), projectID, conv.ID, authorKind, userID, strings.TrimSpace(authorName), body,
		string(attachments), conv.Channel, requestKey, inReplyTo))
	if err != nil {
		if isUniqueViolation(err) && requestKey != "" {
			existing, serr := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messages WHERE project_id = $1 AND channel = $2 AND channel_message_id = $3`, projectID, conv.Channel, requestKey))
			if serr == nil {
				out, _ := scanInboxOutbox(tx.QueryRow(ctx, `SELECT `+inboxOutboxColumns+` FROM inbox_outbox WHERE message_id = $1`, existing.ID))
				_ = tx.Commit(ctx)
				return conv, existing, out, true, nil
			}
		}
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	status := conv.Status
	if authorKind == "member" {
		status = "waiting"
	}
	updated, err := scanConversation(tx.QueryRow(ctx, `
		UPDATE conversations SET status = $3, resolved_at = NULL, last_message_at = now(), updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+conversationColumns, convID, projectID, status))
	if err != nil {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	var outbox InboxOutboxItem
	if authorKind == "member" {
		recipient := ""
		if updated.CustomerID != "" {
			if cust, cerr := scanCustomer(tx.QueryRow(ctx, `SELECT `+customerColumns+` FROM customers WHERE id = $1`, updated.CustomerID)); cerr == nil {
				recipient = cust.Email
			}
		}
		subject := updated.Subject
		if !strings.HasPrefix(strings.ToLower(subject), "re:") {
			subject = "Re: " + subject
		}
		outbox, err = scanInboxOutbox(tx.QueryRow(ctx, `
			INSERT INTO inbox_outbox (id, project_id, conversation_id, message_id, channel, recipient, subject, body)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (message_id) DO UPDATE SET message_id = EXCLUDED.message_id
			RETURNING `+inboxOutboxColumns,
			id.New("obx"), projectID, updated.ID, msg.ID, updated.Channel, recipient, subject, body))
		if err != nil {
			return Conversation{}, Message{}, InboxOutboxItem{}, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Conversation{}, Message{}, InboxOutboxItem{}, false, err
	}
	return updated, msg, outbox, false, nil
}

// InboxOutboxItem is one stored outbound reply delivery row.
type InboxOutboxItem struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"-"`
	ConversationID string     `json:"conversationId"`
	MessageID      string     `json:"messageId"`
	Channel        string     `json:"channel"`
	Recipient      string     `json:"recipient"`
	Subject        string     `json:"subject"`
	Body           string     `json:"-"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	LastError      string     `json:"lastError,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	SentAt         *time.Time `json:"sentAt,omitempty"`
}

const inboxOutboxColumns = `id, project_id, conversation_id, message_id, channel, recipient, subject, body, status, attempts, last_error, created_at, sent_at`

func scanInboxOutbox(row interface{ Scan(...any) error }) (InboxOutboxItem, error) {
	var o InboxOutboxItem
	err := row.Scan(&o.ID, &o.ProjectID, &o.ConversationID, &o.MessageID, &o.Channel, &o.Recipient,
		&o.Subject, &o.Body, &o.Status, &o.Attempts, &o.LastError, &o.CreatedAt, &o.SentAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxOutboxItem{}, ErrNotFound
	}
	return o, err
}

// GetInboxOutboxItem loads one outbox row for delivery.
func (s *Store) GetInboxOutboxItem(ctx context.Context, id string) (InboxOutboxItem, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return InboxOutboxItem{}, err
	}
	return scanInboxOutbox(s.db.QueryRow(ctx, `SELECT `+inboxOutboxColumns+` FROM inbox_outbox WHERE id = $1 AND project_id = $2`, id, projectID))
}

// MarkInboxOutbox updates delivery status after an attempt.
func (s *Store) MarkInboxOutbox(ctx context.Context, id, status, lastErr string) (InboxOutboxItem, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return InboxOutboxItem{}, err
	}
	if status != "pending" && status != "sent" && status != "failed" {
		return InboxOutboxItem{}, ErrInvalid
	}
	if runes := []rune(lastErr); len(runes) > 500 {
		lastErr = string(runes[:500])
	}
	return scanInboxOutbox(s.db.QueryRow(ctx, `
		UPDATE inbox_outbox SET status = $3, attempts = attempts + 1, last_error = $4,
			sent_at = CASE WHEN $3 = 'sent' THEN now() ELSE sent_at END
		WHERE id = $1 AND project_id = $2 RETURNING `+inboxOutboxColumns, id, projectID, status, lastErr))
}

// ListInboxOutbox lists outbox rows for the current project.
func (s *Store) ListInboxOutbox(ctx context.Context, conversationID string) ([]InboxOutboxItem, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+inboxOutboxColumns+` FROM inbox_outbox
		WHERE project_id = $1 AND ($2 = '' OR conversation_id = $2) ORDER BY created_at DESC, id DESC`, projectID, conversationID)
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

/* routing rules and reply targets */

const routingRuleColumns = `id, project_id, name, position, conditions, action, enabled, created_at, updated_at`

func scanRoutingRule(row interface{ Scan(...any) error }) (RoutingRule, error) {
	var r RoutingRule
	err := row.Scan(&r.ID, &r.ProjectID, &r.Name, &r.Position, &r.Conditions, &r.Action, &r.Enabled, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RoutingRule{}, ErrNotFound
	}
	return r, err
}

// ValidateInboxRule validates a routing rule's name, conditions and action.
func ValidateInboxRule(name string, conditions, action json.RawMessage) (string, json.RawMessage, json.RawMessage, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", nil, nil, ErrInvalid
	}
	if len(conditions) == 0 || len(conditions) > 8<<10 || !json.Valid(conditions) || len(action) == 0 || len(action) > 4<<10 || !json.Valid(action) {
		return "", nil, nil, ErrInvalid
	}
	var cond map[string]any
	if err := json.Unmarshal(conditions, &cond); err != nil || cond == nil {
		return "", nil, nil, ErrInvalid
	}
	allowed := map[string]bool{"channel": true, "keyword": true, "subjectKeyword": true, "url": true, "service": true, "customerTier": true, "linkedIssue": true, "businessHours": true}
	for k, v := range cond {
		if !allowed[k] {
			return "", nil, nil, ErrInvalid
		}
		if k == "businessHours" {
			if _, ok := v.(bool); !ok {
				return "", nil, nil, ErrInvalid
			}
			continue
		}
		s, ok := v.(string)
		if !ok || utf8.RuneCountInString(s) > 300 {
			return "", nil, nil, ErrInvalid
		}
	}
	var act map[string]any
	if err := json.Unmarshal(action, &act); err != nil || act == nil {
		return "", nil, nil, ErrInvalid
	}
	t, _ := act["type"].(string)
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "assign_member", "assign_team", "assign_oncall", "set_priority", "add_label":
	default:
		return "", nil, nil, ErrInvalid
	}
	if v, ok := act["value"]; ok {
		s, ok := v.(string)
		if !ok || utf8.RuneCountInString(s) > 300 {
			return "", nil, nil, ErrInvalid
		}
	}
	return name, conditions, action, nil
}

func (s *Store) ListRoutingRules(ctx context.Context) ([]RoutingRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+routingRuleColumns+` FROM routing_rules WHERE project_id = $1 ORDER BY position, created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoutingRule{}
	for rows.Next() {
		r, err := scanRoutingRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateRoutingRule(ctx context.Context, name string, position int, conditions, action json.RawMessage, enabled bool) (RoutingRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return RoutingRule{}, err
	}
	name, conditions, action, err = ValidateInboxRule(name, conditions, action)
	if err != nil {
		return RoutingRule{}, err
	}
	if position < 0 || position > 10000 {
		return RoutingRule{}, ErrInvalid
	}
	r, err := scanRoutingRule(s.db.QueryRow(ctx, `
		INSERT INTO routing_rules (id, project_id, name, position, conditions, action, enabled)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7) RETURNING `+routingRuleColumns,
		id.New("inboxr"), projectID, name, position, string(conditions), string(action), enabled))
	if err != nil && isUniqueViolation(err) {
		return RoutingRule{}, ErrExists
	}
	return r, err
}

// UpdateRoutingRule patches provided rule fields (name/position/conditions/action/enabled).
func (s *Store) UpdateRoutingRule(ctx context.Context, ruleID string, name *string, position *int, conditions, action *json.RawMessage, enabled *bool) (RoutingRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return RoutingRule{}, err
	}
	cur, err := scanRoutingRule(s.db.QueryRow(ctx, `SELECT `+routingRuleColumns+` FROM routing_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID))
	if err != nil {
		return RoutingRule{}, err
	}
	next := cur
	if name != nil {
		next.Name = *name
	}
	if position != nil {
		next.Position = *position
	}
	if conditions != nil {
		next.Conditions = *conditions
	}
	if action != nil {
		next.Action = *action
	}
	if enabled != nil {
		next.Enabled = *enabled
	}
	cleanName, cond, act, verr := ValidateInboxRule(next.Name, next.Conditions, next.Action)
	if verr != nil || next.Position < 0 || next.Position > 10000 {
		return RoutingRule{}, ErrInvalid
	}
	updated, err := scanRoutingRule(s.db.QueryRow(ctx, `
		UPDATE routing_rules SET name = $3, position = $4, conditions = $5::jsonb, action = $6::jsonb, enabled = $7, updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+routingRuleColumns,
		ruleID, projectID, cleanName, next.Position, string(cond), string(act), next.Enabled))
	if err != nil && isUniqueViolation(err) {
		return RoutingRule{}, ErrExists
	}
	return updated, err
}

func (s *Store) DeleteRoutingRule(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM routing_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const replyTargetColumns = `id, project_id, name, priority, minutes_to_reply, minutes_to_resolve, business_hours, enabled, created_at, updated_at`

func scanReplyTarget(row interface{ Scan(...any) error }) (ReplyTarget, error) {
	var t ReplyTarget
	err := row.Scan(&t.ID, &t.ProjectID, &t.Name, &t.Priority, &t.MinutesToReply, &t.MinutesToResolve, &t.BusinessHours, &t.Enabled, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReplyTarget{}, ErrNotFound
	}
	return t, err
}

type inboxBusinessHours struct {
	Enabled  bool   `json:"enabled"`
	Timezone string `json:"timezone"`
	Days     []int  `json:"days"`
	Start    string `json:"start"`
	End      string `json:"end"`
}

func validateBusinessHours(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`), nil
	}
	if len(raw) > 4<<10 || !json.Valid(raw) {
		return nil, ErrInvalid
	}
	var bh inboxBusinessHours
	if err := json.Unmarshal(raw, &bh); err != nil {
		return nil, ErrInvalid
	}
	if !bh.Enabled {
		return raw, nil
	}
	if bh.Timezone != "" {
		if _, err := time.LoadLocation(bh.Timezone); err != nil || len(bh.Timezone) > 80 {
			return nil, ErrInvalid
		}
	}
	if _, err := time.Parse("15:04", bh.Start); err != nil {
		return nil, ErrInvalid
	}
	if _, err := time.Parse("15:04", bh.End); err != nil || bh.End <= bh.Start {
		return nil, ErrInvalid
	}
	if len(bh.Days) > 7 {
		return nil, ErrInvalid
	}
	for _, d := range bh.Days {
		if d < 0 || d > 6 {
			return nil, ErrInvalid
		}
	}
	return raw, nil
}

func (s *Store) ListReplyTargets(ctx context.Context) ([]ReplyTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+replyTargetColumns+` FROM reply_targets WHERE project_id = $1 ORDER BY priority, name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplyTarget{}
	for rows.Next() {
		t, err := scanReplyTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ValidateInboxReplyTarget validates a reply target name, priority, minutes
// and business hours, returning canonicalized business hours JSON.
func ValidateInboxReplyTarget(name, priority string, minutesToReply, minutesToResolve int, businessHours json.RawMessage) (string, string, json.RawMessage, error) {
	name = strings.TrimSpace(name)
	priority = strings.ToLower(strings.TrimSpace(priority))
	if name == "" || utf8.RuneCountInString(name) > 120 || !inboxPriorities[priority] ||
		minutesToReply < 1 || minutesToReply > 43200 || minutesToResolve < 1 || minutesToResolve > 86400 {
		return "", "", nil, ErrInvalid
	}
	bh, err := validateBusinessHours(businessHours)
	if err != nil {
		return "", "", nil, err
	}
	return name, priority, bh, nil
}

func (s *Store) CreateReplyTarget(ctx context.Context, name, priority string, minutesToReply, minutesToResolve int, businessHours json.RawMessage, enabled bool) (ReplyTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ReplyTarget{}, err
	}
	name, priority, bh, err := ValidateInboxReplyTarget(name, priority, minutesToReply, minutesToResolve, businessHours)
	if err != nil {
		return ReplyTarget{}, err
	}
	t, err := scanReplyTarget(s.db.QueryRow(ctx, `
		INSERT INTO reply_targets (id, project_id, name, priority, minutes_to_reply, minutes_to_resolve, business_hours, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8) RETURNING `+replyTargetColumns,
		id.New("rtgt"), projectID, name, priority, minutesToReply, minutesToResolve, string(bh), enabled))
	if err != nil && isUniqueViolation(err) {
		return ReplyTarget{}, ErrExists
	}
	return t, err
}

func (s *Store) UpdateReplyTarget(ctx context.Context, targetID string, name, priority *string, minutesToReply, minutesToResolve *int, businessHours *json.RawMessage, enabled *bool) (ReplyTarget, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ReplyTarget{}, err
	}
	cur, err := scanReplyTarget(s.db.QueryRow(ctx, `SELECT `+replyTargetColumns+` FROM reply_targets WHERE id = $1 AND project_id = $2`, targetID, projectID))
	if err != nil {
		return ReplyTarget{}, err
	}
	next := cur
	if name != nil {
		next.Name = strings.TrimSpace(*name)
	}
	if priority != nil {
		next.Priority = strings.ToLower(strings.TrimSpace(*priority))
	}
	if minutesToReply != nil {
		next.MinutesToReply = *minutesToReply
	}
	if minutesToResolve != nil {
		next.MinutesToResolve = *minutesToResolve
	}
	if businessHours != nil {
		next.BusinessHours = *businessHours
	}
	if enabled != nil {
		next.Enabled = *enabled
	}
	cleanName, cleanPriority, bh, verr := ValidateInboxReplyTarget(next.Name, next.Priority, next.MinutesToReply, next.MinutesToResolve, next.BusinessHours)
	if verr != nil {
		return ReplyTarget{}, ErrInvalid
	}
	next.Name = cleanName
	next.Priority = cleanPriority
	updated, err := scanReplyTarget(s.db.QueryRow(ctx, `
		UPDATE reply_targets SET name = $3, priority = $4, minutes_to_reply = $5, minutes_to_resolve = $6,
			business_hours = $7::jsonb, enabled = $8, updated_at = now()
		WHERE id = $1 AND project_id = $2 RETURNING `+replyTargetColumns,
		targetID, projectID, next.Name, next.Priority, next.MinutesToReply, next.MinutesToResolve, string(bh), next.Enabled))
	if err != nil && isUniqueViolation(err) {
		return ReplyTarget{}, ErrExists
	}
	return updated, err
}

func (s *Store) DeleteReplyTarget(ctx context.Context, targetID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM reply_targets WHERE id = $1 AND project_id = $2`, targetID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func inboxBusinessHoursNow(now time.Time, bh inboxBusinessHours) bool {
	if !bh.Enabled {
		return true
	}
	loc, err := time.LoadLocation(bh.Timezone)
	if err != nil || bh.Timezone == "" {
		loc = time.UTC
	}
	local := now.In(loc)
	if len(bh.Days) > 0 {
		ok := false
		for _, d := range bh.Days {
			if d == int(local.Weekday()) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	start, err1 := time.Parse("15:04", bh.Start)
	end, err2 := time.Parse("15:04", bh.End)
	if err1 != nil || err2 != nil {
		return true
	}
	curMin := local.Hour()*60 + local.Minute()
	startMin := start.Hour()*60 + start.Minute()
	endMin := end.Hour()*60 + end.Minute()
	return curMin >= startMin && curMin < endMin
}

// AddBusinessMinutes adds duration to start while staying inside the configured
// business hours (local timezone, weekdays list, start/end).
func AddBusinessMinutes(start time.Time, minutes int, raw json.RawMessage) time.Time {
	if minutes <= 0 {
		return start
	}
	var bh inboxBusinessHours
	_ = json.Unmarshal(raw, &bh)
	if !bh.Enabled || bh.Start == "" || bh.End == "" {
		return start.Add(time.Duration(minutes) * time.Minute)
	}
	loc, err := time.LoadLocation(bh.Timezone)
	if err != nil || bh.Timezone == "" {
		loc = time.UTC
	}
	startClock, err1 := time.Parse("15:04", bh.Start)
	endClock, err2 := time.Parse("15:04", bh.End)
	if err1 != nil || err2 != nil {
		return start.Add(time.Duration(minutes) * time.Minute)
	}
	allowed := func(day time.Weekday) bool {
		if len(bh.Days) == 0 {
			return true
		}
		for _, d := range bh.Days {
			if d == int(day) {
				return true
			}
		}
		return false
	}
	cur := start.In(loc)
	remaining := minutes
	const guard = 366 * 48
	for i := 0; i < guard && remaining > 0; i++ {
		dayStart := time.Date(cur.Year(), cur.Month(), cur.Day(), startClock.Hour(), startClock.Minute(), 0, 0, loc)
		dayEnd := time.Date(cur.Year(), cur.Month(), cur.Day(), endClock.Hour(), endClock.Minute(), 0, 0, loc)
		if !allowed(cur.Weekday()) {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, startClock.Hour(), startClock.Minute(), 0, 0, loc)
			continue
		}
		if cur.Before(dayStart) {
			cur = dayStart
		}
		if !cur.Before(dayEnd) {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, startClock.Hour(), startClock.Minute(), 0, 0, loc)
			continue
		}
		avail := dayEnd.Sub(cur)
		need := time.Duration(remaining) * time.Minute
		if need <= avail {
			return cur.Add(need)
		}
		remaining -= int(avail / time.Minute)
		cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, startClock.Hour(), startClock.Minute(), 0, 0, loc)
	}
	return cur
}

// InboxMisses computes reply and resolve target misses for open/waiting
// conversations in the current project at now.
func (s *Store) InboxMisses(ctx context.Context, now time.Time) ([]InboxMiss, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	targets, err := s.ListReplyTargets(ctx)
	if err != nil {
		return nil, err
	}
	byPriority := map[string]ReplyTarget{}
	for _, t := range targets {
		if t.Enabled {
			byPriority[t.Priority] = t
		}
	}
	if len(byPriority) == 0 {
		return []InboxMiss{}, nil
	}
	rows, err := s.db.Query(ctx, `SELECT `+conversationColumns+` FROM conversations
		WHERE project_id = $1 AND status <> 'resolved' ORDER BY updated_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	convs := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		convs = append(convs, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := []InboxMiss{}
	for _, conv := range convs {
		target, ok := byPriority[conv.Priority]
		if !ok {
			continue
		}
		replyDue := AddBusinessMinutes(conv.LastCustomerMessageAt, target.MinutesToReply, target.BusinessHours)
		replySatisfied := false
		var lastMember *time.Time
		if err := s.db.QueryRow(ctx, `SELECT max(created_at) FROM messages WHERE conversation_id = $1 AND project_id = $2 AND author_kind IN ('member','system')`, conv.ID, projectID).Scan(&lastMember); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if lastMember != nil && !lastMember.Before(conv.LastCustomerMessageAt) {
			replySatisfied = true
		}
		if !replySatisfied && now.After(replyDue) {
			if cust, err := s.GetCustomer(ctx, conv.CustomerID); err == nil {
				conv.Customer = &cust
			}
			out = append(out, InboxMiss{Conversation: conv, Kind: "reply", DueAt: replyDue, OverdueMinutes: int(now.Sub(replyDue) / time.Minute)})
		}
		resolveDue := AddBusinessMinutes(conv.CreatedAt, target.MinutesToResolve, target.BusinessHours)
		if now.After(resolveDue) {
			if conv.Customer == nil {
				if cust, err := s.GetCustomer(ctx, conv.CustomerID); err == nil {
					conv.Customer = &cust
				}
			}
			out = append(out, InboxMiss{Conversation: conv, Kind: "resolve", DueAt: resolveDue, OverdueMinutes: int(now.Sub(resolveDue) / time.Minute)})
		}
	}
	return out, nil
}

/* inbound email addresses */

// GetInboxAddress returns the existing address for the current project.
func (s *Store) GetInboxAddress(ctx context.Context) (InboxAddress, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return InboxAddress{}, err
	}
	var a InboxAddress
	err = s.db.QueryRow(ctx, `SELECT id, project_id, address, created_at FROM inbox_addresses WHERE project_id = $1`, projectID).
		Scan(&a.ID, &a.ProjectID, &a.Address, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxAddress{}, ErrNotFound
	}
	return a, err
}

// CreateOrRotateInboxAddress generates a per-project inbound email address and
// a new webhook token. The plaintext token is returned once.
func (s *Store) CreateOrRotateInboxAddress(ctx context.Context) (InboxAddress, string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return InboxAddress{}, "", err
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return InboxAddress{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	hash := sha256.Sum256([]byte(token))
	addrSuffix := hex.EncodeToString(hash[:6])
	address := "inbox-" + addrSuffix + "@inbox.crowsnest.local"
	var a InboxAddress
	err = s.db.QueryRow(ctx, `
		INSERT INTO inbox_addresses (id, project_id, address, token_hash)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (project_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, address = EXCLUDED.address
		RETURNING id, project_id, address, created_at`,
		id.New("inboxaddr"), projectID, address, hash[:]).Scan(&a.ID, &a.ProjectID, &a.Address, &a.CreatedAt)
	return a, token, err
}

// ResolveInboxAddressByAddress looks up the project/token hash for an inbound
// recipient address without a tenant context.
func (s *Store) ResolveInboxAddressByAddress(ctx context.Context, address string) (string, []byte, error) {
	var projectID string
	var hash []byte
	err := s.db.QueryRow(ctx, `SELECT project_id, token_hash FROM inbox_addresses WHERE lower(address) = lower($1)`, strings.TrimSpace(address)).
		Scan(&projectID, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return projectID, hash, err
}

// VerifyInboxAddressToken compares a presented token with the stored hash.
func VerifyInboxAddressToken(presented string, hash []byte) bool {
	sum := sha256.Sum256([]byte(strings.TrimSpace(presented)))
	if len(hash) != len(sum) {
		return false
	}
	match := true
	for i := range sum {
		if sum[i] != hash[i] {
			match = false
		}
	}
	return match
}

// EscapeHTMLText is a tiny helper for tests and callers that render inbox text.
func EscapeHTMLText(s string) string { return html.EscapeString(s) }

// Base64TokenHash exposes the token hash format for tests.
func Base64TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// ListConversationsByCustomer lists conversations in the current project for
// one customer.
func (s *Store) ListConversationsByCustomer(ctx context.Context, customerID string, limit int) ([]Conversation, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.Query(ctx, `SELECT `+conversationColumns+` FROM conversations
		WHERE project_id = $1 AND customer_id = $2 ORDER BY updated_at DESC, id DESC LIMIT $3`, projectID, customerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
