package mcp

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/sightline"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

type getSightlineInput struct {
	ID string `json:"id" jsonschema:"incident id"`
}

type acknowledgeIncidentInput struct {
	ID             string `json:"id" jsonschema:"incident id"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
}

func (s *server) addSightlineTools(out *sdkmcp.Server) {
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "get_sightline", Title: "Get Sightline root cause", Annotations: readOnlyAnnotations("Get Sightline root cause"),
		Description: "Correlate changes, hosts, metrics, issues, traces, logs and incident edge failures around an incident onset (deterministic EN/CS summary, no model calls).",
	}, s.getSightline)
}

func mcpCountLabel(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func (s *server) buildIncidentSightline(ctx context.Context, inc store.Incident) sightline.Report {
	windowStart := inc.StartedAt.Add(-30 * time.Minute)
	windowEnd := inc.StartedAt.Add(15 * time.Minute)
	si := sightline.Input{
		IncidentID:    inc.ID,
		IncidentTitle: inc.Title,
		StartedAt:     inc.StartedAt,
		BaselineDays:  7,
		CheckedLayers: []string{"changes", "hosts", "metrics", "errors", "edge"},
		Edge: []sightline.LayerEvidence{{
			Title: inc.Title, Detail: "Monitor incident opened.", Onset: inc.StartedAt, Severity: "critical", Observed: 1,
		}},
	}
	if db := s.store.DB(); db != nil {
		es := entity.New(db)
		if changes, err := es.ListChangeEvents(ctx, "", "", 100); err == nil {
			for _, ch := range changes {
				if ch.OccurredAt.Before(windowStart) || ch.OccurredAt.After(windowEnd) {
					continue
				}
				si.Changes = append(si.Changes, sightline.LayerEvidence{
					Title: ch.Title, Detail: ch.Kind, Onset: ch.OccurredAt, Severity: "info", Observed: 1,
				})
			}
		}
	}
	if hosts, err := s.store.ListHosts(ctx, ""); err == nil {
		for _, h := range hosts {
			if h.Status == "down" || h.Status == "degraded" {
				onset := h.UpdatedAt
				if onset.Before(windowStart) || onset.After(windowEnd) {
					onset = inc.StartedAt.Add(-30 * time.Second)
				}
				si.Hosts = append(si.Hosts, sightline.LayerEvidence{
					Title: h.Name + " is " + h.Status, Detail: "Host status", Onset: onset, Severity: "critical", Observed: 1,
				})
			}
		}
	}
	if rules, err := s.store.ListMetricAlertRules(ctx); err == nil {
		for _, rule := range rules {
			if rule.State != "firing" {
				continue
			}
			onset := inc.StartedAt.Add(-45 * time.Second)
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
			si.Metrics = append(si.Metrics, sightline.LayerEvidence{
				Title: rule.Name, Detail: rule.Expr, Onset: onset, Severity: sev, Observed: 1,
			})
		}
	}
	if issues, _, err := s.store.ListIssues(ctx, store.IssueFilter{Limit: 10}); err == nil {
		for _, iss := range issues {
			if !iss.LastSeenAt.Before(windowStart) && !iss.LastSeenAt.After(windowEnd) {
				si.Errors = append(si.Errors, sightline.LayerEvidence{
					Title: iss.Title, Detail: mcpCountLabel(int(iss.EventCount), "event", "events"), Onset: iss.LastSeenAt, Severity: "critical", Observed: int(iss.EventCount),
				})
			}
		}
	}
	projectID, hasProject := store.ProjectFromContext(ctx)
	if hasProject && projectID != "" && s.access.Telemetry != nil && s.access.Telemetry.Enabled() && s.access.Telemetry.Available(ctx) {
		si.CheckedLayers = append(si.CheckedLayers, "traces", "logs")
		if tr, err := s.access.Telemetry.ListTraces(ctx, telemetry.TraceListOptions{
			ProjectID: projectID, Status: "error", Start: windowStart, End: windowEnd, Limit: 5,
		}); err == nil && tr.Total > 0 {
			earliest := tr.Traces[0].StartTime
			for _, row := range tr.Traces {
				if row.StartTime.Before(earliest) {
					earliest = row.StartTime
				}
			}
			si.Traces = append(si.Traces, sightline.LayerEvidence{
				Title:    mcpCountLabel(int(tr.Total), "failing trace", "failing traces"),
				Detail:   "Slowest failing trace: " + tr.Traces[0].RootSpanName,
				Onset:    earliest,
				Severity: "critical",
				Observed: int(tr.Total),
			})
		}
		if lg, err := s.access.Telemetry.QueryLogs(ctx, projectID, "level:error", windowStart, windowEnd, 5, 5*time.Second); err == nil && lg.Total > 0 {
			earliest := lg.Logs[0].Timestamp
			for _, row := range lg.Logs {
				if row.Timestamp.Before(earliest) {
					earliest = row.Timestamp
				}
			}
			si.Logs = append(si.Logs, sightline.LayerEvidence{
				Title:    mcpCountLabel(int(lg.Total), "error log line", "error log lines"),
				Detail:   lg.Logs[0].Body,
				Onset:    earliest,
				Severity: "warn",
				Observed: int(lg.Total),
			})
		}
	}
	return sightline.Analyze(si)
}

func sightlineSummaryMap(rep sightline.Report) map[string]any {
	return map[string]any{
		"confidence":        rep.Confidence,
		"leadingLayer":      rep.LeadingLayer,
		"leadingTitle":      rep.LeadingTitle,
		"summaryEn":         rep.SummaryEN,
		"summaryCs":         rep.SummaryCS,
		"ruledOut":          rep.RuledOut,
		"simultaneous":      rep.Simultaneous,
		"hasSufficientData": rep.HasSufficient,
	}
}

func (s *server) getSightline(ctx context.Context, _ *sdkmcp.CallToolRequest, in getSightlineInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeRead(ctx, "incidents:read", "uptime"); err != nil {
		return nil, nil, err
	}
	incID := strings.TrimSpace(in.ID)
	if incID == "" {
		return nil, nil, fmt.Errorf("incident id is required")
	}
	inc, err := s.store.IncidentByID(ctx, incID)
	if err != nil {
		return nil, nil, fmt.Errorf("incident not found")
	}
	rep := s.buildIncidentSightline(ctx, inc)
	out := sightlineSummaryMap(rep)
	out["incidentId"] = rep.IncidentID
	out["layers"] = rep.Layers
	out["uiUrl"] = s.uiURL("/incidents/" + url.PathEscape(rep.IncidentID))
	return nil, markUntrusted(out, "leadingTitle", "summaryEn", "summaryCs", "layers"), nil
}

func (s *server) acknowledgeIncident(ctx context.Context, _ *sdkmcp.CallToolRequest, in acknowledgeIncidentInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "incidents:write", "uptime"); err != nil {
		return nil, nil, err
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteAcknowledgeIncident, IdempotencyKey: in.IdempotencyKey,
		IncidentID: strings.TrimSpace(in.ID),
	})
}
