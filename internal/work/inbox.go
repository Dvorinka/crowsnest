package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	inboximap "github.com/Dvorinka/crowsnest/internal/inbox/imap"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

type inboxJobPayload struct {
	WorkspaceID    string `json:"workspace_id"`
	ProjectID      string `json:"project_id"`
	ConversationID string `json:"conversation_id"`
}

func (d Deps) inboxJobProject(ctx context.Context, j jobs.Job) (Deps, context.Context, inboxJobPayload, error) {
	var p inboxJobPayload
	if len(j.Payload) > 0 {
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return d, ctx, p, fmt.Errorf("decode %s payload: %w", j.Kind, err)
		}
	}
	if p.ProjectID == "" {
		p.ProjectID = store.DefaultProjectID
	}
	if p.WorkspaceID == "" {
		p.WorkspaceID = j.WorkspaceID
	}
	scoped, scopedCtx, err := d.forJobProject(ctx, p.ProjectID, p.WorkspaceID)
	return scoped, scopedCtx, p, err
}

func (d Deps) inboxEnabled(ctx context.Context) bool {
	pm, err := d.Store.ProjectModuleByModule(ctx, "inbox")
	return err == nil && pm.Enabled
}

func (d Deps) inboxWatch(ctx context.Context, j jobs.Job) error {
	d, ctx, _, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) {
		return nil
	}
	misses, err := d.Store.InboxMisses(ctx, time.Now().UTC())
	if err != nil {
		return err
	}
	fresh, err := d.Store.RecordInboxMissNotices(ctx, misses)
	if err != nil {
		return err
	}
	if len(fresh) == 0 {
		return nil
	}
	settings, err := d.Store.InboxModuleSettings(ctx)
	if err != nil {
		return err
	}
	alert, _ := settings["alertOnMiss"].(bool)
	if !alert {
		return nil
	}
	var lines []string
	for _, m := range fresh {
		lines = append(lines, fmt.Sprintf("%s %s target overdue by %d minutes (conversation %s)", m.Kind, m.Conversation.Subject, m.OverdueMinutes, m.Conversation.ID))
	}
	payload, _ := json.Marshal(map[string]any{"misses": fresh})
	return d.queueEventNotifications(ctx, "down", "Inbox target missed", strings.Join(lines, "\n"), payload, notificationTarget{})
}

func (d Deps) inboxOutboxRetry(ctx context.Context, j jobs.Job) error {
	d, ctx, _, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) || strings.TrimSpace(d.SMTPURL) == "" {
		return nil
	}
	items, err := d.Store.RetryableInboxOutbox(ctx, 20)
	if err != nil {
		return err
	}
	sender := notify.New(d.SMTPURL, d.SecretKey, nil)
	for _, item := range items {
		status := "sent"
		msg := ""
		if err := sender.Send(ctx, notify.Channel{Kind: "email", Target: item.Recipient}, item.Subject, item.Body, nil); err != nil {
			status = "failed"
			msg = err.Error()
		}
		if _, err := d.Store.MarkInboxOutbox(ctx, item.ID, status, msg); err != nil {
			return err
		}
	}
	return nil
}

func (d Deps) inboxAutoreply(ctx context.Context, j jobs.Job) error {
	d, ctx, _, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) {
		return nil
	}
	settings, err := d.Store.InboxModuleSettings(ctx)
	if err != nil {
		return err
	}
	auto, _ := settings["autoSendPreparedReply"].(bool)
	if !auto {
		return nil
	}
	candidates, err := d.Store.InboxAutoReplyCandidates(ctx)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		conv, err := d.Store.GetConversation(ctx, candidate.ID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(conv.PreparedReply) == "" {
			continue
		}
		_, _, outbox, duplicate, err := d.Store.AddInboxMessage(ctx, conv.ID, "member", "", "Crowsnest", conv.PreparedReply, json.RawMessage(`[]`), store.InboxAutoReplyKey(conv))
		if err != nil {
			return err
		}
		if duplicate || conv.Channel != "email" || outbox.ID == "" || strings.TrimSpace(d.SMTPURL) == "" {
			continue
		}
		status := "sent"
		msg := ""
		sender := notify.New(d.SMTPURL, d.SecretKey, nil)
		if err := sender.Send(ctx, notify.Channel{Kind: "email", Target: outbox.Recipient}, outbox.Subject, outbox.Body, nil); err != nil {
			status = "failed"
			msg = err.Error()
		}
		if _, err := d.Store.MarkInboxOutbox(ctx, outbox.ID, status, msg); err != nil {
			return err
		}
	}
	return nil
}

func (d Deps) inboxNotify(ctx context.Context, j jobs.Job) error {
	d, ctx, p, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) || p.ConversationID == "" {
		return nil
	}
	conv, err := d.Store.GetConversation(ctx, p.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if conv.AssigneeUserID == nil || *conv.AssigneeUserID == "" {
		return nil
	}
	if d.Store.InboxAssigneeNotified(ctx, conv, *conv.AssigneeUserID) {
		return nil
	}
	user, err := d.Store.UserByID(ctx, *conv.AssigneeUserID)
	if err != nil || strings.TrimSpace(user.Email) == "" || strings.TrimSpace(d.SMTPURL) == "" {
		return nil
	}
	sender := notify.New(d.SMTPURL, d.SecretKey, nil)
	subject := "New inbox conversation: " + conv.Subject
	body := fmt.Sprintf("Conversation %s (%s) in project %s needs a reply.", conv.ID, conv.Channel, p.ProjectID)
	if err := sender.Send(ctx, notify.Channel{Kind: "email", Target: user.Email}, subject, body, nil); err != nil {
		return err
	}
	_, err = d.Store.MarkInboxAssigneeNotified(ctx, conv.ID, *conv.AssigneeUserID)
	return err
}

func (d Deps) inboxIdentify(ctx context.Context, j jobs.Job) error {
	d, ctx, p, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if p.ConversationID == "" {
		return nil
	}
	_, err = d.Store.GetConversation(ctx, p.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

const (
	inboxFullContextWindow       = 5 * time.Minute
	inboxFullContextLimit        = 25
	inboxFullContextIssueLimit   = 20
	inboxFullContextEventLimit   = 20
	inboxFullContextTimeout      = 2 * time.Second
	inboxFullContextBodyRunes    = 500
	inboxFullContextMessageRunes = 300
	inboxFullContextPropRunes    = 200
)

type inboxTelemetrySource interface {
	SearchLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]telemetry.LogRow, error)
	SearchTraces(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]telemetry.TraceRow, error)
}

type inboxFullContext struct {
	WindowStart time.Time        `json:"windowStart"`
	WindowEnd   time.Time        `json:"windowEnd"`
	Query       string           `json:"query,omitempty"`
	Logs        []inboxFullLog   `json:"logs"`
	Traces      []inboxFullTrace `json:"traces"`
	Issues      []inboxFullIssue `json:"issues"`
	Events      []inboxFullEvent `json:"events"`
}

type inboxFullLog struct {
	Time     time.Time `json:"time"`
	TraceID  string    `json:"traceId,omitempty"`
	SpanID   string    `json:"spanId,omitempty"`
	Severity string    `json:"severity,omitempty"`
	Service  string    `json:"service,omitempty"`
	Body     string    `json:"body"`
}

type inboxFullTrace struct {
	Time          time.Time `json:"time"`
	TraceID       string    `json:"traceId,omitempty"`
	SpanID        string    `json:"spanId,omitempty"`
	SpanName      string    `json:"spanName,omitempty"`
	Service       string    `json:"service,omitempty"`
	DurationNS    int64     `json:"durationNs"`
	StatusCode    string    `json:"statusCode,omitempty"`
	StatusMessage string    `json:"statusMessage,omitempty"`
	Error         bool      `json:"error"`
}

type inboxFullIssue struct {
	ID      string    `json:"id,omitempty"`
	TraceID string    `json:"traceId,omitempty"`
	SpanID  string    `json:"spanId,omitempty"`
	Service string    `json:"service,omitempty"`
	Message string    `json:"message,omitempty"`
	At      time.Time `json:"at"`
}

type inboxFullEvent struct {
	ID         int64          `json:"id,omitempty"`
	Name       string         `json:"name"`
	Time       time.Time      `json:"time"`
	DistinctID string         `json:"distinctId,omitempty"`
	Props      map[string]any `json:"props,omitempty"`
}

func inboxContextString(ctxMap map[string]any, key string) string {
	raw, ok := ctxMap[key]
	if !ok || raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func truncateContextRunes(value string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func quoteInboxQueryTerm(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = truncateContextRunes(value, 120)
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func inboxContextTraceIDs(ctxMap map[string]any) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(raw any) {
		if raw == nil {
			return
		}
		if s, ok := raw.(string); ok {
			s = strings.TrimSpace(s)
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	for _, key := range []string{"traceId", "trace_id"} {
		add(ctxMap[key])
	}
	if list, ok := ctxMap["traceIds"].([]any); ok {
		for _, item := range list {
			add(item)
		}
	}
	if list, ok := ctxMap["trace_ids"].([]any); ok {
		for _, item := range list {
			add(item)
		}
	}
	if failed, ok := ctxMap["failedRequests"].([]any); ok {
		for _, item := range failed {
			if m, ok := item.(map[string]any); ok {
				add(m["traceId"])
				add(m["trace_id"])
			}
		}
	}
	return out
}

func inboxContextQuery(sessionID, url, distinctID string, traceIDs []string) string {
	seen := map[string]bool{}
	terms := make([]string, 0, 5)
	add := func(term string) {
		if term == "" || seen[term] || len(terms) >= 5 {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	for _, candidate := range []string{sessionID, url, distinctID} {
		add(quoteInboxQueryTerm(candidate))
	}
	for _, traceID := range traceIDs {
		if quoted := quoteInboxQueryTerm(traceID); quoted != "" {
			add("trace:" + quoted)
		}
	}
	return strings.Join(terms, " OR ")
}

func inboxErrorSeverity(severity string) bool {
	lower := strings.ToLower(strings.TrimSpace(severity))
	return lower == "error" || lower == "fatal" || lower == "crit" || lower == "critical" || lower == "warn" || lower == "warning"
}

func compactInboxEventProps(raw json.RawMessage) map[string]any {
	out := map[string]any{}
	if len(raw) == 0 {
		return out
	}
	var props map[string]any
	if json.Unmarshal(raw, &props) != nil {
		return out
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	// Sorting keeps the compacted context deterministic for tests and API maps.
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	count := 0
	for _, k := range keys {
		if count >= 30 {
			break
		}
		lower := strings.ToLower(k)
		sensitive := false
		for _, token := range []string{"email", "phone", "password", "secret", "token", "cookie", "authorization", "address", "ip", "ssn", "card"} {
			if strings.Contains(lower, token) {
				sensitive = true
				break
			}
		}
		if sensitive {
			continue
		}
		switch v := props[k].(type) {
		case string:
			out[k] = truncateContextRunes(v, inboxFullContextPropRunes)
		case float64, bool, nil:
			out[k] = v
		default:
			continue
		}
		count++
	}
	return out
}

func buildInboxFullContext(ctx context.Context, tel inboxTelemetrySource, st *store.Store, projectID string, conv store.Conversation) (inboxFullContext, bool) {
	end := conv.CreatedAt.UTC()
	if end.IsZero() {
		end = time.Now().UTC()
	}
	start := end.Add(-inboxFullContextWindow)
	ctxMap := map[string]any{}
	if len(conv.Context) > 0 {
		_ = json.Unmarshal(conv.Context, &ctxMap)
	}
	sessionID := inboxContextString(ctxMap, "sessionId")
	url := inboxContextString(ctxMap, "url")
	distinctID := ""
	if conv.Customer != nil {
		distinctID = strings.TrimSpace(conv.Customer.ExternalID)
		if distinctID == "" {
			distinctID = strings.TrimSpace(conv.Customer.Email)
		}
	}
	query := inboxContextQuery(sessionID, url, distinctID, inboxContextTraceIDs(ctxMap))
	logs, logsErr := tel.SearchLogs(ctx, projectID, query, start, end, inboxFullContextLimit, inboxFullContextTimeout)
	traces, tracesErr := tel.SearchTraces(ctx, projectID, query, start, end, inboxFullContextLimit, inboxFullContextTimeout)
	if logsErr != nil && tracesErr != nil {
		return inboxFullContext{}, false
	}
	full := inboxFullContext{
		WindowStart: start, WindowEnd: end, Query: query,
		Logs: []inboxFullLog{}, Traces: []inboxFullTrace{}, Issues: []inboxFullIssue{}, Events: []inboxFullEvent{},
	}
	if logsErr == nil {
		if len(logs) > inboxFullContextLimit {
			logs = logs[:inboxFullContextLimit]
		}
		for _, row := range logs {
			entry := inboxFullLog{
				Time: row.Timestamp, TraceID: row.TraceID, SpanID: row.SpanID,
				Severity: row.SeverityText, Service: row.ServiceName,
				Body: truncateContextRunes(row.Body, inboxFullContextBodyRunes),
			}
			full.Logs = append(full.Logs, entry)
			if len(full.Issues) < inboxFullContextIssueLimit && inboxErrorSeverity(row.SeverityText) {
				full.Issues = append(full.Issues, inboxFullIssue{
					TraceID: row.TraceID, SpanID: row.SpanID, Service: row.ServiceName,
					Message: truncateContextRunes(row.Body, inboxFullContextMessageRunes), At: row.Timestamp,
				})
			}
		}
	}
	if tracesErr == nil {
		if len(traces) > inboxFullContextLimit {
			traces = traces[:inboxFullContextLimit]
		}
		for _, row := range traces {
			errSpan := row.StatusCode == "error" || strings.TrimSpace(row.StatusMessage) != ""
			entry := inboxFullTrace{
				Time: row.Timestamp, TraceID: row.TraceID, SpanID: row.SpanID,
				SpanName: truncateContextRunes(row.SpanName, inboxFullContextPropRunes),
				Service:  row.ServiceName, DurationNS: row.Duration, StatusCode: row.StatusCode,
				StatusMessage: truncateContextRunes(row.StatusMessage, inboxFullContextMessageRunes),
				Error:         errSpan,
			}
			full.Traces = append(full.Traces, entry)
			if errSpan && len(full.Issues) < inboxFullContextIssueLimit {
				message := row.StatusMessage
				if strings.TrimSpace(message) == "" {
					message = row.SpanName
				}
				full.Issues = append(full.Issues, inboxFullIssue{
					TraceID: row.TraceID, SpanID: row.SpanID, Service: row.ServiceName,
					Message: truncateContextRunes(message, inboxFullContextMessageRunes), At: row.Timestamp,
				})
			}
		}
	}
	if st != nil {
		if events, err := st.RecentProductEventsForContext(ctx, distinctID, sessionID, url, start, end, inboxFullContextEventLimit); err == nil {
			if len(events) > inboxFullContextEventLimit {
				events = events[:inboxFullContextEventLimit]
			}
			for _, ev := range events {
				full.Events = append(full.Events, inboxFullEvent{
					Name: ev.Name, Time: ev.Time, DistinctID: ev.DistinctID,
					Props: compactInboxEventProps(ev.Props),
				})
			}
		}
	}
	return full, true
}

func (d Deps) inboxContext(ctx context.Context, j jobs.Job) error {
	d, ctx, p, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if d.Store == nil || p.ConversationID == "" {
		return nil
	}
	conv, err := d.Store.GetConversation(ctx, p.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Lite stays byte-for-byte unchanged when ClickHouse is not configured or
	// currently unavailable.
	if d.Telemetry == nil || !d.Telemetry.Enabled() || !d.Telemetry.Available(ctx) {
		return nil
	}
	full, ok := buildInboxFullContext(ctx, d.Telemetry, d.Store, p.ProjectID, conv)
	if !ok {
		return nil
	}
	if _, err := d.Store.UpdateConversationContext(ctx, conv.ID, map[string]any{"fullContext": full}); err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalid) {
			return nil
		}
		return err
	}
	return nil
}

func (d Deps) inboxLink(ctx context.Context, j jobs.Job) error {
	d, ctx, p, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) || p.ConversationID == "" {
		return nil
	}
	err = d.Store.RelinkInboxConversation(ctx, p.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

func (d Deps) inboxRoute(ctx context.Context, j jobs.Job) error {
	d, ctx, p, err := d.inboxJobProject(ctx, j)
	if err != nil {
		return err
	}
	if !d.inboxEnabled(ctx) || p.ConversationID == "" {
		return nil
	}
	err = d.Store.RouteInboxConversation(ctx, p.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

func (d Deps) inboxIMAPPoll(ctx context.Context, j jobs.Job) error {
	if strings.TrimSpace(d.InboxIMAPURL) == "" {
		return nil
	}
	cfg, err := inboximap.ParseURL(d.InboxIMAPURL)
	if err != nil {
		return err
	}
	messages, err := inboximap.FetchUnseen(ctx, cfg, 50)
	if err != nil {
		return err
	}
	for _, msg := range messages {
		projectID := ""
		for _, to := range msg.To {
			id, _, rerr := d.Store.ResolveInboxAddressByAddress(ctx, to)
			if rerr == nil && id != "" {
				projectID = id
				break
			}
		}
		if projectID == "" {
			// Not addressed to a project inbox; leave unseen for another
			// mailbox consumer rather than silently marking it.
			continue
		}
		scoped := d.Store.ForProject(projectID)
		pm, perr := scoped.ProjectModuleByModule(ctx, "inbox")
		if perr != nil || !pm.Enabled {
			if err := inboximap.MarkSeen(ctx, cfg, msg.UID); err != nil {
				return err
			}
			continue
		}
		messageID := strings.TrimSpace(msg.MessageID)
		if messageID == "" {
			messageID = fmt.Sprintf("imap:%s:%s", msg.UID, msg.From)
		}
		writeCtx := store.WithProject(ctx, projectID)
		_, _, _, ierr := scoped.IngestInboxReport(writeCtx, store.InboxReportInput{
			Channel: "email", ChannelMessageID: messageID, Subject: msg.Subject, Body: msg.Body,
			Email: msg.From, ExternalID: msg.From, URL: firstURLFromBody(msg.Body),
			InReplyTo: msg.InReplyTo, References: msg.References, OccurredAt: msg.OccurredAt,
		})
		if ierr != nil && !errors.Is(ierr, store.ErrInvalid) {
			return ierr
		}
		if err := inboximap.MarkSeen(ctx, cfg, msg.UID); err != nil {
			return err
		}
	}
	return nil
}

// firstURLFromBody extracts the first http(s) URL from an email body so inbox
// linking can match open incidents by host.
func firstURLFromBody(body string) string {
	for _, field := range strings.Fields(body) {
		field = strings.Trim(field, "<>()[]\"'.,;")
		if strings.HasPrefix(field, "https://") || strings.HasPrefix(field, "http://") {
			return field
		}
	}
	return ""
}
