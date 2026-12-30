package mcp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func (s *server) addTelemetryTools(out *sdkmcp.Server) {
	if s.access.Telemetry == nil {
		return
	}
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "search_traces", Title: "Search traces", Annotations: readOnlyAnnotations("Search traces"),
		Description: "Search OpenTelemetry traces for the current project using crowsnest search syntax (requires traces module and a telemetry store).",
	}, s.searchTraces)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "get_trace", Title: "Get trace", Annotations: readOnlyAnnotations("Get trace"),
		Description: "Fetch spans for one trace ID in the current project (requires traces module and a telemetry store).",
	}, s.getTraceTool)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "search_logs", Title: "Search logs", Annotations: readOnlyAnnotations("Search logs"),
		Description: "Search logs for the current project using crowsnest search syntax (requires logs module and a telemetry store).",
	}, s.searchLogs)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "get_service_map", Title: "Get service map", Annotations: readOnlyAnnotations("Get service map"),
		Description: "Build the project-scoped service map from span and dependency metrics plus a bounded span sample.",
	}, s.getServiceMapTool)
}

type telemetrySearchInput struct {
	Query   string `json:"query,omitempty" jsonschema:"crowsnest search syntax, e.g. service:api status:error"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"lookback minutes (1-10080), defaults to 60"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum rows (1-100), defaults to 25"`
}

type getTraceInput struct {
	TraceID string `json:"traceId" jsonschema:"hex trace identifier"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum spans (1-500), defaults to 200"`
}

type serviceMapInput struct {
	Range string `json:"range,omitempty" jsonschema:"1h, 6h, 24h or 7d (defaults to 1h)"`
}

func (s *server) telemetryContext(ctx context.Context, module string) (string, error) {
	projectID, err := s.requireModule(ctx, module)
	if err != nil {
		return "", errors.New(module + " module is disabled for this project")
	}
	if s.access.Telemetry == nil || !s.access.Telemetry.Enabled() || !s.access.Telemetry.Available(ctx) {
		return "", errors.New("telemetry store is not configured or unavailable")
	}
	return projectID, nil
}

func (s *server) searchTraces(ctx context.Context, _ *sdkmcp.CallToolRequest, in telemetrySearchInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.requireScope("traces:read"); err != nil {
		return nil, nil, err
	}
	projectID, err := s.telemetryContext(ctx, "traces")
	if err != nil {
		return nil, map[string]any{"available": false, "reason": err.Error()}, nil
	}
	minutes := in.Minutes
	if minutes <= 0 || minutes > 10080 {
		minutes = 60
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	end := time.Now().UTC()
	res, err := s.access.Telemetry.ListTraces(ctx, telemetry.TraceListOptions{
		ProjectID: projectID, Query: in.Query, Start: end.Add(-time.Duration(minutes) * time.Minute), End: end,
		Sort: "slow", Limit: limit, Timeout: 5 * time.Second,
	})
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"available": true, "total": res.Total, "traces": res.Traces,
		"uiUrl": s.uiURL("/traces"),
	}
	return nil, markUntrusted(out, "traces[].rootSpanName", "traces[].serviceName", "traces[].attributes"), nil
}

func (s *server) getTraceTool(ctx context.Context, _ *sdkmcp.CallToolRequest, in getTraceInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.requireScope("traces:read"); err != nil {
		return nil, nil, err
	}
	projectID, err := s.telemetryContext(ctx, "traces")
	if err != nil {
		return nil, map[string]any{"available": false, "reason": err.Error()}, nil
	}
	tid := strings.TrimSpace(in.TraceID)
	if tid == "" {
		return nil, nil, errors.New("traceId is required")
	}
	limit := in.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	res, err := s.access.Telemetry.GetTrace(ctx, projectID, tid, limit)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"available": true, "traceId": res.TraceID, "spans": res.Spans, "truncated": res.Truncated, "logCount": res.LogCount,
		"uiUrl": s.uiURL("/traces/" + url.PathEscape(res.TraceID)),
	}
	if res.Truncated {
		out["continuation"] = map[string]any{"tool": "get_trace", "increaseLimit": "raise limit up to 500"}
	}
	return nil, markUntrusted(out, "spans[].spanName", "spans[].serviceName", "spans[].attributes", "spans[].events"), nil
}

func (s *server) searchLogs(ctx context.Context, _ *sdkmcp.CallToolRequest, in telemetrySearchInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.requireScope("logs:read"); err != nil {
		return nil, nil, err
	}
	projectID, err := s.telemetryContext(ctx, "logs")
	if err != nil {
		return nil, map[string]any{"available": false, "reason": err.Error()}, nil
	}
	minutes := in.Minutes
	if minutes <= 0 || minutes > 10080 {
		minutes = 60
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	end := time.Now().UTC()
	res, err := s.access.Telemetry.QueryLogs(ctx, projectID, in.Query, end.Add(-time.Duration(minutes)*time.Minute), end, limit, 5*time.Second)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"available": true, "total": res.Total, "logs": res.Logs, "uiUrl": s.uiURL("/logs")}
	return nil, markUntrusted(out, "logs[].body", "logs[].serviceName", "logs[].logAttributes", "logs[].resourceAttributes"), nil
}

func (s *server) getServiceMapTool(ctx context.Context, _ *sdkmcp.CallToolRequest, in serviceMapInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.requireScope("traces:read"); err != nil {
		return nil, nil, err
	}
	projectID, err := s.telemetryContext(ctx, "traces")
	if err != nil {
		return nil, map[string]any{"available": false, "reason": err.Error()}, nil
	}
	dur := time.Hour
	switch strings.ToLower(strings.TrimSpace(in.Range)) {
	case "6h":
		dur = 6 * time.Hour
	case "24h":
		dur = 24 * time.Hour
	case "7d":
		dur = 7 * 24 * time.Hour
	}
	end := time.Now().UTC()
	start := end.Add(-dur)
	svcs, err := s.access.Telemetry.ServiceMetrics(ctx, projectID, start, end)
	if err != nil {
		return nil, nil, err
	}
	deps, err := s.access.Telemetry.DependencyMetrics(ctx, projectID, start, end)
	if err != nil {
		return nil, nil, err
	}
	spans, _, truncated, err := s.access.Telemetry.SampleSpans(ctx, projectID, start, end, 20000)
	if err != nil {
		return nil, nil, err
	}
	m := telemetry.BuildServiceMap(telemetry.MapInput{
		ProjectID: projectID, Start: start, End: end, Services: svcs, Dependencies: deps, Spans: spans, MaxSpans: 20000, Truncated: truncated,
	})
	out := map[string]any{"available": true, "range": m.Range, "nodes": m.Nodes, "edges": m.Edges, "sample": m.Sample, "truncated": m.Truncated, "uiUrl": s.uiURL("/services")}
	if m.Truncated {
		out["continuation"] = map[string]any{"tool": "get_service_map", "note": "sample truncated; narrow range or focus"}
	}
	return nil, markUntrusted(out, "nodes[].serviceName", "nodes[].dependencyTarget", "edges[].source", "edges[].target"), nil
}

var _ = store.ErrNotFound
