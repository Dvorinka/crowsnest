package surface_test

import (
	"reflect"
	"strings"
	"testing"

	openapi "github.com/Dvorinka/crowsnest/api"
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
