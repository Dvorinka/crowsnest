package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/cli"
)

func TestLocalSubcommandsRejectTokenArgumentsWithoutEcho(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{
		"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config"),
		"XDG_CACHE_HOME": filepath.Join(dir, ".cache"), "XDG_DATA_HOME": filepath.Join(dir, ".local"),
		"CROWSNEST_CONFIG": filepath.Join(dir, ".config", "crowsnest", "config.json"),
	}
	getenv := func(key string) string { return env[key] }
	synthetic := "cn_synthetic_local_token_must_not_echo_1234567890"
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"config equals", []string{"config", "check", "--token=" + synthetic}},
		{"config separate", []string{"config", "check", "--token", synthetic}},
		{"config unknown", []string{"config", "--token", synthetic}},
		{"cf equals", []string{"cf", "--token=" + synthetic}},
		{"cf separate", []string{"cf", "bogus", "--token", synthetic}},
		{"blobs equals", []string{"blobs", "--token=" + synthetic}},
		{"blobs separate", []string{"blobs", "bogus", "--token", synthetic}},
		{"agent equals", []string{"agent", "--token=" + synthetic}},
		{"agent separate", []string{"agent", "--token", synthetic}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runWithIO(context.Background(), tc.args, getenv, strings.NewReader(""), &out, &errOut)
			if err == nil || cli.ExitCode(err) != 2 || !strings.Contains(err.Error(), "--token") {
				t.Fatalf("runWithIO(%v) err=%v code=%d, want exit 2 token rejection", tc.args, err, cli.ExitCode(err))
			}
			combined := out.String() + errOut.String() + err.Error()
			if strings.Contains(combined, synthetic) {
				t.Fatalf("runWithIO(%v) echoed synthetic token: %s", tc.args, combined)
			}
			if strings.Contains(combined, "unknown config command") || strings.Contains(combined, "unknown cf command") || strings.Contains(combined, "unknown blobs command") {
				t.Fatalf("runWithIO(%v) reached local dispatcher instead of guard: %s", tc.args, combined)
			}
		})
	}
	if err := cli.RejectTokenArgs([]string{"login", "--token-stdin"}); err != nil {
		t.Fatalf("--token-stdin rejected by guard: %v", err)
	}
	if err := cli.RejectTokenArgs([]string{"mcp", "install", "claude", "--token-stdin"}); err != nil {
		t.Fatalf("mcp install --token-stdin rejected by guard: %v", err)
	}
}
