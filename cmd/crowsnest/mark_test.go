package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestMarkDeployCommand(t *testing.T) {
	pool := testdb.New(t)
	var out bytes.Buffer
	if err := markCommand(t.Context(), []string{"deploy", "--version", "v1.1.0", "--env", "staging"}, pool, &out); err != nil {
		t.Fatalf("mark deploy: %v", err)
	}
	if !strings.Contains(out.String(), "Deploy v1.1.0") {
		t.Fatalf("unexpected output: %q", out.String())
	}
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM change_events WHERE kind = 'deploy' AND version = 'v1.1.0' AND environment = 'staging'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("change_events count = %d, want 1", count)
	}
	if err := markCommand(t.Context(), []string{"deploy", "--version", "v2", "--project", "proj_missing"}, pool, &out); err == nil {
		t.Fatal("expected error for missing project")
	}
}

func TestParseRolesAndBytes(t *testing.T) {
	roles, err := parseRoles("serve, ingest")
	if err != nil || !roles["serve"] || !roles["ingest"] || roles["worker"] {
		t.Fatalf("roles = %v err = %v", roles, err)
	}
	if _, err := parseRoles("unknown"); err == nil {
		t.Fatal("expected error for unknown role")
	}
	for raw, want := range map[string]int64{
		"1024":  1024,
		"64MiB": 64 << 20,
		"2GiB":  2 << 30,
	} {
		got, err := parseByteSize(raw)
		if err != nil || got != want {
			t.Fatalf("parseByteSize(%q) = %d err=%v, want %d", raw, got, err, want)
		}
	}
	if _, err := parseByteSize("0"); err == nil {
		t.Fatal("expected error for zero size")
	}
}
