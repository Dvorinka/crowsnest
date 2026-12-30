// Command openapicheck fails when api/openapi.yaml introduces a
// backward-incompatible change relative to a base git ref.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/surface"
)

func runGit(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func defaultBase() (string, error) {
	// Prefer origin/main merge-base when available, otherwise the branch base
	// 7f0a7f8 pinned in the daily-use overhaul.
	for _, ref := range []string{"origin/main", "7f0a7f8"} {
		if _, err := runGit("rev-parse", "--verify", ref+"^{commit}"); err == nil {
			base, err := runGit("merge-base", "HEAD", ref)
			if err == nil {
				return strings.TrimSpace(string(base)), nil
			}
		}
	}
	return "", fmt.Errorf("could not resolve a base ref (tried origin/main and 7f0a7f8); pass -base")
}

func main() {
	base := flag.String("base", "", "base git ref or commit (default: merge-base of HEAD with origin/main or 7f0a7f8)")
	specPath := flag.String("spec", "api/openapi.yaml", "candidate OpenAPI file")
	jsonOut := flag.Bool("json", false, "print JSON")
	flag.Parse()

	ref := strings.TrimSpace(*base)
	if ref == "" {
		var err error
		ref, err = defaultBase()
		if err != nil {
			fmt.Fprintln(os.Stderr, "openapicheck:", err)
			os.Exit(2)
		}
	}
	baseSpec, err := runGit("show", ref+":api/openapi.yaml")
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapicheck: read base spec:", err)
		os.Exit(2)
	}
	headSpec, err := os.ReadFile(*specPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapicheck: read candidate spec:", err)
		os.Exit(2)
	}
	changes, err := surface.BreakingChanges(baseSpec, headSpec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapicheck:", err)
		os.Exit(2)
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"base": ref, "breaking": changes, "count": len(changes)})
	} else if len(changes) == 0 {
		fmt.Printf("openapicheck: no breaking OpenAPI changes relative to %s (%s)\n", ref, *specPath)
	} else {
		fmt.Printf("openapicheck: %d breaking OpenAPI change(s) relative to %s:\n", len(changes), ref)
		for _, change := range changes {
			fmt.Println(" -", change.String())
		}
	}
	if len(changes) > 0 {
		os.Exit(1)
	}
}
