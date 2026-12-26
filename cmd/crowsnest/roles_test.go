package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func roleConfig(t *testing.T, roles []string, remote bool) config {
	t.Helper()
	cfg := config{
		roles:               map[string]bool{},
		metricsDir:          t.TempDir() + "/metrics",
		metricsRetention:    24 * time.Hour,
		metricsMaxBytes:     1 << 20,
		metricsMaxSeriesPer: 100,
		dataDir:             t.TempDir(),
		dnsResolver:         "1.1.1.1:53",
	}
	for _, r := range roles {
		cfg.roles[r] = true
	}
	if remote {
		cfg.metricsRemoteWriteURL = "http://127.0.0.1:1/write"
		cfg.metricsRemoteQueryURL = "http://127.0.0.1:1/query"
	}
	return cfg
}

func TestRoleCombinationStartupPlans(t *testing.T) {
	all := []string{"serve", "ingest", "worker"}
	cases := []struct {
		name           string
		command        string
		roles          []string
		remote         bool
		noWorker       bool
		open           bool
		remoteStore    bool
		loopsInServe   bool
		loopsInWorkers bool
		wantWarning    bool
		wantReason     string
	}{
		{name: "serve default local", command: "serve", roles: all, open: true, loopsInServe: true},
		{name: "serve no-worker local still owns loops", command: "serve", roles: all, noWorker: true, open: true, loopsInServe: true},
		{name: "serve only role local owns loops", command: "serve", roles: []string{"serve"}, open: true, loopsInServe: true},
		{name: "serve ingest only local refuses metrics", command: "serve", roles: []string{"ingest"}, wantWarning: true, wantReason: "503"},
		{name: "serve remote workers run loops", command: "serve", roles: all, remote: true, open: true, remoteStore: true, loopsInWorkers: true},
		{name: "serve no-worker remote warns where loops run", command: "serve", roles: all, remote: true, noWorker: true, open: true, remoteStore: true, wantWarning: true, wantReason: "worker"},
		{name: "serve remote without worker role runs loops", command: "serve", roles: []string{"serve"}, remote: true, open: true, remoteStore: true, loopsInServe: true},
		{name: "serve remote ingest only accepts remote metrics", command: "serve", roles: []string{"ingest"}, remote: true, open: true, remoteStore: true},
		{name: "ingest local refuses with reason", command: "ingest", roles: all, wantWarning: true, wantReason: "503"},
		{name: "ingest remote accepts remote metrics", command: "ingest", roles: all, remote: true, open: true, remoteStore: true},
		{name: "worker local explains serve owns loops", command: "worker", roles: all, wantWarning: true, wantReason: "serve"},
		{name: "worker remote runs loops", command: "worker", roles: all, remote: true, open: true, remoteStore: true, loopsInWorkers: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := roleConfig(t, tc.roles, tc.remote)
			p := planMetrics(cfg, tc.command, tc.noWorker)
			if p.open != tc.open || p.remote != tc.remoteStore || p.loopsInServe != tc.loopsInServe || p.loopsInWorkers != tc.loopsInWorkers {
				t.Fatalf("plan = %+v, want open=%v remote=%v serveLoops=%v workerLoops=%v", p, tc.open, tc.remoteStore, tc.loopsInServe, tc.loopsInWorkers)
			}
			if (p.warning != "") != tc.wantWarning {
				t.Fatalf("warning = %q, want warning=%v", p.warning, tc.wantWarning)
			}
			if tc.wantReason != "" && !strings.Contains(p.warning, tc.wantReason) {
				t.Fatalf("warning = %q, want reason containing %q", p.warning, tc.wantReason)
			}
			// Opening the embedded TSDB is exclusive to serve local mode.
			if p.open && !p.remote && tc.command != "serve" {
				t.Fatalf("non-serve command %q opened the local TSDB: %+v", tc.command, p)
			}
			// Never drop every loop without an explanation: either this process
			// starts loops or the startup warning names where they run.
			if tc.command == "serve" && slices.Contains(tc.roles, "serve") && !p.loopsInServe && !p.loopsInWorkers && p.warning == "" {
				t.Fatalf("plan %+v drops metrics loops silently", p)
			}
		})
	}
}

func TestOnlyServeOpensEmbeddedMetricsStore(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := roleConfig(t, []string{"serve", "ingest", "worker"}, false)
	p := planMetrics(cfg, "serve", true)
	ms, err := openMetricsStore(cfg, log, p)
	if err != nil || ms == nil || ms.IsRemote() {
		t.Fatalf("serve local open = %v, %v; want embedded store", ms, err)
	}
	_ = ms.Close()

	ingestPlan := planMetrics(cfg, "ingest", false)
	ms, err = openMetricsStore(cfg, log, ingestPlan)
	if err != nil || ms != nil {
		t.Fatalf("ingest local open = %v, %v; want no store", ms, err)
	}

	remoteCfg := roleConfig(t, []string{"ingest"}, true)
	p = planMetrics(remoteCfg, "ingest", false)
	ms, err = openMetricsStore(remoteCfg, log, p)
	if err != nil || ms == nil || !ms.IsRemote() {
		t.Fatalf("ingest remote open = %v, %v; want remote store", ms, err)
	}
	_ = ms.Close()
}

// Startup smoke for each selectable role in local (embedded TSDB) mode: serve
// opens the store and listens, --no-worker still starts loops, ingest refuses
// metrics without opening a TSDB, and worker runs without opening one.
// Startup smoke for each selectable role in local (embedded TSDB) mode: serve
// opens the store and listens, --no-worker still starts loops, ingest refuses
// metrics without opening a TSDB, and worker runs without opening one.
func TestRoleStartupSmoke(t *testing.T) {
	pool := testdb.New(t)
	baseURL, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	baseURL.Path = "/" + pool.Config().ConnConfig.Database
	testDatabaseURL := baseURL.String()
	for _, tc := range []struct {
		name        string
		args        []string
		wantMetrics bool
		http        bool
	}{
		{name: "serve", args: []string{"serve"}, wantMetrics: true, http: true},
		{name: "serve no-worker", args: []string{"serve", "--no-worker"}, wantMetrics: true, http: true},
		{name: "ingest", args: []string{"ingest"}, wantMetrics: false, http: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			metricsDir := dataDir + "/metrics"
			spoolDir := dataDir + "/spool"
			addr := "127.0.0.1:0"
			if tc.http {
				ln, err := net.Listen("tcp", addr)
				if err != nil {
					t.Fatal(err)
				}
				addr = ln.Addr().String()
				_ = ln.Close()
			}
			env := map[string]string{
				"DATABASE_URL":           testDatabaseURL,
				"CROWSNEST_ADDR":         addr,
				"CROWSNEST_PUBLIC_URL":   "http://127.0.0.1:8080",
				"CROWSNEST_SECRET_KEY":   strings.Repeat("s", 40),
				"CROWSNEST_ROLES":        "serve,ingest,worker",
				"CROWSNEST_DATA_DIR":     dataDir,
				"CROWSNEST_METRICS_DIR":  metricsDir,
				"CROWSNEST_SPOOL_DIR":    spoolDir,
				"CROWSNEST_DNS_RESOLVER": "1.1.1.1:53",
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- run(ctx, tc.args, func(k string) string { return env[k] }, io.Discard)
			}()
			deadline := time.Now().Add(30 * time.Second)
			for {
				conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
				if err == nil {
					_ = conn.Close()
					break
				}
				if time.Now().After(deadline) {
					cancel()
					t.Fatalf("server did not listen on %s: %v", addr, err)
				}
				select {
				case err := <-done:
					t.Fatalf("startup exited early: %v", err)
				case <-time.After(20 * time.Millisecond):
				}
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("startup exit: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("startup did not stop after cancel")
			}
			_, statErr := os.Stat(metricsDir)
			if tc.wantMetrics && statErr != nil {
				t.Fatalf("serve local did not open metrics dir: %v", statErr)
			}
			if !tc.wantMetrics && statErr == nil {
				t.Fatalf("non-owner role created local metrics dir %s", metricsDir)
			}
		})
	}
	t.Run("worker", func(t *testing.T) {
		cfg := roleConfig(t, []string{"serve", "ingest", "worker"}, false)
		plan := planMetrics(cfg, "worker", false)
		if plan.open || plan.warning == "" {
			t.Fatalf("worker local plan = %+v, want no local store and explanation", plan)
		}
		ctx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		running, total := startWorkers(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), pool, nil, nil, nil, nil, nil, nil, plan.loopsInWorkers, &wg)
		if running != 4 || total != 4 {
			t.Fatalf("worker startup running=%d total=%d, want 4/4", running, total)
		}
		cancel()
		wg.Wait()
		if _, statErr := os.Stat(cfg.metricsDir); statErr == nil {
			t.Fatalf("worker opened local metrics dir %s", cfg.metricsDir)
		}
	})
}

func TestParseAgentScrapeTargets(t *testing.T) {
	targets, err := parseAgentScrapeTargets("http://127.0.0.1:9100/metrics, https://node.example.test/metrics")
	if err != nil || len(targets) != 2 || targets[0] != "http://127.0.0.1:9100/metrics" {
		t.Fatalf("targets=%v err=%v", targets, err)
	}
	if _, err := parseAgentScrapeTargets("file:///etc/passwd"); err == nil {
		t.Fatal("non-http scrape target accepted")
	}
	if got, err := parseAgentScrapeTargets(""); err != nil || len(got) != 0 {
		t.Fatalf("empty targets = %v err=%v", got, err)
	}
}
