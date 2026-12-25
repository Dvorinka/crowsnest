package syslog

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func TestParseRFC5424AndRFC3164(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	r5424 := ParseMessage(`<131>1 2026-12-25T10:01:02Z app-2 api 1234 ID47 [meta env="prod"] database deadline exceeded`, "proj_a", "ws_a", "10.0.0.5", now)
	if r5424.SeverityText != "ERROR" || r5424.ServiceName != "api" || r5424.ResourceAttributes["host.name"] != "app-2" || r5424.Body != "database deadline exceeded" {
		t.Fatalf("rfc5424 = %+v", r5424)
	}
	r3164 := ParseMessage(`<132>Dec 25 10:02:03 db-1 postgres[42]: slow query 1500ms`, "proj_a", "ws_a", "10.0.0.6", now)
	if r3164.SeverityText != "WARN" || r3164.ServiceName != "postgres" || r3164.ResourceAttributes["host.name"] != "db-1" || r3164.Body != "slow query 1500ms" {
		t.Fatalf("rfc3164 = %+v", r3164)
	}
}

func TestSyslogAllowlistAndUDPAndTCPFraming(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Fail-closed: refuse to start without allowlist.
	if _, err := Start(ctx, Config{UDPAddr: "127.0.0.1:0"}); err == nil {
		t.Fatal("expected error without allowlist")
	}

	got := make(chan telemetry.LogRecord, 10)
	srv, err := Start(ctx, Config{
		UDPAddr: "127.0.0.1:0", TCPAddr: "127.0.0.1:0",
		Allowlist: []string{"127.0.0.1/32"},
		ProjectID: "proj_sys",
		Sink: func(_ context.Context, r telemetry.LogRecord) error {
			got <- r
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// UDP message.
	uc, err := net.Dial("udp", srv.AddrUDP())
	if err != nil {
		t.Fatal(err)
	}
	defer uc.Close()
	_, _ = uc.Write([]byte(`<134>1 2026-12-25T10:05:00Z node-1 nginx - - - GET / 200`))

	// TCP newline + RFC 6587 octet-counting frames.
	tc, err := net.Dial("tcp", srv.AddrTCP())
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	_, _ = tc.Write([]byte("<131>1 2026-12-25T10:05:01Z node-2 api - - - boom newline\n"))
	oct := "<132>1 2026-12-25T10:05:02Z node-3 worker - - - retry octet"
	_, _ = fmt.Fprintf(tc, "%d %s", len(oct), oct)

	seen := map[string]bool{}
	deadline := time.After(3 * time.Second)
	for len(seen) < 3 {
		select {
		case r := <-got:
			seen[r.Body] = true
			if r.ProjectID != "proj_sys" {
				t.Fatalf("unexpected project: %+v", r)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for syslog messages; seen=%v", seen)
		}
	}
	// Non-allowlisted address rejected.
	if srv.allowed(&net.TCPAddr{IP: net.ParseIP("198.51.100.42"), Port: 1234}) {
		t.Fatal("non-allowlisted IP allowed")
	}
}
