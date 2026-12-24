package metrics

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMetricsDurabilityHelperProcess is the child half of the SIGKILL test.
// It writes one acknowledged sample and kills itself without closing TSDB.
func TestMetricsDurabilityHelperProcess(t *testing.T) {
	if os.Getenv("CROWSNEST_KILL_HELPER") != "1" {
		return
	}
	dir := os.Getenv("CROWSNEST_KILL_DIR")
	tsMS, err := strconv.ParseInt(os.Getenv("CROWSNEST_KILL_TS"), 10, 64)
	if err != nil {
		os.Exit(2)
	}
	st, err := Open(Config{Dir: dir, MaxSeriesPerMetric: 100})
	if err != nil {
		os.Exit(3)
	}
	res, err := st.WriteSamples(context.Background(), "proj_kill", []Sample{{
		Labels:      []Label{{Name: "__name__", Value: "crowsnest_kill_probe"}, {Name: "job", Value: "durability"}},
		TimestampMS: tsMS,
		Value:       42,
	}}, nil)
	if err != nil || res.Accepted != 1 {
		os.Exit(4)
	}
	fmt.Println("ACK")
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	select {}
}

func TestAcknowledgedSampleSurvivesSIGKILL(t *testing.T) {
	dir := t.TempDir()
	ts := time.Now().UTC().Truncate(time.Second)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMetricsDurabilityHelperProcess$")
	cmd.Env = append(os.Environ(),
		"CROWSNEST_KILL_HELPER=1",
		"CROWSNEST_KILL_DIR="+dir,
		"CROWSNEST_KILL_TS="+strconv.FormatInt(ts.UnixMilli(), 10),
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	acked := false
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "ACK" {
			acked = true
			break
		}
	}
	if !acked {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("helper did not acknowledge the sample")
	}
	waitErr := cmd.Wait()
	if waitErr == nil {
		t.Fatal("helper exited without SIGKILL")
	}
	st, err := Open(Config{Dir: dir, MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatalf("reopen after SIGKILL: %v", err)
	}
	defer st.Close()
	payload, err := st.InstantQueryPayload(context.Background(), "proj_kill", "crowsnest_kill_probe", ts)
	if err != nil {
		t.Fatalf("query after SIGKILL: %v", err)
	}
	result, ok := payload.Result.([]map[string]any)
	if !ok || len(result) != 1 {
		t.Fatalf("result after SIGKILL = %#v", payload.Result)
	}
	pair, ok := result[0]["value"].([2]any)
	if !ok || fmt.Sprint(pair[1]) != "42" {
		t.Fatalf("value after SIGKILL = %#v, want 42", result[0]["value"])
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o600)
	}); err != nil {
		t.Fatalf("copy snapshot: %v", err)
	}
}

func TestTSDBRestoreFromSnapshot(t *testing.T) {
	st, _ := openTestStore(t, 100)
	ts := time.Now().UTC().Truncate(time.Second)
	if _, err := st.WriteSamples(context.Background(), "proj_snap", []Sample{{
		Labels:      []Label{{Name: "__name__", Value: "crowsnest_snapshot_probe"}, {Name: "job", Value: "snapshot"}},
		TimestampMS: ts.UnixMilli(),
		Value:       77,
	}}, nil); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snap")
	if err := st.Snapshot(snap); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	restoredDir := t.TempDir()
	copyTree(t, snap, restoredDir)
	restored, err := Open(Config{Dir: restoredDir, MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer restored.Close()
	payload, err := restored.InstantQueryPayload(context.Background(), "proj_snap", "crowsnest_snapshot_probe", ts)
	if err != nil {
		t.Fatalf("query restored snapshot: %v", err)
	}
	result, ok := payload.Result.([]map[string]any)
	if !ok || len(result) != 1 {
		t.Fatalf("restored result = %#v", payload.Result)
	}
	pair, ok := result[0]["value"].([2]any)
	if !ok || fmt.Sprint(pair[1]) != "77" {
		t.Fatalf("restored value = %#v, want 77", result[0]["value"])
	}
}
