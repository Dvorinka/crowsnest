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

func (h *handlers) buildSightlineReport(ctx context.Context, projectID string, incident store.Incident) sightline.Report {
	in := sightline.Input{
		IncidentID:    incident.ID,
		IncidentTitle: incident.Title,
		StartedAt:     incident.StartedAt,
		BaselineDays:  7,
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

	// 3. Sentry issues seen inside the correlation window.
	if issues, _, err := h.store.ListIssues(ctx, store.IssueFilter{Limit: 10}); err == nil {
		for _, iss := range issues {
			if !iss.LastSeenAt.Before(windowStart) && !iss.LastSeenAt.After(windowEnd) {
				onset := iss.FirstSeenAt
				if onset.Before(windowStart) || onset.After(windowEnd) {
					onset = iss.LastSeenAt
				}
				in.Errors = append(in.Errors, sightline.LayerEvidence{
					Title:    iss.Title,
					Detail:   fmt.Sprintf("%d events (%s)", iss.EventCount, iss.Level),
					Onset:    onset,
					Severity: "critical",
					Href:     "/issues?issue=" + iss.ID,
					Observed: int(iss.EventCount),
				})
			}
		}
	}

	// 4. Optional ClickHouse traces & logs (when ClickHouse telemetry plane is enabled).
	if h.telemetry != nil && h.telemetry.Enabled() && h.telemetry.Available(ctx) {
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
				Title:    fmt.Sprintf("%d failing trace(s)", tr.Total),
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
				Title:    fmt.Sprintf("%d error log line(s)", lg.Total),
				Detail:   lg.Logs[0].Body,
				Onset:    earliest,
				Severity: "warn",
				Href:     "/logs?q=level%3Aerror",
				Observed: int(lg.Total),
			})
		}
	}

	return sightline.Analyze(in)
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
	c.JSON(http.StatusOK, gin.H{"ok": true, "incidentId": incident.ID})
}
