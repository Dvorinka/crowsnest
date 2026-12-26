package surface_test

import (
	"reflect"
	"strings"
	"testing"

	openapi "github.com/Dvorinka/crowsnest/api"
	"github.com/Dvorinka/crowsnest/internal/mcp"
	"github.com/Dvorinka/crowsnest/internal/surface"
)

func TestTableMatchesSpecAndEveryOperationHasDecision(t *testing.T) {
	ops, err := surface.Catalog(openapi.YAML)
	if err != nil {
		t.Fatal(err)
	}
	table := surface.Operations()
	if !reflect.DeepEqual(ops, table) {
		t.Fatalf("internal/surface/table_gen.go is out of date with api/openapi.yaml; run `go run ./tools/surfacegen`")
	}
	seen := map[string]string{}
	for _, op := range ops {
		key := op.Method + " " + op.Path
		if op.CLICommand == "" && op.MCPTool == "" && op.Excluded == "" {
			t.Errorf("%s has no coverage decision", key)
		}
		if op.Excluded != "" && (op.CLICommand != "" || op.MCPTool != "") {
			t.Errorf("%s is excluded but also mapped", key)
		}
		if op.Excluded == "" && op.CLICommand == "" {
			t.Errorf("%s is not excluded and has no CLI command", key)
		}
		if op.CLICommand != "" {
			parts := strings.Fields(op.CLICommand)
			if len(parts) != 2 {
				t.Errorf("%s CLI command %q is not <noun> <verb>", key, op.CLICommand)
			}
			if other, dup := seen[op.CLICommand]; dup {
				t.Errorf("CLI command %q is shared by %s and %s", op.CLICommand, other, key)
			}
			seen[op.CLICommand] = key
		}
	}
	if len(ops) < 250 {
		t.Fatalf("expected full API surface, got %d operations", len(ops))
	}
}

func TestCheckGeneratedFailsWhenTableIsStale(t *testing.T) {
	if err := surface.CheckGenerated("../.."); err != nil {
		t.Fatal(err)
	}
}

func TestMCPMappingMatchesAdvertisedCapabilities(t *testing.T) {
	ops, err := surface.Catalog(openapi.YAML)
	if err != nil {
		t.Fatal(err)
	}
	core, err := mcp.CatalogCore("test")
	if err != nil {
		t.Fatal(err)
	}
	full, err := mcp.Catalog("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(core.Tools) != 36 || len(full.Tools) != 40 {
		t.Fatalf("tool counts core=%d configured=%d, want 36 and 40", len(core.Tools), len(full.Tools))
	}
	coreNames := map[string]bool{}
	for _, tool := range core.Tools {
		coreNames[tool.Name] = true
	}
	fullNames := map[string]bool{}
	for _, tool := range full.Tools {
		fullNames[tool.Name] = true
	}
	for _, name := range []string{"search_traces", "get_trace", "search_logs", "get_service_map"} {
		if coreNames[name] || !fullNames[name] {
			t.Fatalf("optional telemetry tool %q presence core=%v configured=%v", name, coreNames[name], fullNames[name])
		}
	}
	byKey := map[string]surface.Operation{}
	for _, op := range ops {
		byKey[op.Method+" "+op.Path] = op
		if op.MCPTool == "" {
			continue
		}
		if !fullNames[op.MCPTool] {
			t.Errorf("%s maps to unadvertised MCP tool %q", op.Method+" "+op.Path, op.MCPTool)
		}
		if !coreNames[op.MCPTool] {
			switch op.Method + " " + op.Path {
			case "GET /service-map", "GET /traces", "GET /traces/{traceId}", "GET /logs":
			default:
				t.Errorf("%s maps core operation to optional-only tool %q", op.Method+" "+op.Path, op.MCPTool)
			}
		}
	}
	for _, key := range []string{
		"GET /bootstrap", "GET /changes", "POST /domains", "PATCH /domains/{name}", "DELETE /domains/{name}",
		"GET /domains/{name}/screenshots", "GET /domains/{name}/subdomains", "GET /oncall/ical",
		"GET /releases", "GET /issues/{id}/attachments", "GET /logs/tail",
		"GET /projects/{id}", "GET /workspaces/{workspaceId}", "GET /workspaces/{workspaceId}/projects",
	} {
		op, ok := byKey[key]
		if !ok {
			t.Fatalf("spec missing %s", key)
		}
		if op.MCPTool != "" {
			t.Errorf("%s must not claim MCP coverage through %q", key, op.MCPTool)
		}
		if op.CLICommand == "" && op.Excluded == "" {
			t.Errorf("%s lost its CLI/exclusion decision", key)
		}
	}
}
