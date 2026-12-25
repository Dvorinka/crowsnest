package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestConfigBlobURL(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL":       "postgres://user:pass@127.0.0.1:5432/db",
		"CROWSNEST_BLOB_URL": "  s3://access:secret@minio.example:9000/crowsnest?region=eu-west-1&path_style=1&insecure=1  ",
	}
	cfg, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.blobURL != "s3://access:secret@minio.example:9000/crowsnest?region=eu-west-1&path_style=1&insecure=1" {
		t.Fatalf("blobURL = %q", cfg.blobURL)
	}
	empty, err := loadConfig(func(k string) string {
		if k == "DATABASE_URL" {
			return env[k]
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if empty.blobURL != "" {
		t.Fatalf("empty env blobURL = %q", empty.blobURL)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBlobsCopyLocalDryRunIdempotenceAndStateResume(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	dst := t.TempDir()
	writeTestFile(t, filepath.Join(src, "replays", "proj", "sess", "a.json.gz"), "alpha")
	writeTestFile(t, filepath.Join(src, "replays", "proj", "sess", "b.json.gz"), "bravo")
	writeTestFile(t, filepath.Join(src, "other", "c.txt"), "charlie")

	// Dry run writes nothing to destination or source state.
	var out bytes.Buffer
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to", dst, "--dry-run"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "3 to copy") {
		t.Fatalf("dry run output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(src, blobCopyStateFile)); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote state: %v", err)
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatalf("dry run wrote destination entries: %v", entries)
	}

	// First real copy writes every file and the checkpoint.
	out.Reset()
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to", dst}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 3 files, skipped 0, total 3") {
		t.Fatalf("copy output = %q", out.String())
	}
	if got, err := os.ReadFile(filepath.Join(dst, "replays", "proj", "sess", "a.json.gz")); err != nil || string(got) != "alpha" {
		t.Fatalf("copied a.json.gz = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dst, blobCopyStateFile)); !os.IsNotExist(err) {
		t.Fatalf("checkpoint file was copied to destination: %v", err)
	}
	stateRaw, err := os.ReadFile(filepath.Join(src, blobCopyStateFile))
	if err != nil {
		t.Fatalf("missing state file: %v", err)
	}
	var state blobCopyState
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Completed) != 3 {
		t.Fatalf("state completed = %v", state.Completed)
	}

	// Re-running is idempotent.
	out.Reset()
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to", dst}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 0 files, skipped 3, total 3") {
		t.Fatalf("second copy output = %q", out.String())
	}

	// Prefix limits copying to matching keys.
	prefixed := t.TempDir()
	out.Reset()
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to=" + prefixed, "--prefix=replays/proj/sess/"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 2 files, skipped 0, total 2") {
		t.Fatalf("prefixed copy output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(prefixed, "other", "c.txt")); !os.IsNotExist(err) {
		t.Fatalf("prefix copied unrelated file: %v", err)
	}

	// Resuming from the checkpoint skips recorded keys even if not yet present
	// in the destination, and copies the rest.
	resumeSrc := t.TempDir()
	resumeDst := t.TempDir()
	writeTestFile(t, filepath.Join(resumeSrc, "replays", "proj", "sess", "a.json.gz"), "alpha")
	writeTestFile(t, filepath.Join(resumeSrc, "replays", "proj", "sess", "b.json.gz"), "bravo")
	writeTestFile(t, filepath.Join(resumeSrc, "other", "c.txt"), "charlie")
	resumeTo := "local://" + resumeDst
	resumeState := blobCopyState{
		Version: 1, DestinationHash: blobDestinationHash(resumeTo),
		Completed: []string{"replays/proj/sess/a.json.gz"},
	}
	stateBytes, err := json.Marshal(resumeState)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resumeSrc, blobCopyStateFile), stateBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := blobsCommand(ctx, []string{"copy", "--from", resumeSrc, "--to", resumeTo}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 2 files, skipped 1, total 3") {
		t.Fatalf("resume output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(resumeDst, "replays", "proj", "sess", "a.json.gz")); !os.IsNotExist(err) {
		t.Fatalf("resume re-copied checkpointed key: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resumeDst, "replays", "proj", "sess", "b.json.gz")); err != nil {
		t.Fatalf("resume did not copy remaining key: %v", err)
	}
}

type copyFakeS3 struct {
	mu        sync.Mutex
	objects   map[string][]byte
	failPutAt int
	putCalls  int
}

type copyListResp struct {
	XMLName  xml.Name `xml:"ListBucketResult"`
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	IsTruncated bool `xml:"IsTruncated"`
}

func (f *copyFakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" || r.Header.Get("X-Amz-Date") == "" {
		http.Error(w, "missing auth", http.StatusForbidden)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/bucket/")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			keys := []string{}
			for k := range f.objects {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			var resp copyListResp
			for _, k := range keys {
				resp.Contents = append(resp.Contents, struct {
					Key string `xml:"Key"`
				}{Key: k})
			}
			w.Header().Set("Content-Type", "application/xml")
			_ = xml.NewEncoder(w).Encode(resp)
			return
		}
		val, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(val)
	case http.MethodPut:
		f.putCalls++
		if f.failPutAt > 0 && f.putCalls == f.failPutAt {
			http.Error(w, "fail bucket secret", http.StatusInternalServerError)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.objects[key] = body
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func TestBlobsCopyToS3AndFailureRedaction(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "replays", "proj", "sess", "a.json.gz"), "alpha")
	writeTestFile(t, filepath.Join(src, "replays", "proj", "sess", "b.json.gz"), "bravo")
	writeTestFile(t, filepath.Join(src, "other", "c.txt"), "charlie")
	fake := &copyFakeS3{objects: map[string][]byte{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	destURL := "s3://access-key:super-secret@" + host + "/bucket?region=eu-west-1&path_style=1&insecure=1"

	var out bytes.Buffer
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to", destURL, "--prefix", "replays/"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 2 files") {
		t.Fatalf("s3 copy output = %q", out.String())
	}
	fake.mu.Lock()
	if string(fake.objects["replays/proj/sess/a.json.gz"]) != "alpha" || string(fake.objects["replays/proj/sess/b.json.gz"]) != "bravo" {
		t.Fatalf("s3 objects = %#v", fake.objects)
	}
	fake.mu.Unlock()

	// Second copy skips existing remote keys.
	out.Reset()
	if err := blobsCommand(ctx, []string{"copy", "--from", src, "--to", destURL, "--prefix", "replays/"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "copied 0 files, skipped 2, total 2") {
		t.Fatalf("s3 second copy output = %q", out.String())
	}

	// A failed Put returns an error without credentials or bucket name.
	failSrc := t.TempDir()
	writeTestFile(t, filepath.Join(failSrc, "x.txt"), "x")
	fake.mu.Lock()
	fake.failPutAt = fake.putCalls + 1
	fake.mu.Unlock()
	err := blobsCommand(ctx, []string{"copy", "--from", failSrc, "--to", destURL}, io.Discard)
	if err == nil {
		t.Fatal("expected failed copy error")
	}
	for _, leak := range []string{"super-secret", "access-key", "bucket"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("copy error leaked %q: %q", leak, err.Error())
		}
	}
}

func TestBlobsCommandValidation(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"other"},
		{"copy"},
		{"copy", "--from", "dir"},
		{"copy", "--to", "dir"},
		{"copy", "--from", "dir", "--to", "dir", "--unknown"},
		{"copy", "--from", "dir", "--from", "dir2", "--to", "dir"},
		{"copy", "--from", "dir", "--to"},
	} {
		if err := blobsCommand(context.Background(), args, io.Discard); err == nil {
			t.Fatalf("arguments %#v unexpectedly succeeded", args)
		}
	}
	file := filepath.Join(t.TempDir(), "file")
	writeTestFile(t, file, "x")
	if err := blobsCommand(context.Background(), []string{"copy", "--from", file, "--to", t.TempDir()}, io.Discard); err == nil {
		t.Fatal("file source unexpectedly accepted")
	}
	if err := blobsCommand(context.Background(), []string{"copy", "--from", t.TempDir(), "--to", "s3://access:secret@host/"}, io.Discard); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("invalid s3 destination err = %v", err)
	}
}
