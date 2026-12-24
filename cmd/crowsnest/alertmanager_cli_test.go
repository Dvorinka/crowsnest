package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestImportAlertmanagerCLIReplyNoOp(t *testing.T) {
	pool := testdb.New(t)
	path := filepath.Join(t.TempDir(), "alertmanager.yml")
	yaml := `route:
  receiver: ops
  match:
    severity: critical
receivers:
  - name: ops
    webhook_configs:
      - url: https://hooks.example.test/ops
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	counts := func() (channels, rules int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels`).Scan(&channels); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE match_type = 'metric'`).Scan(&rules); err != nil {
			t.Fatal(err)
		}
		return channels, rules
	}
	var out bytes.Buffer
	if err := importCommand(t.Context(), []string{"prometheus", "--alertmanager", path, "--dry-run"}, pool, &out); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if channels, rules := counts(); channels != 0 || rules != 0 {
		t.Fatalf("dry run wrote channels=%d rules=%d", channels, rules)
	}
	if !strings.Contains(out.String(), "dry run: 1 receivers created, 1 rules created") {
		t.Errorf("dry run output = %q", out.String())
	}

	out.Reset()
	if err := importCommand(t.Context(), []string{"prometheus", "--alertmanager", path}, pool, &out); err != nil {
		t.Fatalf("import: %v", err)
	}
	if channels, rules := counts(); channels != 1 || rules != 1 {
		t.Fatalf("import wrote channels=%d rules=%d, want 1/1", channels, rules)
	}
	if !strings.Contains(out.String(), "imported: 1 receivers created, 1 rules created") {
		t.Errorf("import output = %q", out.String())
	}

	out.Reset()
	if err := importCommand(t.Context(), []string{"prometheus", "--alertmanager", path}, pool, &out); err != nil {
		t.Fatalf("repeat import: %v", err)
	}
	if channels, rules := counts(); channels != 1 || rules != 1 {
		t.Fatalf("repeat changed channels=%d rules=%d", channels, rules)
	}
	if !strings.Contains(out.String(), "0 receivers created, 0 rules created, 2 existing, 0 failed") {
		t.Errorf("repeat output = %q", out.String())
	}
}
