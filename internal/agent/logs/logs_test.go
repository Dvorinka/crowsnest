package logs

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileTailRotationTruncateMultilineAndRestart(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "app.log")
	statePath := filepath.Join(dir, "state.json")

	if err := os.WriteFile(logPath, []byte("ERROR start failure\n  at stack.go:10\nINFO recovered\npartial"), 0o600); err != nil {
		t.Fatal(err)
	}
	t1 := New(Config{FileGlobs: []string{filepath.Join(dir, "*.log")}, StatePath: statePath})
	entries := t1.Poll(context.Background())
	if len(entries) != 2 {
		t.Fatalf("first poll = %d entries: %+v", len(entries), entries)
	}
	if !strings.Contains(entries[0].Body, "at stack.go:10") || entries[0].Severity != "ERROR" {
		t.Fatalf("multiline entry = %+v", entries[0])
	}

	// Restart tailer from checkpoint: partial line finishes, zero duplicates.
	t2 := New(Config{FileGlobs: []string{filepath.Join(dir, "*.log")}, StatePath: statePath})
	if got := t2.Poll(context.Background()); len(got) != 0 {
		t.Fatalf("restart idle poll duplicated lines: %+v", got)
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(" done\n")
	_ = f.Close()
	got := t2.Poll(context.Background())
	if len(got) != 1 || got[0].Body != "partial done" {
		t.Fatalf("completed line = %+v", got)
	}

	// Copytruncate: shorter file resets offset to 0.
	if err := os.WriteFile(logPath, []byte("WARN after truncate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = t2.Poll(context.Background())
	if len(got) != 1 || got[0].Body != "WARN after truncate" || got[0].Severity != "WARN" {
		t.Fatalf("copytruncate = %+v", got)
	}

	// Rename + create rotation (new inode).
	if err := os.Rename(logPath, logPath+".1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("INFO rotated file line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = t2.Poll(context.Background())
	if len(got) != 1 || got[0].Body != "INFO rotated file line" {
		t.Fatalf("rotation = %+v", got)
	}
}

func TestDockerUnixSocketMultiplexedLogs(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "abcdef1234567890", "Names": []string{"/web"}}})
	})
	mux.HandleFunc("/containers/abcdef1234567890/logs", func(w http.ResponseWriter, _ *http.Request) {
		line1 := []byte("2026-12-25T10:00:01.000000000Z INFO ready\n")
		line2 := []byte("2026-12-25T10:00:02.000000000Z ERROR boom\n")
		var buf bytes.Buffer
		writeFrame := func(stream byte, payload []byte) {
			var hdr [8]byte
			hdr[0] = stream
			binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
			buf.Write(hdr[:])
			buf.Write(payload)
		}
		writeFrame(1, line1)
		writeFrame(2, line2)
		_, _ = w.Write(buf.Bytes())
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	tailer := New(Config{DockerSocket: sock, DockerLogs: true, StatePath: filepath.Join(dir, "state.json")})
	entries := tailer.Poll(context.Background())
	if len(entries) != 2 || entries[0].Container != "web" || entries[1].Severity != "ERROR" || entries[1].Body != "ERROR boom" {
		t.Fatalf("docker entries = %+v", entries)
	}
	// Repeating poll with same boundary timestamp must not duplicate line 2.
	if dup := tailer.Poll(context.Background()); len(dup) > 1 {
		t.Fatalf("unexpected duplicate docker lines: %+v", dup)
	}
}
