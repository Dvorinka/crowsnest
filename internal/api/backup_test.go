//go:build backup

package api

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestBackupRestore(t *testing.T) {
	source := testdb.New(t)
	target := testdb.Empty(t)
	original := store.New(source)
	ctx := t.Context()
	dataDir := t.TempDir()
	app := testServer{t: t, engine: New(Deps{DB: source, Store: original, DataDir: dataDir})}
	cookies := setupOwner(t, app)
	domain, err := original.CreateDomain(ctx, "example.com", "example.com", "example.com", "verification-token", []string{"production"})
	if err != nil {
		t.Fatal(err)
	}
	monitor, err := original.CreateMonitor(ctx, store.Monitor{
		Name: "Homepage", Type: "http", Target: "https://example.com", DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := original.InsertSnapshot(ctx, domain.ID, "seo", "confirmed", []byte(`{"title":"Homepage"}`), "test-hash", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := original.InsertCheckResult(ctx, store.CheckResult{MonitorID: monitor.ID, Status: "up"}); err != nil {
		t.Fatal(err)
	}
	queue := jobs.NewQueue(source)
	if err := queue.Enqueue(ctx, "monitor.check", map[string]string{"monitor_id": monitor.ID}, time.Now(), 3); err != nil {
		t.Fatal(err)
	}
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	shot, err := original.InsertScreenshot(ctx, domain.ID, "https://example.com", imageBytes.Bytes(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dataDir, "favicons"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "favicons", "example.com.png"), imageBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	backup := t.TempDir()
	dumpFile := filepath.Join(backup, "crowsnest.dump")
	dataFile := filepath.Join(backup, "data.tar")
	runPGUtility(t, source, "pg_dump", "", dumpFile, "--no-password", "--format=custom", "--no-owner", "--no-privileges")
	runPGUtility(t, target, "pg_restore", dumpFile, "",
		"--no-password", "--dbname", target.Config().ConnConfig.Database, "--single-transaction", "--no-owner", "--no-privileges")
	runCommand(t, exec.CommandContext(ctx, "tar", "-C", dataDir, "-cf", dataFile, "."))
	restoredData := t.TempDir()
	runCommand(t, exec.CommandContext(ctx, "tar", "-C", restoredData, "-xf", dataFile))

	recovered := store.New(target)
	restarted := testServer{t: t, engine: New(Deps{DB: target, Store: recovered, DataDir: restoredData})}
	expect := func(path string) {
		t.Helper()
		w, _ := restarted.do(http.MethodGet, path, "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("%s after restore: %d %s", path, w.Code, w.Body)
		}
	}
	expect("/readyz")
	expect("/api/v1/me")
	w, _ := restarted.do(http.MethodPost, "/api/v1/auth/login",
		`{"email":"owner@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("owner login after restore: %d %s", w.Code, w.Body)
	}
	expect("/api/v1/domains/example.com")
	expect("/api/v1/monitors/" + monitor.ID)
	for _, path := range []string{
		"/api/v1/domains/example.com/favicon",
		"/api/v1/domains/example.com/screenshots/" + shot.ID,
	} {
		w, _ := restarted.do(http.MethodGet, path, "", nil, cookies)
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), imageBytes.Bytes()) {
			t.Fatalf("%s after restore: status %d, bytes %d", path, w.Code, w.Body.Len())
		}
	}
	restoredMonitor, err := recovered.MonitorByID(ctx, monitor.ID)
	if err != nil || restoredMonitor.DomainID == nil || *restoredMonitor.DomainID != domain.ID {
		t.Fatalf("restored monitor link: %+v, %v", restoredMonitor, err)
	}
	snapshot, err := recovered.LatestSnapshotState(ctx, domain.ID, "seo", "confirmed")
	if err != nil || snapshot.Hash != "test-hash" || !bytes.Contains(snapshot.Data, []byte("Homepage")) {
		t.Fatalf("restored domain snapshot: %+v, %v", snapshot, err)
	}
	results, err := recovered.RecentCheckResults(ctx, monitor.ID, 10)
	if err != nil || len(results) != 1 || results[0].Status != "up" {
		t.Fatalf("restored check history: %+v, %v", results, err)
	}
	job, err := jobs.NewQueue(target).Claim(ctx, "restore-test")
	if err != nil || job.Kind != "monitor.check" || !bytes.Contains(job.Payload, []byte(monitor.ID)) {
		t.Fatalf("restored check job: %+v, %v", job, err)
	}
}

func runPGUtility(t *testing.T, pool *pgxpool.Pool, name, inputPath, outputPath string, args ...string) {
	t.Helper()
	cfg := pool.Config().ConnConfig
	if cfg.TLSConfig != nil {
		t.Fatal("the backup test requires a local scratch PostgreSQL instance with sslmode=disable")
	}
	var version int
	if err := pool.QueryRow(t.Context(), "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil {
		t.Fatal(err)
	}
	env := []string{"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGSSLMODE"}
	dockerArgs := []string{"run", "--rm", "-i", "--network", "host", "--user", strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())}
	for _, name := range env {
		dockerArgs = append(dockerArgs, "--env", name)
	}
	dockerArgs = append(dockerArgs, "postgres:"+strconv.Itoa(version/10000)+"-alpine", name)
	dockerArgs = append(dockerArgs, args...)
	cmd := exec.CommandContext(t.Context(), "docker", dockerArgs...)
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "PG") {
			cmd.Env = append(cmd.Env, value)
		}
	}
	cmd.Env = append(cmd.Env, "PGHOST="+cfg.Host, "PGPORT="+strconv.Itoa(int(cfg.Port)), "PGDATABASE="+cfg.Database,
		"PGUSER="+cfg.User, "PGPASSWORD="+cfg.Password, "PGSSLMODE=disable")
	if inputPath != "" {
		in, err := os.Open(inputPath)
		if err != nil {
			t.Fatalf("%s open input: %v", name, err)
		}
		defer in.Close()
		cmd.Stdin = in
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s failed: %v\n%s", name, err, stderr.String())
	}
	if outputPath != "" {
		if err := os.WriteFile(outputPath, stdout.Bytes(), 0600); err != nil {
			t.Fatalf("%s write output: %v", name, err)
		}
	}
}
func runCommand(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s failed: %v\n%s", filepath.Base(cmd.Path), err, out)
	}
}
