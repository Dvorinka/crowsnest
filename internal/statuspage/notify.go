package statuspage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// Notifier sends status-page subscriber emails through the existing SMTP
// sender and records one audit row per page and event.
type Notifier struct {
	Store     *store.Store
	SMTPURL   string
	SecretKey string
	PublicURL string
	Log       *slog.Logger
}

func (n *Notifier) sender() *notify.Sender {
	return notify.New(n.SMTPURL, n.SecretKey, nil)
}

// UnsubscribeToken returns a signed, stateless unsubscribe token for one
// subscriber. No raw token needs to be stored.
func UnsubscribeToken(secret, pageID, subscriberID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("statuspage-unsubscribe:" + pageID + ":" + subscriberID))
	return subscriberID + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// ParseUnsubscribeToken verifies a signed unsubscribe token and returns the
// subscriber id.
func ParseUnsubscribeToken(secret, pageID, token string) (string, bool) {
	id, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || id == "" || sig == "" {
		return "", false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("statuspage-unsubscribe:" + pageID + ":" + id))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", false
	}
	return id, true
}

// HashToken hashes an opaque email token for lookup storage.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// PublicBase returns the configured public URL without a trailing slash.
func PublicBase(publicURL string) string {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if base == "" {
		base = "http://localhost"
	}
	return base
}

// PageContainsMonitor reports whether a status page lists a monitor.
func PageContainsMonitor(page store.StatusPage, monitorID string) bool {
	var groups []struct {
		MonitorIDs []string `json:"monitorIds"`
	}
	if err := json.Unmarshal(page.Groups, &groups); err != nil {
		return false
	}
	for _, group := range groups {
		for _, id := range group.MonitorIDs {
			if id == monitorID {
				return true
			}
		}
	}
	return false
}

// SendSubscriptionConfirmation sends the double opt-in email. The caller only
// invokes this when SMTP is configured.
func (n *Notifier) SendSubscriptionConfirmation(ctx context.Context, page store.StatusPage, email, rawToken string) error {
	link := fmt.Sprintf("%s/api/v1/public/status/%s/confirm?token=%s", PublicBase(n.PublicURL), url.PathEscape(page.Slug), url.QueryEscape(rawToken))
	subject := fmt.Sprintf("Confirm your subscription to %s", page.Title)
	body := fmt.Sprintf("Please confirm your subscription to %s status updates:\n\n%s\n\nIf you did not request this, ignore this email.", page.Title, link)
	return n.sender().Send(ctx, notify.Channel{Kind: "email", Target: email}, subject, body, nil)
}

func (n *Notifier) pageSubscribers(ctx context.Context, page store.StatusPage) ([]store.StatusPageSubscriber, error) {
	return n.Store.ConfirmedStatusPageSubscribers(ctx, page.ID)
}

func (n *Notifier) deliver(ctx context.Context, page store.StatusPage, kind, subjectID, subject, body string) error {
	subs, err := n.pageSubscribers(ctx, page)
	if err != nil {
		return err
	}
	configured := strings.TrimSpace(n.SMTPURL) != ""
	delivered, skipped := 0, 0
	var firstErr string
	for _, sub := range subs {
		if !configured {
			skipped++
			continue
		}
		unsub := fmt.Sprintf("%s/api/v1/public/status/%s/unsubscribe?token=%s",
			PublicBase(n.PublicURL), url.PathEscape(page.Slug),
			url.QueryEscape(UnsubscribeToken(n.SecretKey, page.ID, sub.ID)))
		text := body + "\n\nView status: " + fmt.Sprintf("%s/status/%s", PublicBase(n.PublicURL), url.PathEscape(page.Slug)) +
			"\nUnsubscribe: " + unsub
		if err := n.sender().Send(ctx, notify.Channel{Kind: "email", Target: sub.Email}, subject, text, nil); err != nil {
			skipped++
			if firstErr == "" {
				firstErr = err.Error()
			}
			continue
		}
		delivered++
	}
	_, recErr := n.Store.RecordStatusPageNotification(ctx, page.ID, kind, subjectID, delivered, skipped, firstErr)
	if recErr != nil {
		return recErr
	}
	if n.Log != nil && firstErr != "" {
		n.Log.WarnContext(ctx, "status page subscriber delivery had failures", "page", page.Slug, "kind", kind, "error", firstErr)
	}
	return nil
}

func (n *Notifier) statusPagesEnabled(ctx context.Context) bool {
	m, err := n.Store.ProjectModuleByModule(ctx, "status_pages")
	return err == nil && m.Enabled
}

// NotifyIncident emails confirmed subscribers of every public status page that
// lists the monitor. kind is incident_open, incident_update or incident_resolve.
func (n *Notifier) NotifyIncident(ctx context.Context, monitorID, incidentID, kind, title, text string) error {
	if n == nil || n.Store == nil || !n.statusPagesEnabled(ctx) {
		return nil
	}
	pages, err := n.Store.ListStatusPages(ctx)
	if err != nil {
		return err
	}
	for _, page := range pages {
		if page.Private || !PageContainsMonitor(page, monitorID) {
			continue
		}
		subject, body := IncidentEmail(page, kind, title, text)
		if err := n.deliver(ctx, page, kind, incidentID, subject, body); err != nil {
			return err
		}
	}
	return nil
}

// NotifyMaintenance emails subscribers when a maintenance window starts or ends.
// The scheduler passes one stable subject key per occurrence.
func (n *Notifier) NotifyMaintenance(ctx context.Context, window store.MaintenanceWindow, event string, occStart, occEnd time.Time) error {
	if n == nil || n.Store == nil || !n.statusPagesEnabled(ctx) {
		return nil
	}
	pages, err := n.Store.ListStatusPages(ctx)
	if err != nil {
		return err
	}
	monitors, err := n.Store.ListMonitors(ctx)
	if err != nil {
		return err
	}
	windowMonitors := map[string]bool{}
	for _, id := range window.MonitorIDs {
		windowMonitors[id] = true
	}
	if window.MonitorID != nil && *window.MonitorID != "" {
		windowMonitors[*window.MonitorID] = true
	}
	if window.DomainID != nil && *window.DomainID != "" {
		for _, m := range monitors {
			if m.DomainID != nil && *m.DomainID == *window.DomainID {
				windowMonitors[m.ID] = true
			}
		}
	}
	linkPages := map[string]bool{}
	for _, id := range window.StatusPageIDs {
		linkPages[id] = true
	}
	imported := strings.TrimSpace(window.Source) != "" || strings.TrimSpace(window.SourceID) != ""
	kind := "maintenance_start"
	if event == "end" {
		kind = "maintenance_end"
	}
	subjectKey := fmt.Sprintf("%s:%d", window.ID, occStart.Unix())
	for _, page := range pages {
		if page.Private {
			continue
		}
		if imported && !linkPages[page.ID] {
			continue
		}
		matches := false
		for id := range windowMonitors {
			if PageContainsMonitor(page, id) {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		subject, body := MaintenanceEmail(page, window, event, occStart, occEnd)
		if err := n.deliver(ctx, page, kind, subjectKey, subject, body); err != nil {
			return err
		}
	}
	return nil
}

// IncidentEmail composes the plain-text subject and body for subscriber email.
func IncidentEmail(page store.StatusPage, kind, title, text string) (string, string) {
	switch kind {
	case "incident_resolve":
		return fmt.Sprintf("%s: Resolved - %s", page.Title, title),
			fmt.Sprintf("An incident has been resolved on %s.\n\n%s\n\n%s", page.Title, title, text)
	case "incident_update":
		return fmt.Sprintf("%s: Update - %s", page.Title, title),
			fmt.Sprintf("There is an update on %s.\n\n%s\n\n%s", page.Title, title, text)
	default:
		return fmt.Sprintf("%s: Incident - %s", page.Title, title),
			fmt.Sprintf("A new incident has been reported on %s.\n\n%s\n\n%s", page.Title, title, text)
	}
}

// MaintenanceEmail composes the plain-text subject and body for maintenance emails.
func MaintenanceEmail(page store.StatusPage, window store.MaintenanceWindow, event string, occStart, occEnd time.Time) (string, string) {
	if event == "end" {
		return fmt.Sprintf("%s: Maintenance ended - %s", page.Title, window.Title),
			fmt.Sprintf("Scheduled maintenance has ended on %s.\n\n%s\nWindow: %s to %s UTC", page.Title, window.Title, occStart.UTC().Format(time.RFC3339), occEnd.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s: Maintenance started - %s", page.Title, window.Title),
		fmt.Sprintf("Scheduled maintenance has started on %s.\n\n%s\nWindow: %s to %s UTC", page.Title, window.Title, occStart.UTC().Format(time.RFC3339), occEnd.UTC().Format(time.RFC3339))
}
