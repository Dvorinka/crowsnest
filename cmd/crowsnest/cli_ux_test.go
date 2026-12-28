package main

import (
	"context"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/cli"
)

func runUX(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut strings.Builder
	err := runWithIO(context.Background(), args, func(string) string { return "" }, strings.NewReader(""), &out, &errOut)
	return out.String(), err
}

func TestCLIVersionAliasesAndJSONNeedNoDatabase(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"-V"}} {
		out, err := runUX(t, args...)
		if err != nil || !strings.HasPrefix(out, "crowsnest ") {
			t.Fatalf("%v out=%q err=%v", args, out, err)
		}
	}
	for _, args := range [][]string{{"--version", "--json"}, {"version", "--json"}} {
		out, err := runUX(t, args...)
		if err != nil || !strings.Contains(out, `"name":"crowsnest"`) || !strings.Contains(out, `"version":`) {
			t.Fatalf("%v out=%q err=%v, want JSON version object", args, out, err)
		}
	}
	if _, err := runUX(t, "version", "--bogus"); err == nil || cli.ExitCode(err) != 2 {
		t.Fatalf("bad version arg err=%v, want exit 2", err)
	}
}

func TestLocalCommandHelpWorksWithoutDatabase(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"serve", "--help"}, "Usage: crowsnest serve"},
		{[]string{"migrate", "-h"}, "Usage: crowsnest migrate"},
		{[]string{"help", "serve"}, "Usage: crowsnest serve"},
		{[]string{"config", "--help"}, "Usage: crowsnest config"},
	}
	for _, tc := range cases {
		out, err := runUX(t, tc.args...)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Fatalf("%v out=%q err=%v, want %q without database config", tc.args, out, err, tc.want)
		}
	}
}

func TestUnknownCommandIsUsageErrorBeforeDatabaseConfig(t *testing.T) {
	out, err := runUX(t, "definitely-not-a-command")
	if err == nil || cli.ExitCode(err) != 2 || !strings.Contains(err.Error(), "unknown command") || !strings.Contains(out, "") {
		t.Fatalf("unknown command out=%q err=%v, want usage exit 2 before DATABASE_URL check", out, err)
	}
}
