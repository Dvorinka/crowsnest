package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCFCommandValidation(t *testing.T) {
	emptyEnv := func(string) string { return "" }
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "usage:"},
		{"unknown", []string{"bogus"}, "unknown cf command"},
		{"zones extra arg", []string{"zones", "extra"}, "usage:"},
		{"records missing arg", []string{"records"}, "usage:"},
		{"sync missing arg", []string{"sync"}, "usage:"},
		{"sync-all extra arg", []string{"sync-all", "extra"}, "usage:"},
		{"setup missing arg", []string{"setup"}, "usage:"},
		{"zones missing token", []string{"zones"}, "CLOUDFLARE_API_TOKEN"},
		{"records missing token", []string{"records", "example.com"}, "CLOUDFLARE_API_TOKEN"},
		{"sync missing db", []string{"sync", "example.com"}, "DATABASE_URL"},
		{"sync-all missing db", []string{"sync-all"}, "DATABASE_URL"},
		{"setup missing db", []string{"setup", "example.com"}, "DATABASE_URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CLOUDFLARE_API_TOKEN", "")
			var buf bytes.Buffer
			err := cfCommand(t.Context(), tc.args, emptyEnv, &buf)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("cfCommand(%v) err = %v, want substring %q", tc.args, err, tc.want)
			}
		})
	}
}
