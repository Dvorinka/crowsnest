package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type calendarEvent struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	DomainName string     `json:"domainName,omitempty"`
	MonitorID  string     `json:"monitorId,omitempty"`
	WindowID   string     `json:"windowId,omitempty"`
	Kind       string     `json:"kind"`
	Tone       string     `json:"tone"`
	StartsAt   time.Time  `json:"startsAt"`
	EndsAt     *time.Time `json:"endsAt,omitempty"`
}

func expiryTone(at time.Time) string {
	days := int(time.Until(at).Hours() / 24)
	switch {
	case days < 0 || days <= 14:
		return "red"
	case days <= 45:
		return "amber"
	default:
		return "green"
	}
}

func eventID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])[:24]
}

func (h *handlers) calendarEvents(c *gin.Context) ([]calendarEvent, error) {
	from := time.Now().Add(-30 * 24 * time.Hour)
	to := time.Now().Add(365 * 24 * time.Hour)
	if raw := c.Query("from"); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			from = parsed
		}
	}
	if raw := c.Query("to"); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			to = parsed
		}
	}
	domains, err := h.store.ListDomains(c.Request.Context(), false)
	if err != nil {
		return nil, err
	}
	out := []calendarEvent{}
	for _, d := range domains {
		snaps, err := h.snapshots(c.Request.Context(), d.ID)
		if err != nil {
			return nil, err
		}
		if snap, ok := snaps["registration"]; ok {
			if at := snapshotTime(snap, "expiresAt"); at != nil && !at.Before(from) && !at.After(to) {
				out = append(out, calendarEvent{ID: eventID("domain", d.ID, at.String()), Title: d.Name + " expires", DomainName: d.Name, Kind: "domain", Tone: expiryTone(*at), StartsAt: *at})
			}
		}
		if snap, ok := snaps["tls"]; ok {
			if at := snapshotTime(snap, "notAfter"); at != nil && !at.Before(from) && !at.After(to) {
				out = append(out, calendarEvent{ID: eventID("cert", d.ID, at.String()), Title: d.Name + " certificate", DomainName: d.Name, Kind: "cert", Tone: expiryTone(*at), StartsAt: *at})
			}
		}
	}
	incidents, err := h.store.ListIncidents(c.Request.Context())
	if err != nil {
		return nil, err
	}
	for _, incident := range incidents {
		if incident.StartedAt.Before(from) || incident.StartedAt.After(to) {
			continue
		}
		out = append(out, calendarEvent{ID: eventID("incident", incident.ID), Title: incident.Title, MonitorID: incident.MonitorID, Kind: "incident", Tone: "slate", StartsAt: incident.StartedAt, EndsAt: incident.ResolvedAt})
	}
	windows, err := h.store.ListMaintenanceWindows(c.Request.Context())
	if err != nil {
		return nil, err
	}
	domainNames := map[string]string{}
	for _, d := range domains {
		domainNames[d.ID] = d.Name
	}
	for _, w := range windows {
		if !w.Active {
			continue
		}
		monitorIDs := w.MonitorIDs
		if len(monitorIDs) == 0 && w.MonitorID != nil {
			monitorIDs = []string{*w.MonitorID}
		}
		if len(monitorIDs) == 0 {
			monitorIDs = []string{""}
		}
		for _, occ := range w.Occurrences(from, to) {
			for _, monitorID := range monitorIDs {
				idParts := []string{"maintenance", w.ID, occ.Start.String()}
				if len(w.MonitorIDs) > 1 {
					idParts = append(idParts, monitorID)
				}
				ev := calendarEvent{
					ID: eventID(idParts...), Title: w.Title,
					MonitorID: monitorID, WindowID: w.ID, Kind: "maintenance", Tone: "slate",
					StartsAt: occ.Start, EndsAt: &occ.End,
				}
				if w.DomainID != nil {
					ev.DomainName = domainNames[*w.DomainID]
				}
				out = append(out, ev)
			}
		}
	}
	return out, nil
}

func ptrValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (h *handlers) getCalendar(c *gin.Context) {
	events, err := h.calendarEvents(c)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble the calendar.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"events": events})
}

func icsEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, ";", `\;`)
	s = strings.ReplaceAll(s, ",", `\,`)
	return strings.ReplaceAll(s, "\n", `\n`)
}

func icsTime(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

func (h *handlers) calendarICS(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Create an API key with calendar:read and use it as the token.")
		return
	}
	key, err := h.store.AuthenticateAPIKey(c.Request.Context(), tokenHash(token))
	if err != nil || !scopeAllowed(key.Scopes, "calendar:read") {
		fail(c, http.StatusUnauthorized, "unauthorized", "That calendar token is invalid or revoked.")
		return
	}
	u, err := h.store.UserByID(c.Request.Context(), key.UserID)
	if err != nil {
		fail(c, http.StatusUnauthorized, "unauthorized", "That calendar token is invalid or revoked.")
		return
	}
	project, err := h.store.ResolveProject(c.Request.Context(), u, "", &key)
	if err != nil {
		fail(c, http.StatusUnauthorized, "unauthorized", "That calendar token is invalid or revoked.")
		return
	}
	setResolvedProject(c, project)
	if enabled, err := h.moduleEnabled(c.Request.Context(), "uptime"); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check module enablement.")
		return
	} else if !enabled {
		fail(c, http.StatusForbidden, "module_disabled", "The uptime module is not enabled for this project.")
		return
	}
	events, err := h.calendarEvents(c)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble the calendar feed.")
		return
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//crowsnest//crowsnest//EN\r\nCALSCALE:GREGORIAN\r\n")
	for _, event := range events {
		end := event.StartsAt.Add(time.Hour)
		if event.EndsAt != nil {
			end = *event.EndsAt
		}
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s@crowsnest\r\nDTSTAMP:%s\r\nDTSTART:%s\r\nDTEND:%s\r\nSUMMARY:%s\r\nEND:VEVENT\r\n", event.ID, icsTime(time.Now()), icsTime(event.StartsAt), icsTime(end), icsEscape(event.Title))
	}
	b.WriteString("END:VCALENDAR\r\n")
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(b.String()))
}
