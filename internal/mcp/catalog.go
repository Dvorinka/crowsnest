package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

// CatalogSnapshot is the MCP surface as advertised over tools/list, plus
// resources and prompts, without touching a database.
type CatalogSnapshot struct {
	Tools             []*sdkmcp.Tool             `json:"tools"`
	Resources         []*sdkmcp.Resource         `json:"resources"`
	ResourceTemplates []*sdkmcp.ResourceTemplate `json:"resourceTemplates"`
	Prompts           []*sdkmcp.Prompt           `json:"prompts"`
	ToolsJSON         []byte
}

// Catalog builds a full-access server definition with optional telemetry
// configured and reads its advertised lists.
func Catalog(version string) (CatalogSnapshot, error) {
	return catalog(version, true)
}

// CatalogCore builds the tool list without the optional ClickHouse telemetry
// tools, which is what a Core-only deployment advertises.
func CatalogCore(version string) (CatalogSnapshot, error) {
	return catalog(version, false)
}

func catalog(version string, telemetryConfigured bool) (CatalogSnapshot, error) {
	stubMetrics := &metrics.Store{}
	var telemetryService telemetry.TelemetryStore
	if telemetryConfigured {
		telemetryService = &telemetry.Service{}
	}
	server := NewWithAccess(nil, version, Access{
		Read: true, Write: true, Metrics: stubMetrics, Telemetry: telemetryService,
		Settings: settings.New(settings.Config{}), PublicURL: "http://localhost",
	})
	ctx := context.Background()
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	defer serverSession.Close()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "catalog", Version: version}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		return CatalogSnapshot{}, fmt.Errorf("list tools: %w", err)
	}
	resources, err := session.ListResources(ctx, nil)
	if err != nil {
		return CatalogSnapshot{}, fmt.Errorf("list resources: %w", err)
	}
	templates, err := session.ListResourceTemplates(ctx, nil)
	if err != nil {
		return CatalogSnapshot{}, fmt.Errorf("list resource templates: %w", err)
	}
	prompts, err := session.ListPrompts(ctx, nil)
	if err != nil {
		return CatalogSnapshot{}, fmt.Errorf("list prompts: %w", err)
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	return CatalogSnapshot{
		Tools: tools.Tools, Resources: resources.Resources, ResourceTemplates: templates.ResourceTemplates,
		Prompts: prompts.Prompts, ToolsJSON: raw,
	}, nil
}
