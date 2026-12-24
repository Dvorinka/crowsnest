package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestImportAlertmanagerCommandIsRepeatable(t *testing.T) {
	pool := testdb.New(t)
	path := filepath.Join(t.TempDir(), "alertmanager.yaml")
	if err := os.WriteFile(path, []byte(`route:
  receiver: ops
  match:
    severity: critical
receivers:
  - name: ops
    webhook_configs:
      - url: https://hooks.example.test/ops
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := importPrometheusCommand(t.Context(), []string{"--alertmanager", path}, pool, &out); err != nil {
		t.Fatalf("first import: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "imported: 1 receivers created, 1 rules created, 0 existing, 0 failed") {
		t.Fatalf("first import output = %q", out.String())
	}
	out.Reset()
	if err := importPrometheusCommand(t.Context(), []string{"--alertmanager", path, "--dry-run"}, pool, &out); err != nil {
		t.Fatalf("repeat dry-run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "dry run: 0 receivers created, 0 rules created, 2 existing, 0 failed") {
		t.Fatalf("repeat output = %q", out.String())
	}
	var channels, rules int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_channels`).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_rules WHERE match_type = 'metric'`).Scan(&rules); err != nil {
		t.Fatal(err)
	}
	if channels != 1 || rules != 1 {
		t.Fatalf("after repeat channels=%d metric rules=%d, want 1 and 1", channels, rules)
	}
}
