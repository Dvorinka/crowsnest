package surface

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// Catalog reads the checked-in OpenAPI contract and applies coverage decisions.
func Catalog(spec []byte) ([]Operation, error) {
	ops, err := Load(spec)
	if err != nil {
		return nil, err
	}
	return Build(ops)
}

// Operations returns the checked-in generated table.
func Operations() []Operation {
	out := make([]Operation, len(operationTable))
	copy(out, operationTable)
	return out
}

// CheckGenerated verifies internal/surface/table_gen.go matches api/openapi.yaml.
func CheckGenerated(root string) error {
	spec, err := os.ReadFile(filepath.Join(root, "api", "openapi.yaml"))
	if err != nil {
		return err
	}
	ops, err := Catalog(spec)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(filepath.Join(root, "internal", "surface", "table_gen.go"))
	if err != nil {
		return err
	}
	want := TableGoSource(ops)
	if !bytes.Equal(got, want) {
		return &StaleError{Path: "internal/surface/table_gen.go"}
	}
	return nil
}

// StaleError reports a generated file that needs `go run ./tools/surfacegen`.
type StaleError struct{ Path string }

func (e *StaleError) Error() string {
	return e.Path + " is out of date; run `go run ./tools/surfacegen`"
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
