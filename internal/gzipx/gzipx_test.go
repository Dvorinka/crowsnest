package gzipx

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

func gzipData(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadAllValidAndLimitBoundary(t *testing.T) {
	plain := []byte(strings.Repeat("crowsnest-gzip-pool-", 128))
	compressed := gzipData(t, plain)

	got, err := ReadAll(bytes.NewReader(compressed), int64(len(plain)))
	if err != nil {
		t.Fatalf("ReadAll valid: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("ReadAll output mismatch: got %d bytes, want %d", len(got), len(plain))
	}

	got, err = ReadAll(bytes.NewReader(compressed), int64(len(plain))-1)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit below output: err=%v, want ErrTooLarge", err)
	}
	if got != nil {
		t.Fatalf("oversized output returned %d bytes, want nil", len(got))
	}
}

func TestReadAllInvalidAndTruncated(t *testing.T) {
	if _, err := ReadAll(bytes.NewReader([]byte("not gzip at all")), 1<<20); err == nil || errors.Is(err, ErrTooLarge) {
		t.Fatalf("invalid header err=%v, want non-oversize error", err)
	}

	compressed := gzipData(t, []byte("payload that will be truncated"))
	if _, err := ReadAll(bytes.NewReader(compressed[:len(compressed)-4]), 1<<20); err == nil || errors.Is(err, ErrTooLarge) {
		t.Fatalf("truncated stream err=%v, want read error", err)
	}
	if _, err := ReadAll(bytes.NewReader(nil), 1<<20); err == nil {
		t.Fatal("empty input should fail")
	}
	if _, err := ReadAll(nil, 1<<20); err == nil {
		t.Fatal("nil input should fail")
	}
}

func TestReaderReuseResetAndClose(t *testing.T) {
	first := []byte("first body")
	second := []byte("second body with a longer payload")
	rd, err := NewReader(bytes.NewReader(gzipData(t, first)))
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	out, err := io.ReadAll(rd)
	if err != nil || !bytes.Equal(out, first) {
		t.Fatalf("first read out=%q err=%v", out, err)
	}
	if err := rd.Reset(bytes.NewReader(gzipData(t, second))); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	got, err := rd.ReadAll(int64(len(second)))
	if err != nil || !bytes.Equal(got, second) {
		t.Fatalf("second read got=%q err=%v", got, err)
	}
	if err := rd.Reset(bytes.NewReader([]byte("bad"))); err == nil {
		t.Fatal("Reset with invalid gzip should fail")
	}
	if err := rd.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// The same pool should keep serving valid requests after errors.
	for i := 0; i < 3; i++ {
		buf, err := ReadAll(bytes.NewReader(gzipData(t, second)), 1<<20)
		if err != nil || !bytes.Equal(buf, second) {
			t.Fatalf("reuse %d: out=%q err=%v", i, buf, err)
		}
	}
}

func TestEmptyGzipConstantIsValid(t *testing.T) {
	plain, err := ReadAll(bytes.NewReader(emptyGzip), 16)
	if err != nil || len(plain) != 0 {
		t.Fatalf("emptyGzip len=%d err=%v", len(plain), err)
	}
}

func TestPoolStaysBounded(t *testing.T) {
	compressed := gzipData(t, []byte("pooled"))
	const n = maxIdleReaders * 4
	readers := make([]*Reader, 0, n)
	for i := 0; i < n; i++ {
		rd, err := NewReader(bytes.NewReader(compressed))
		if err != nil {
			t.Fatal(err)
		}
		readers = append(readers, rd)
	}
	for _, rd := range readers {
		if err := rd.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := idleCount.Load(); got > maxIdleReaders {
		t.Fatalf("idle pool count = %d, want <= %d", got, maxIdleReaders)
	}
	// Drain pooled entries so the counter falls back within bounds.
	for i := 0; i < maxIdleReaders; i++ {
		rd, err := NewReader(bytes.NewReader(compressed))
		if err != nil {
			t.Fatal(err)
		}
		if err := rd.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := idleCount.Load(); got > maxIdleReaders {
		t.Fatalf("idle pool count after reuse = %d, want <= %d", got, maxIdleReaders)
	}
}

func TestConcurrentReadAll(t *testing.T) {
	plain := []byte("concurrent gzip payload")
	compressed := gzipData(t, plain)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				out, err := ReadAll(bytes.NewReader(compressed), int64(len(plain)))
				if err != nil || !bytes.Equal(out, plain) {
					t.Errorf("out=%q err=%v", out, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
