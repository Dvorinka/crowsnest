package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/sightline"
	"github.com/Dvorinka/crowsnest/internal/store"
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
		Description: "Correlate changes, hosts, issues and incident edge failures around an incident onset (deterministic EN/CS summary, no model calls).",
	}, s.getSightline)
}

func (s *server) getSightline(ctx context.Context, _ *sdkmcp.CallToolRequest, in getSightlineInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	incID := strings.TrimSpace(in.ID)
	if incID == "" {
		return nil, nil, fmt.Errorf("incident id is required")
	}
	inc, err := s.store.IncidentByID(ctx, incID)
	if err != nil {
		return nil, nil, fmt.Errorf("incident not found")
	}
	windowStart := inc.StartedAt.Add(-30 * time.Minute)
	windowEnd := inc.StartedAt.Add(15 * time.Minute)
	si := sightline.Input{
		IncidentID:    inc.ID,
		IncidentTitle: inc.Title,
		StartedAt:     inc.StartedAt,
		BaselineDays:  7,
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
	if issues, _, err := s.store.ListIssues(ctx, store.IssueFilter{Limit: 10}); err == nil {
		for _, iss := range issues {
			if !iss.LastSeenAt.Before(windowStart) && !iss.LastSeenAt.After(windowEnd) {
				si.Errors = append(si.Errors, sightline.LayerEvidence{
					Title: iss.Title, Detail: fmt.Sprintf("%d events", iss.EventCount), Onset: iss.LastSeenAt, Severity: "critical", Observed: int(iss.EventCount),
				})
			}
		}
	}
	rep := sightline.Analyze(si)
	return nil, map[string]any{
		"incidentId":        rep.IncidentID,
		"confidence":        rep.Confidence,
		"leadingLayer":      rep.LeadingLayer,
		"leadingTitle":      rep.LeadingTitle,
		"summaryEn":         rep.SummaryEN,
		"summaryCs":         rep.SummaryCS,
		"simultaneous":      rep.Simultaneous,
		"hasSufficientData": rep.HasSufficient,
		"layers":            rep.Layers,
	}, nil
}

func (s *server) acknowledgeIncident(ctx context.Context, _ *sdkmcp.CallToolRequest, in acknowledgeIncidentInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteAcknowledgeIncident, IdempotencyKey: in.IdempotencyKey,
		IncidentID: strings.TrimSpace(in.ID),
	})
}
