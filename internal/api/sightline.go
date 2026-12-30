package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/sightline"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func countLabel(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func (h *handlers) buildSightlineReport(ctx context.Context, projectID string, incident store.Incident) sightline.Report {
	in := sightline.Input{
		IncidentID:    incident.ID,
		IncidentTitle: incident.Title,
		StartedAt:     incident.StartedAt,
		BaselineDays:  7,
		CheckedLayers: []string{"changes", "hosts", "metrics", "errors", "edge"},
		Edge: []sightline.LayerEvidence{{
			Title:    incident.Title,
			Detail:   "Monitor incident opened.",
			Onset:    incident.StartedAt,
			Severity: "critical",
			Href:     "/monitors/" + incident.MonitorID,
			Observed: 1,
		}},
	}
	windowStart := incident.StartedAt.Add(-30 * time.Minute)
	windowEnd := incident.StartedAt.Add(15 * time.Minute)

	// 1. Change events inside the incident correlation window.
	if h.entities != nil {
		if changes, err := h.entities.ListChangeEvents(ctx, "", "", 100); err == nil {
			for _, ch := range changes {
				if ch.OccurredAt.Before(windowStart) || ch.OccurredAt.After(windowEnd) {
					continue
				}
				title := ch.Title
				if ch.Version != "" {
					title += " (" + ch.Version + ")"
				}
				in.Changes = append(in.Changes, sightline.LayerEvidence{
					Title:    title,
					Detail:   strings.TrimSpace(ch.Kind + " " + ch.Environment),
					Onset:    ch.OccurredAt,
					Severity: "info",
					Href:     "/calendar",
					Observed: 1,
				})
			}
		}
	}

	// 2. Host pressure (down/degraded or high CPU/mem/disk reported near onset).
	if hosts, err := h.store.ListHosts(ctx, ""); err == nil {
		for _, host := range hosts {
			if host.Status == "down" || host.Status == "degraded" {
				onset := host.UpdatedAt
				if onset.Before(windowStart) || onset.After(windowEnd) {
					onset = incident.StartedAt.Add(-30 * time.Second)
				}
				in.Hosts = append(in.Hosts, sightline.LayerEvidence{
					Title:    host.Name + " is " + host.Status,
					Detail:   "Host health check reported " + host.Status,
					Onset:    onset,
					Severity: "critical",
					Href:     "/hosts/" + host.ID,
					Observed: 1,
				})
			}
		}
	}

	// 3. Firing metric alert rules and telemetry query rules inside the correlation window.
	if rules, err := h.store.ListMetricAlertRules(ctx); err == nil {
		for _, rule := range rules {
			if rule.State != "firing" {
				continue
			}
			onset := incident.StartedAt.Add(-45 * time.Second)
			if rule.FiringSince != nil {
				if rule.FiringSince.Before(windowStart) || rule.FiringSince.After(windowEnd) {
					continue
				}
				onset = *rule.FiringSince
			}
			sev := "warn"
			if rule.Severity == "critical" {
				sev = "critical"
			}
			in.Metrics = append(in.Metrics, sightline.LayerEvidence{
				Title:    rule.Name,
				Detail:   rule.Expr,
				Onset:    onset,
				Severity: sev,
				Href:     "/metrics",
				Observed: 1,
			})
		}
	}
	if qrules, err := h.store.ListQueryRules(ctx); err == nil {
		for _, qr := range qrules {
			if qr.State != "firing" {
				continue
			}
			onset := incident.StartedAt.Add(-45 * time.Second)
			if qr.FiringSince != nil {
				if qr.FiringSince.Before(windowStart) || qr.FiringSince.After(windowEnd) {
					continue
				}
				onset = *qr.FiringSince
			}
			sev := "warn"
			if qr.Severity == "critical" {
				sev = "critical"
			}
			href := "/logs"
			if qr.Signal == "traces" {
				href = "/traces"
			}
			in.Metrics = append(in.Metrics, sightline.LayerEvidence{
				Title:    qr.Name,
				Detail:   qr.QueryText,
				Onset:    onset,
				Severity: sev,
				Href:     href,
				Observed: 1,
			})
		}
	}

	// 4. Sentry issues seen inside the correlation window.
	if issues, _, err := h.store.ListIssues(ctx, store.IssueFilter{Limit: 10}); err == nil {
		for _, iss := range issues {
			if !iss.LastSeenAt.Before(windowStart) && !iss.LastSeenAt.After(windowEnd) {
				onset := iss.FirstSeenAt
				if onset.Before(windowStart) || onset.After(windowEnd) {
					onset = iss.LastSeenAt
				}
				in.Errors = append(in.Errors, sightline.LayerEvidence{
					Title:    iss.Title,
					Detail:   fmt.Sprintf("%s (%s)", countLabel(int(iss.EventCount), "event", "events"), iss.Level),
					Onset:    onset,
					Severity: "critical",
					Href:     "/issues?issue=" + iss.ID,
					Observed: int(iss.EventCount),
				})
			}
		}
	}

	// 5. Optional ClickHouse traces & logs (when ClickHouse telemetry plane is enabled).
	if h.telemetry != nil && h.telemetry.Enabled() && h.telemetry.Available(ctx) {
		in.CheckedLayers = append(in.CheckedLayers, "traces", "logs", "product")
		if tr, err := h.telemetry.ListTraces(ctx, telemetry.TraceListOptions{
			ProjectID: projectID, Status: "error", Start: windowStart, End: windowEnd, Limit: 5,
		}); err == nil && tr.Total > 0 {
			earliest := tr.Traces[0].StartTime
			for _, row := range tr.Traces {
				if row.StartTime.Before(earliest) {
					earliest = row.StartTime
				}
			}
			in.Traces = append(in.Traces, sightline.LayerEvidence{
				Title:    countLabel(int(tr.Total), "failing trace", "failing traces"),
				Detail:   "Slowest failing trace: " + tr.Traces[0].RootSpanName,
				Onset:    earliest,
				Severity: "critical",
				Href:     "/traces?trace=" + tr.Traces[0].TraceID,
				Observed: int(tr.Total),
			})
		}
		if lg, err := h.telemetry.QueryLogs(ctx, projectID, "level:error", windowStart, windowEnd, 5, 5*time.Second); err == nil && lg.Total > 0 {
			earliest := lg.Logs[0].Timestamp
			for _, row := range lg.Logs {
				if row.Timestamp.Before(earliest) {
					earliest = row.Timestamp
				}
			}
			in.Logs = append(in.Logs, sightline.LayerEvidence{
				Title:    countLabel(int(lg.Total), "error log line", "error log lines"),
				Detail:   lg.Logs[0].Body,
				Onset:    earliest,
				Severity: "warn",
				Href:     "/logs?q=level%3Aerror",
				Observed: int(lg.Total),
			})
		}
	}

	rep := sightline.Analyze(in)
	h.attachSightlineAnalytics(ctx, projectID, incident, &in, &rep, windowStart, windowEnd)
	return rep
}

func (h *handlers) getIncidentSightline(c *gin.Context) {
	incident, ok := h.incidentByParam(c)
	if !ok {
		return
	}
	report := h.buildSightlineReport(c.Request.Context(), projectOf(c), incident)
	c.JSON(http.StatusOK, report)
}

func (h *handlers) acknowledgeIncident(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	incident, ok := h.incidentByParam(c)
	if !ok {
		return
	}
	actor := "operator"
	if u := userOf(c); u.Name != "" {
		actor = u.Name
	} else if u.Email != "" {
		actor = u.Email
	}
	if err := h.store.AcknowledgeIncident(c.Request.Context(), incident.ID, actor); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not acknowledge incident.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "incidentId": incident.ID, "acknowledgedBy": actor})
}

func (h *handlers) resolveIncidentManual(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	incident, ok := h.incidentByParam(c)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	err := h.store.ResolveIncidentByID(c.Request.Context(), incident.ID, req.Note)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusConflict, "already_resolved", "That incident is already resolved.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve incident.")
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		note = "Resolved manually."
	}
	_ = statusPageNotifierFor(h).NotifyIncident(c.Request.Context(), incident.MonitorID, incident.ID,
		"incident_resolve", incident.Title, note)
	c.JSON(http.StatusOK, gin.H{"ok": true, "incidentId": incident.ID})
}
