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

func (d Deps) inboxContext(ctx context.Context, j jobs.Job) error {
	return d.inboxIdentify(ctx, j)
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
