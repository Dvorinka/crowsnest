// Command surfacegen renders internal/surface/table_gen.go, docs/api-coverage.md,
// docs/cli.md and llms.txt from api/openapi.yaml and the CLI/MCP definitions.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	check := flag.Bool("check", false, "verify generated files are up to date without writing")
	flag.Parse()
	root, err := os.Getwd()
	if err != nil {
		fatalf("%v", err)
	}
	if err := run(root, *check); err != nil {
		fatalf("%v", err)
	}
}

func run(root string, check bool) error {
	files, err := renderAll(root)
	if err != nil {
		return err
	}
	stale := false
	for rel, content := range files {
		path := filepath.Join(root, rel)
		existing, readErr := os.ReadFile(path)
		if readErr != nil || string(existing) != string(content) {
			if check {
				fmt.Fprintln(os.Stderr, "stale generated file:", rel)
				stale = true
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, content, 0o644); err != nil {
				return err
			}
			fmt.Println("wrote", rel)
		}
	}
	if stale {
		return fmt.Errorf("generated files are out of date; run `go run ./tools/surfacegen`")
	}
	return nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
