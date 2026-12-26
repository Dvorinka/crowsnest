package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

// MetricsQuerier is the read-only TSDB interface exposed to the MCP query_metrics tool.
type MetricsQuerier interface {
	InstantQueryPayload(ctx context.Context, projectID, query string, ts time.Time) (metrics.QueryPayload, error)
	RangeQueryPayload(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) (metrics.QueryPayload, error)
}

// Access describes the tools granted to one authenticated MCP principal.
// Read and Write are independent: a write-only key does not gain inventory
// reads, and a read-only key never gains write tools.
type Access struct {
	Read      bool
	Write     bool
	Actor     store.MCPWriteActor
	Metrics   MetricsQuerier
	Telemetry *telemetry.Service
}

func writeAnnotations(title string, destructive bool) *sdkmcp.ToolAnnotations {
	openWorld := false
	return &sdkmcp.ToolAnnotations{
		Title: title, ReadOnlyHint: false, DestructiveHint: &destructive,
		IdempotentHint: true, OpenWorldHint: &openWorld,
	}
}

func (s *server) addWriteTools(out *sdkmcp.Server) {
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: store.MCPWritePauseMonitor, Title: "Pause monitor", Annotations: writeAnnotations("Pause monitor", true),
		Description: "Pause one monitor by id. Requires confirm=true and an idempotencyKey; pausing suppresses checks and alerts.",
	}, s.pauseMonitor)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: store.MCPWriteResumeMonitor, Title: "Resume monitor", Annotations: writeAnnotations("Resume monitor", false),
		Description: "Resume one monitor by id with an idempotencyKey. No monitor configuration is returned or accepted.",
	}, s.resumeMonitor)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: store.MCPWriteResolveIncident, Title: "Resolve incident", Annotations: writeAnnotations("Resolve incident", true),
		Description: "Resolve one open incident by id with a timeline note, confirm=true and an idempotencyKey.",
	}, s.resolveIncident)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: store.MCPWriteAcknowledgeIncident, Title: "Acknowledge incident", Annotations: writeAnnotations("Acknowledge incident", false),
		Description: "Acknowledge one incident by id with an idempotencyKey to record responder acknowledgement and pause further escalation.",
	}, s.acknowledgeIncident)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: store.MCPWriteAddIncidentEvent, Title: "Add incident timeline note", Annotations: writeAnnotations("Add incident timeline note", false),
		Description: "Append one bounded timeline note to an incident by id with an idempotencyKey.",
	}, s.addIncidentEvent)
}

type monitorWriteInput struct {
	ID             string `json:"id" jsonschema:"monitor id"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
	Confirm        bool   `json:"confirm,omitempty" jsonschema:"must be true to confirm pausing"`
}

type resumeMonitorInput struct {
	ID             string `json:"id" jsonschema:"monitor id"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
}

type resolveIncidentInput struct {
	ID             string `json:"id" jsonschema:"incident id"`
	Text           string `json:"text" jsonschema:"resolution timeline note, 1-2000 characters"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
	Confirm        bool   `json:"confirm,omitempty" jsonschema:"must be true to confirm resolving the incident"`
}

type addIncidentEventInput struct {
	ID             string `json:"id" jsonschema:"incident id"`
	Text           string `json:"text" jsonschema:"timeline note, 1-2000 characters"`
	IdempotencyKey string `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
}

func (s *server) pauseMonitor(ctx context.Context, _ *sdkmcp.CallToolRequest, in monitorWriteInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if !in.Confirm {
		return nil, nil, fmt.Errorf("confirmation is required to pause a monitor")
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWritePauseMonitor, IdempotencyKey: in.IdempotencyKey,
		MonitorID: strings.TrimSpace(in.ID), Confirm: in.Confirm,
	})
}

func (s *server) resumeMonitor(ctx context.Context, _ *sdkmcp.CallToolRequest, in resumeMonitorInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteResumeMonitor, IdempotencyKey: in.IdempotencyKey,
		MonitorID: strings.TrimSpace(in.ID),
	})
}

func (s *server) resolveIncident(ctx context.Context, _ *sdkmcp.CallToolRequest, in resolveIncidentInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if !in.Confirm {
		return nil, nil, fmt.Errorf("confirmation is required to resolve an incident")
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteResolveIncident, IdempotencyKey: in.IdempotencyKey,
		IncidentID: strings.TrimSpace(in.ID), Text: strings.TrimSpace(in.Text), Confirm: in.Confirm,
	})
}

func (s *server) addIncidentEvent(ctx context.Context, _ *sdkmcp.CallToolRequest, in addIncidentEventInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteAddIncidentEvent, IdempotencyKey: in.IdempotencyKey,
		IncidentID: strings.TrimSpace(in.ID), Text: strings.TrimSpace(in.Text),
	})
}

func (s *server) applyWrite(ctx context.Context, in store.MCPWriteInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if !s.access.Write {
		return nil, nil, fmt.Errorf("write scope is required")
	}
	output, err := s.store.ApplyMCPWrite(ctx, in)
	if err != nil {
		return nil, nil, mcpWriteError(err)
	}
	var result map[string]any
	if err := json.Unmarshal(output.Result, &result); err != nil {
		return nil, nil, fmt.Errorf("write returned an invalid result")
	}
	return nil, result, nil
}

func mcpWriteError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("monitor or incident not found")
	case errors.Is(err, store.ErrExists):
		return fmt.Errorf("write conflicts with current state or idempotency key")
	case errors.Is(err, store.ErrInvalid):
		return fmt.Errorf("invalid write request")
	default:
		return fmt.Errorf("write could not be completed")
	}
}
