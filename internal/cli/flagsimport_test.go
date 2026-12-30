package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlagsImportCLIFileStdinDryRunAndOutput(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "Bearer cn_abcdefghijklmnopqrstuvwxyz" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"no token","request_id":"r"}}`, http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			http.Error(w, `{"error":{"code":"invalid_json","message":"bad body","request_id":"r"}}`, http.StatusBadRequest)
			return
		}
		dryRun, _ := gotBody["dryRun"].(bool)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"dryRun":%t,"total":2,"created":1,"updated":0,"unchanged":0,"skipped":1,"results":[{"key":"new-checkout","action":"created","type":"boolean","issues":[]},{"key":"Bad Key","action":"skipped","skipReason":"invalid_key","issues":[{"key":"Bad Key","code":"invalid_key","message":"flag key must be valid"}]}]}`, dryRun)
	}))
	defer server.Close()
	dir := t.TempDir()
	env := map[string]string{
		"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, "xdg"),
		"CROWSNEST_SERVER": server.URL, "CROWSNEST_TOKEN": "cn_abcdefghijklmnopqrstuvwxyz",
	}
	exportPath := filepath.Join(dir, "posthog-flags.json")
	if err := os.WriteFile(exportPath, []byte(`[{"key":"new-checkout","active":true},{"key":"Bad Key"}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	// File input and dry-run: request carries the parsed flags array and dryRun.
	out, _, err := runTestCLI(t, []string{"flags", "import", "--file", exportPath, "--dry-run"}, env, "")
	if err != nil {
		t.Fatalf("flags import --file: %v", err)
	}
	if gotPath != "/api/v1/flags/import" {
		t.Fatalf("request path = %q", gotPath)
	}
	if gotBody["dryRun"] != true {
		t.Fatalf("dryRun not forwarded: %#v", gotBody)
	}
	flagsArr, ok := gotBody["flags"].([]any)
	if !ok || len(flagsArr) != 2 {
		t.Fatalf("flags payload = %#v", gotBody["flags"])
	}
	if !strings.Contains(out, "preview (dry run)") || !strings.Contains(out, "created   new-checkout") || !strings.Contains(out, "invalid_key") {
		t.Fatalf("summary output = %q", out)
	}

	// Stdin input with --json emits the API response as JSON.
	gotBody = nil
	out, _, err = runTestCLI(t, []string{"flags", "import", "--file", "-", "--json"}, env, `{"results":[{"key":"new-checkout","active":true}]}`)
	if err != nil {
		t.Fatalf("flags import stdin: %v", err)
	}
	if gotBody["dryRun"] != false {
		t.Fatalf("dryRun should default false: %#v", gotBody)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("json output invalid: %v (%s)", err, out)
	}
	if parsed["created"] != float64(1) {
		t.Fatalf("json output = %#v", parsed)
	}

	// Missing file and malformed JSON fail with usage errors.
	if _, _, err := runTestCLI(t, []string{"flags", "import", "--file", filepath.Join(dir, "missing.json")}, env, ""); ExitCode(err) != 2 {
		t.Fatalf("missing file exit = %d (%v)", ExitCode(err), err)
	}
	if _, _, err := runTestCLI(t, []string{"flags", "import", "--file", "-"}, env, "not json"); ExitCode(err) != 2 {
		t.Fatalf("bad json exit = %d (%v)", ExitCode(err), err)
	}
	if _, _, err := runTestCLI(t, []string{"flags", "import"}, env, ""); ExitCode(err) != 2 {
		t.Fatalf("missing file arg exit = %d (%v)", ExitCode(err), err)
	}
}
