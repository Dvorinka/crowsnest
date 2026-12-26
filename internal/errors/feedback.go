package errors

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// feedbackPayload covers the Sentry feedback item/event shapes: contexts.feedback
// and the legacy user_report fields.
type feedbackPayload struct {
	EventID      string `json:"event_id"`
	Message      string `json:"message"`
	Comments     string `json:"comments"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	ContactEmail string `json:"contact_email"`
	SessionID    string `json:"session_id"`
	URL          string `json:"url"`
	Contexts     struct {
		Feedback *struct {
			Message      string `json:"message"`
			Comments     string `json:"comments"`
			Name         string `json:"name"`
			ContactEmail string `json:"contact_email"`
			Email        string `json:"email"`
			SessionID    string `json:"session_id"`
			URL          string `json:"url"`
		} `json:"feedback"`
		Trace struct {
			TraceID string `json:"trace_id"`
			SpanID  string `json:"span_id"`
		} `json:"trace"`
	} `json:"contexts"`
}

// processFeedback turns a Sentry feedback envelope item into an Inbox
// conversation and message. It is skipped when the project's Inbox module is
// disabled.
func (d *Drainer) processFeedback(ctx context.Context, scoped *store.Store, rec SentryRecord) error {
	pm, err := scoped.ProjectModuleByModule(ctx, "inbox")
	if err != nil || !pm.Enabled {
		return nil
	}
	var in feedbackPayload
	if err := json.Unmarshal(rec.Payload, &in); err != nil {
		d.log().Warn("sentry feedback skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	message := strings.TrimSpace(in.Message)
	if message == "" {
		message = strings.TrimSpace(in.Comments)
	}
	name := strings.TrimSpace(in.Name)
	email := strings.TrimSpace(in.Email)
	if email == "" {
		email = strings.TrimSpace(in.ContactEmail)
	}
	sessionID := strings.TrimSpace(in.SessionID)
	url := strings.TrimSpace(in.URL)
	if fb := in.Contexts.Feedback; fb != nil {
		if m := strings.TrimSpace(firstNonEmptyString(fb.Message, fb.Comments)); m != "" {
			message = m
		}
		if n := strings.TrimSpace(fb.Name); n != "" {
			name = n
		}
		if e := strings.TrimSpace(firstNonEmptyString(fb.ContactEmail, fb.Email)); e != "" {
			email = e
		}
		if s := strings.TrimSpace(fb.SessionID); s != "" {
			sessionID = s
		}
		if u := strings.TrimSpace(fb.URL); u != "" {
			url = u
		}
	}
	if message == "" {
		d.log().Warn("sentry feedback skipped", "error", "empty message", "project", rec.ProjectID)
		return nil
	}
	feedbackID := strings.TrimSpace(firstNonEmptyString(in.EventID, rec.EventID))
	if feedbackID == "" {
		feedbackID = rec.EventID
	}
	ctxRaw, _ := json.Marshal(map[string]any{
		"sessionId": sessionID, "url": url, "traceId": in.Contexts.Trace.TraceID,
		"sentryFeedbackEventId": in.EventID,
	})
	_, _, _, err = scoped.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "sentry_feedback", ChannelMessageID: "fb:" + feedbackID,
		Subject: "Sentry feedback from " + firstNonEmptyString(name, email, "customer"),
		Body:    message, Context: ctxRaw, Name: name, Email: email, URL: url,
		OccurredAt: rec.ReceivedAt,
	})
	if err != nil {
		return err
	}
	return nil
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
