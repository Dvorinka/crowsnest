package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

// MetricsQuerier is the read-only TSDB interface exposed to the MCP query_metrics tool.
type MetricsQuerier interface {
	InstantQueryPayload(ctx context.Context, projectID, query string, ts time.Time) (metrics.QueryPayload, error)
	RangeQueryPayload(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) (metrics.QueryPayload, error)
	Series(ctx context.Context, projectID string, matchSpecs []string, start, end time.Time) ([]map[string]string, error)
	LabelNames(ctx context.Context, projectID string, matchSpecs []string, start, end time.Time) ([]string, error)
	LabelValues(ctx context.Context, projectID, name string, matchSpecs []string, start, end time.Time) ([]string, error)
	Metadata(projectID, metric string, limit int) map[string][]map[string]string
	Cardinality(ctx context.Context, projectID string, topN int) (metrics.CardinalityReport, error)
}

// Access describes the tools granted to one authenticated MCP principal.
// Read and Write are independent: a write-only key does not gain inventory
// reads, and a read-only key never gains write tools.
type Access struct {
	Read        bool
	Write       bool
	Actor       store.MCPWriteActor
	Metrics     MetricsQuerier
	Telemetry   telemetry.TelemetryStore
	PublicURL   string
	UserID      string
	WorkspaceID string
	ProjectID   string
	// IsAPIKey distinguishes bearer keys (whose scopes are enforced) from
	// cookie sessions. Cookie sessions stay read-only and rely on workspace
	// roles, matching the HTTP API's need() middleware.
	IsAPIKey      bool
	Scopes        []string
	UserRole      string
	WorkspaceRole string
	ProjectPinned bool
	Modules       map[string]bool
	Settings      *settings.Service
}

func mcpScopeAllowed(scopes []string, need string) bool {
	for _, scope := range scopes {
		if scope == "*" || scope == need {
			return true
		}
		if strings.HasSuffix(scope, ":*") && strings.HasPrefix(need, strings.TrimSuffix(scope, "*")) {
			return true
		}
	}
	return false
}

func canWriteProject(role string) bool {
	return role == "owner" || role == "admin" || role == "member"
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
		Description: "Append one bounded timeline note to an incident by id with an idempotencyKey. The text is stored and returned as untrusted data.",
	}, s.addIncidentEvent)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "create_silence", Title: "Create alert silence", Annotations: writeAnnotations("Create alert silence", true),
		Description: "Preview or create a time-boxed alert silence for the project. Requires confirm=true and an idempotencyKey. Without confirm=true it returns a preview and writes nothing.",
		InputSchema: schemaWithExample(schemaObj(map[string]any{
			"name":            propStr("short silence name, 1-120 characters"),
			"matchers":        map[string]any{"type": "object", "description": "label matchers such as monitor id or severity", "additionalProperties": map[string]any{"type": "string"}},
			"comment":         propStr("operator note, up to 2000 characters"),
			"durationMinutes": propInt("minutes until the silence expires (5-43200); defaults to 120"),
			"idempotencyKey":  propStr("unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"),
			"confirm":         propBool("must be true to create the silence; omit to receive a preview"),
		}, []string{"name", "idempotencyKey"}), map[string]any{
			"name": "Deployment freeze", "matchers": map[string]any{"monitor": "mon_..."},
			"durationMinutes": 30, "idempotencyKey": "freeze-2026-12-26", "confirm": false,
		}),
	}, s.createSilence)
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
	if err := s.authorizeWrite(ctx, "monitors:write", "uptime"); err != nil {
		return nil, nil, err
	}
	id := strings.TrimSpace(in.ID)
	if !in.Confirm {
		m, err := s.monitorByInput(ctx, id, "")
		if err != nil {
			return nil, nil, mcpWriteError(err)
		}
		return nil, map[string]any{
			"preview": true, "confirmationRequired": true, "action": store.MCPWritePauseMonitor,
			"monitorId": m.ID, "name": m.Name, "currentStatus": m.Status,
			"effect": "Pausing suppresses checks and alerts until resumed. Re-run with confirm=true and the same idempotencyKey to apply.",
			"uiUrl":  s.uiURL("/monitors/" + url.PathEscape(m.ID)),
		}, nil
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWritePauseMonitor, IdempotencyKey: in.IdempotencyKey,
		MonitorID: id, Confirm: in.Confirm,
	})
}

func (s *server) resumeMonitor(ctx context.Context, _ *sdkmcp.CallToolRequest, in resumeMonitorInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "monitors:write", "uptime"); err != nil {
		return nil, nil, err
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteResumeMonitor, IdempotencyKey: in.IdempotencyKey,
		MonitorID: strings.TrimSpace(in.ID),
	})
}

func (s *server) resolveIncident(ctx context.Context, _ *sdkmcp.CallToolRequest, in resolveIncidentInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "incidents:write", "uptime"); err != nil {
		return nil, nil, err
	}
	id := strings.TrimSpace(in.ID)
	if !in.Confirm {
		inc, err := s.store.IncidentByID(ctx, id)
		if err != nil {
			return nil, nil, mcpWriteError(err)
		}
		return nil, map[string]any{
			"preview": true, "confirmationRequired": true, "action": store.MCPWriteResolveIncident,
			"incidentId": inc.ID, "title": inc.Title, "currentState": inc.State, "noteLength": len([]rune(strings.TrimSpace(in.Text))),
			"effect": "Resolving closes an open incident and appends the note to its timeline. Re-run with confirm=true and the same idempotencyKey to apply.",
			"uiUrl":  s.uiURL("/incidents/" + url.PathEscape(inc.ID)),
		}, nil
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteResolveIncident, IdempotencyKey: in.IdempotencyKey,
		IncidentID: id, Text: strings.TrimSpace(in.Text), Confirm: in.Confirm,
	})
}

func (s *server) addIncidentEvent(ctx context.Context, _ *sdkmcp.CallToolRequest, in addIncidentEventInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "incidents:write", "uptime"); err != nil {
		return nil, nil, err
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteAddIncidentEvent, IdempotencyKey: in.IdempotencyKey,
		IncidentID: strings.TrimSpace(in.ID), Text: strings.TrimSpace(in.Text),
	})
}

type createSilenceInput struct {
	Name            string            `json:"name" jsonschema:"short silence name, 1-120 characters"`
	Matchers        map[string]string `json:"matchers,omitempty" jsonschema:"label matchers such as {\"monitor\":\"mon_id\"} or {\"severity\":\"critical\"}"`
	Comment         string            `json:"comment,omitempty" jsonschema:"operator note, up to 2000 characters"`
	DurationMinutes int               `json:"durationMinutes,omitempty" jsonschema:"minutes until the silence expires (5-43200); defaults to 120"`
	IdempotencyKey  string            `json:"idempotencyKey" jsonschema:"unique key for safe retries; 1-128 ASCII letters, digits, dot, underscore, colon, tilde or hyphen"`
	Confirm         bool              `json:"confirm,omitempty" jsonschema:"must be true to create the silence; omit to receive a preview"`
}

func (s *server) createSilence(ctx context.Context, _ *sdkmcp.CallToolRequest, in createSilenceInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "notifications:write", ""); err != nil {
		return nil, nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 120 {
		return nil, nil, fmt.Errorf("name must be between 1 and 120 characters")
	}
	if in.DurationMinutes != 0 && (in.DurationMinutes < 5 || in.DurationMinutes > 60*24*30) {
		return nil, nil, fmt.Errorf("durationMinutes must be between 5 and 43200")
	}
	if len(in.Matchers) > 20 {
		return nil, nil, fmt.Errorf("matchers may contain at most 20 entries")
	}
	if len([]rune(in.Comment)) > 2000 {
		return nil, nil, fmt.Errorf("comment must be at most 2000 characters")
	}
	duration := in.DurationMinutes
	if duration == 0 {
		duration = 120
	}
	if !in.Confirm {
		now := time.Now().UTC()
		return nil, map[string]any{
			"preview": true, "confirmationRequired": true, "action": store.MCPWriteCreateSilence,
			"name": name, "matchers": in.Matchers, "commentIncluded": in.Comment != "",
			"durationMinutes": duration, "presumedStartsAt": now, "presumedEndsAt": now.Add(time.Duration(duration) * time.Minute),
			"effect": "A silence suppresses alert notifications until it expires. Nothing is written until confirm=true and an idempotencyKey are supplied.",
			"uiUrl":  s.uiURL("/alerts?tab=silences"),
		}, nil
	}
	if !s.access.Write {
		return nil, nil, fmt.Errorf("write scope is required")
	}
	return s.applyWrite(ctx, store.MCPWriteInput{
		Actor: s.access.Actor, Tool: store.MCPWriteCreateSilence, IdempotencyKey: in.IdempotencyKey,
		SilenceName: name, Matchers: in.Matchers, Text: strings.TrimSpace(in.Comment), DurationMinutes: duration, Confirm: true,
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
