package syslog

import (
	"strings"
	"testing"
	"time"
)

var fuzzSyslogFallback = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func FuzzParseMessage(f *testing.F) {
	seeds := []string{
		`<131>1 2026-12-25T10:01:02Z app-2 api 1234 ID47 [meta env="prod"] database deadline exceeded`,
		`<132>Dec 25 10:02:03 db-1 postgres[42]: slow query 1500ms`,
		`<134>1 2026-12-25T10:05:00Z node-1 nginx - - - GET / 200`,
		`<0>1 2026-12-25T10:05:00Z - - - - -`,
		`<191>1 not-a-time host app proc msgid [sd] ünïcødé ✓ 日本語`,
		`<200>1 2026-12-25T10:05:00Z host app proc msgid msg`,
		`<>`,
		`<abc>hello`,
		`plain line without priority`,
		"<13>msg with \x00 nul and \xff bytes",
		"",
		strings.Repeat("a", 70000),
		`<131>1 2026-12-25T10:01:02Z ` + strings.Repeat("h", 300) + ` app 1 ID [sd] msg`,
		"<131>1 2026-12-25T10:01:02Z host app 1 ID [" + strings.Repeat("x", 1000),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 1<<16 {
			return
		}
		rec := ParseMessage(line, "proj_fuzz", "ws_fuzz", "10.0.0.5", fuzzSyslogFallback)
		if rec.ProjectID != "proj_fuzz" || rec.WorkspaceID != "ws_fuzz" {
			t.Fatalf("scope lost: %+v", rec)
		}
	})
}

func FuzzParseAllowlist(f *testing.F) {
	seeds := []string{
		"127.0.0.1/32, ::1/128, 10.0.0.0/8",
		"192.168.0.0/16",
		"not-a-prefix",
		"127.0.0.1/33, 10.0.0.1, , ::/129",
		"0.0.0.0/0",
		"",
		"\x00/0",
		strings.Repeat("10.0.0.0/8,", 200),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, items string) {
		if len(items) > 1<<12 {
			return
		}
		_, _ = ParseAllowlist(strings.Split(items, ","))
	})
}
