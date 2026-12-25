package spool

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const helperDirEnv = "CROWSNEST_SPOOL_HELPER_DIR"

func TestSpoolAppendDrainAndBackpressure(t *testing.T) {
	dir := t.TempDir()
	sp, err := openWithRotate(dir, 500, 80)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()

	for i := 0; i < 6; i++ {
		if _, err := sp.Append("events", []byte(fmt.Sprintf(`{"n":%d}`, i))); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if st := sp.Stats(); st.Accepted != 6 || st.Segments < 2 {
		t.Fatalf("stats after appends = %+v", st)
	}
	// Trigger ErrFull.
	if _, err := sp.Append("events", make([]byte, 600)); !errors.Is(err, ErrFull) {
		t.Fatalf("expected ErrFull, got %v", err)
	}
	if st := sp.Stats(); st.Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", st.Dropped)
	}

	var got []string
	n, err := sp.Drain(t.Context(), func(r Record) error {
		got = append(got, r.Stream+":"+string(r.Payload))
		return nil
	})
	if err != nil || n != 6 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	for i := 0; i < 6; i++ {
		want := fmt.Sprintf(`events:{"n":%d}`, i)
		if got[i] != want {
			t.Fatalf("record %d = %q, want %q", i, got[i], want)
		}
	}
	if st := sp.Stats(); st.PendingBytes != 0 || st.Segments != 1 {
		t.Fatalf("stats after drain = %+v", st)
	}
}

func TestSpoolRepairsTornTrailingFrame(t *testing.T) {
	dir := t.TempDir()
	sp, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Append("logs", []byte("good-1")); err != nil {
		t.Fatal(err)
	}
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}

	segPath := filepath.Join(dir, "seg-000001.log")
	f, err := os.OpenFile(segPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate half-written frame at crash.
	if _, err := f.Write([]byte("CNSP\x00\x00\x00\x10bad")); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	sp2, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp2.Close()
	if _, err := sp2.Append("logs", []byte("good-2")); err != nil {
		t.Fatal(err)
	}
	var got []string
	_, err = sp2.Drain(context.Background(), func(r Record) error {
		got = append(got, string(r.Payload))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "good-1" || got[1] != "good-2" {
		t.Fatalf("recovered = %v, want [good-1 good-2]", got)
	}
}

func TestSpoolHelperWriter(t *testing.T) {
	dir := os.Getenv(helperDirEnv)
	if dir == "" {
		return
	}
	sp, err := Open(dir, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if _, err := sp.Append("crash", []byte(fmt.Sprintf("batch-%d", i))); err != nil {
			t.Fatal(err)
		}
		fmt.Printf("ACK:%d\n", i)
	}
}

func TestSpoolCrashRecoverySIGKILL(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSpoolHelperWriter$")
	cmd.Env = append(os.Environ(), helperDirEnv+"="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	lastAck := -1
	for scanner.Scan() {
		line := scanner.Text()
		if raw, ok := strings.CutPrefix(line, "ACK:"); ok {
			n, err := strconv.Atoi(raw)
			if err == nil {
				lastAck = n
			}
			if lastAck >= 25 {
				break
			}
		}
	}
	if lastAck < 25 {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("helper exited early at lastAck=%d", lastAck)
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	sp, err := Open(dir, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	seen := map[string]bool{}
	_, err = sp.Drain(context.Background(), func(r Record) error {
		seen[string(r.Payload)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= lastAck; i++ {
		key := fmt.Sprintf("batch-%d", i)
		if !seen[key] {
			t.Fatalf("acknowledged record %s lost after SIGKILL (lastAck=%d, recovered=%d)", key, lastAck, len(seen))
		}
	}
}

func TestSpoolGroupCommitConcurrentDurability(t *testing.T) {
	dir := t.TempDir()
	sp, err := openWithRotate(dir, 16<<20, 4096)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 16
	const perWorker = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := sp.Append("batch", []byte(fmt.Sprintf("w%d-i%d", id, i))); err != nil {
					errs <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent append failed: %v", err)
	}
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}

	sp2, err := openWithRotate(dir, 16<<20, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer sp2.Close()
	seen := make(map[string]bool, workers*perWorker)
	n, err := sp2.DrainBatch(context.Background(), workers*perWorker+10, func(recs []Record) error {
		for _, r := range recs {
			seen[string(r.Payload)] = true
		}
		return nil
	})
	if err != nil || n != workers*perWorker {
		t.Fatalf("recovered n=%d err=%v, want %d", n, err, workers*perWorker)
	}
	for w := 0; w < workers; w++ {
		for i := 0; i < perWorker; i++ {
			k := fmt.Sprintf("w%d-i%d", w, i)
			if !seen[k] {
				t.Fatalf("missing record %s after reopen", k)
			}
		}
	}
}
