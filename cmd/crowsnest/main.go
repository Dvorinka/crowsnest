// Command crowsnest is the domain intelligence and uptime monitor.
//
//	crowsnest serve [--no-worker]    run the API, dashboard and worker loops
//	crowsnest worker                 run only scheduler and job workers
//	crowsnest migrate up|down|status manage the database schema
//	crowsnest apply [--dry-run] [--project ID] FILE reconcile YAML config as code
//	crowsnest import uptime-kuma --sqlite FILE [--dry-run] [--project ID]
//	crowsnest import beszel --sqlite FILE [--dry-run] [--project ID]
//	crowsnest blobs copy --from DIR --to URL [--prefix PREFIX] [--dry-run]
//	crowsnest config check           validate environment configuration
//
// Configuration comes from the environment; see .env.example.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/agent"
	"github.com/Dvorinka/crowsnest/internal/api"
	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/cli"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/ingest/syslog"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/work"
	"github.com/Dvorinka/crowsnest/migrations"
)

var version = "dev"

const usage = `usage:
  crowsnest serve [--no-worker]      run the API (and background workers, unless --no-worker)
  crowsnest ingest                   run only the durable spool ingest receiver
  crowsnest worker                   run only the background workers
  crowsnest probe                    run remote checks without a database (alias of agent --checks-only)
  crowsnest agent [--checks-only]    run the host agent, or only regional checks with --checks-only
  crowsnest migrate up|down|status   manage the database schema
  crowsnest apply [--dry-run] [--project ID] FILE reconcile YAML config as code
  crowsnest apply [--dry-run] [--project ID] --builtins apply embedded built-in dashboards
  crowsnest mark deploy --version V [--project ID] record a deploy change marker
  crowsnest import uptime-kuma --sqlite FILE [--dry-run] [--project ID]
  crowsnest import beszel --sqlite FILE [--dry-run] [--project ID]
  crowsnest cf zones                 list Cloudflare zones
  crowsnest cf records <zone>        list DNS records in a zone
  crowsnest cf sync <domain> [--dry-run]     sync a domain's detected DNS to Cloudflare
  crowsnest cf sync-all [--dry-run]          sync all domains' detected DNS to Cloudflare
  crowsnest cf setup <domain> [--dry-run]    ensure a Cloudflare zone exists, then sync DNS
  crowsnest blobs copy --from DIR --to URL [--prefix PREFIX] [--dry-run] copy local data into a blob store
  crowsnest config check             validate env config (no database needed)
  crowsnest version                  print the binary version`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runWithIO(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "crowsnest:", err)
		os.Exit(cli.ExitCode(err))
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) error {
	return runWithIO(ctx, args, getenv, os.Stdin, stdout, os.Stderr)
}

func runWithIO(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if err := cli.RejectTokenArgs(args); err != nil {
		return err
	}
	if args[0] == "version" || args[0] == "--version" || args[0] == "-V" {
		return versionCommand(args[1:], stdout)
	}
	if text, ok := localCommandHelp(args); ok {
		fmt.Fprintln(stdout, text)
		return nil
	}
	if isClientCLI(args) {
		return cli.Run(ctx, args, getenv, stdin, stdout, stderr)
	}
	switch args[0] {
	case "probe":
		if len(args) != 1 {
			return errors.New(usage)
		}
		return probeCommand(ctx, getenv, slog.Default())
	case "config":
		if len(args) == 2 && args[1] == "check" {
			return configCheck(getenv, stdout)
		}
		return fmt.Errorf("unknown config command %q\n%s", strings.Join(args[1:], " "), usage)
	case "cf":
		return cfCommand(ctx, args[1:], getenv, stdout)
	case "blobs":
		return blobsCommand(ctx, args[1:], stdout)
	case "agent":
		switch {
		case len(args) == 1:
			return agentCommand(ctx, getenv, slog.Default())
		case len(args) == 2 && args[1] == "--checks-only":
			return probeCommand(ctx, getenv, slog.Default())
		default:
			return errors.New(usage)
		}
	}
	switch args[0] {
	case "serve", "ingest", "worker", "migrate", "apply", "mark", "import":
	default:
		return &cli.ExitError{Code: 2, Err: fmt.Errorf("unknown command %q; run `crowsnest help` for the command list", args[0])}
	}

	cfg, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.logLevel}))
	poolCfg, err := pgxpool.ParseConfig(cfg.databaseURL)
	if err != nil {
		return fmt.Errorf("database config: %w", err)
	}
	if !strings.Contains(cfg.databaseURL, "pool_max_conns=") {
		poolCfg.MaxConns = 25
	}
	if !strings.Contains(cfg.databaseURL, "pool_min_conns=") {
		poolCfg.MinConns = 2
	}
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	err = pool.Ping(pingCtx)
	pingCancel()
	if err != nil {
		return fmt.Errorf("database ping: %w", err)
	}
	rt, err := loadRuntimeSettings(ctx, pool, &cfg, getenv)
	if err != nil {
		return err
	}
	log = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.logLevel}))
	if res, syncErr := rt.Sync(ctx, false); syncErr != nil {
		log.Warn("managed env sync failed at startup", "error", syncErr)
	} else if res.EnvSync.Status == "error" {
		log.Warn("managed env file sync failed at startup", "path", res.EnvSync.Path, "error", res.EnvSync.LastError)
	}

	switch args[0] {
	case "serve":
		noWorker := false
		for _, arg := range args[1:] {
			if arg != "--no-worker" {
				return fmt.Errorf("unknown serve argument %q\n%s", arg, usage)
			}
			noWorker = true
		}
		if err := validateServeConfig(cfg); err != nil {
			return err
		}
		return serve(ctx, cfg, log, pool, noWorker, rt)
	case "ingest":
		if len(args) != 1 {
			return fmt.Errorf("unknown ingest argument %q\n%s", strings.Join(args[1:], " "), usage)
		}
		return serveIngestOnly(ctx, cfg, log, pool, rt)
	case "worker":
		if len(args) != 1 {
			return fmt.Errorf("unknown worker argument %q\n%s", strings.Join(args[1:], " "), usage)
		}
		return worker(ctx, cfg, log, pool)
	case "migrate":
		return migrate(ctx, args[1:], pool, cfg, stdout)
	case "apply":
		return applyConfig(ctx, args[1:], pool, getenv, rt, stdout)
	case "mark":
		return markCommand(ctx, args[1:], pool, stdout)
	case "import":
		return importCommand(ctx, args[1:], pool, stdout)
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func isClientCLI(args []string) bool { return cli.IsClientCommand(args) }

func versionCommand(args []string, stdout io.Writer) error {
	jsonOut := false
	for _, a := range args {
		switch strings.TrimSpace(a) {
		case "--json":
			jsonOut = true
		case "-h", "--help":
			fmt.Fprintln(stdout, "Usage: crowsnest version [--json] | crowsnest --version")
			return nil
		default:
			return &cli.ExitError{Code: 2, Err: fmt.Errorf("unknown version argument %q; usage: crowsnest version [--json] | crowsnest --version", a)}
		}
	}
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		return enc.Encode(map[string]string{"name": "crowsnest", "version": version})
	}
	_, err := fmt.Fprintf(stdout, "crowsnest %s\n", version)
	return err
}

var localHelp = map[string]string{
	"serve":   "Usage: crowsnest serve [--no-worker]\n\nRun the API, UI, ingest and background workers. Without DATABASE_URL/cache it will not start; postgres must be reachable.\nRun `crowsnest doctor` to check the server connection and auth.",
	"ingest":  "Usage: crowsnest ingest\n\nRun only the durable ingest receiver (spool + syslog/Sentry/StatsD endpoints) without the API or worker loops.",
	"worker":  "Usage: crowsnest worker\n\nRun only the scheduled jobs, checks and alert workers without the HTTP listener.",
	"probe":   "Usage: crowsnest probe\n\nRun regional checks without a database (alias of agent --checks-only). Configure CROWSNEST_PROBE_TOKEN, CROWSNEST_PROBE_SERVER and CROWSNEST_PROBE_REGION.",
	"agent":   "Usage: crowsnest agent [--checks-only]\n\nRun the host agent (host metrics, containers, scrape targets), or only regional checks with --checks-only. Config: CROWSNEST_SERVER, CROWSNEST_AGENT_TOKEN, CROWSNEST_AGENT_NAME, CROWSNEST_AGENT_REGION.",
	"migrate": "Usage: crowsnest migrate up|down|status\n\nApply or inspect Postgres migrations and optional ClickHouse telemetry migrations. Requires DATABASE_URL.",
	"apply":   "Usage: crowsnest apply [--dry-run] [--project ID] FILE | --builtins\n\nReconcile YAML configuration as code, or apply the embedded built-in dashboards.",
	"mark":    "Usage: crowsnest mark deploy --version V [--env E] [--project ID]\n\nRecord a deploy, config or operational change marker.",
	"import":  "Usage: crowsnest import uptime-kuma|beszel --sqlite FILE [--dry-run] [--project ID]\n\nImport data from a local SQLite snapshot.",
	"cf":      "Usage: crowsnest cf zones | records <zone> | sync <domain> | sync-all | setup <domain> [--dry-run]\n\nList or publish Cloudflare DNS records. Requires CLOUDFLARE_API_TOKEN with DNS:Edit.",
	"blobs":   "Usage: crowsnest blobs copy --from DIR --to URL [--prefix PREFIX] [--dry-run]\n\nCopy local files into a blob store (local://, file://, s3://).",
	"config":  "Usage: crowsnest config check\n\nValidate environment configuration without contacting the database.",
	"version": "Usage: crowsnest version [--json] | crowsnest --version",
}

func localCommandHelp(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	if args[0] == "help" && len(args) >= 2 {
		if text, ok := localHelp[args[1]]; ok {
			return text, true
		}
		return "", false
	}
	text, known := localHelp[args[0]]
	if !known {
		return "", false
	}
	for _, arg := range args[1:] {
		if arg == "-h" || arg == "--help" || arg == "help" {
			return text, true
		}
	}
	return "", false
}

func migrate(ctx context.Context, args []string, pool *pgxpool.Pool, cfg config, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	p, err := migrations.Provider(pool)
	if err != nil {
		return err
	}
	defer p.Close()
	var tel *telemetry.Service
	var telErr error
	if strings.TrimSpace(cfg.clickhouseURL) != "" {
		if args[0] != "down" {
			tel, telErr = telemetry.Open(ctx, telemetry.Config{URL: cfg.clickhouseURL, ReadURL: cfg.clickhouseReadURL})
			if tel != nil {
				defer tel.Close()
			}
		}
	}
	switch args[0] {
	case "up":
		res, err := p.Up(ctx)
		for _, r := range res {
			fmt.Fprintf(stdout, "applied %s (%s)\n", r.Source.Path, r.Duration.Round(time.Millisecond))
		}
		if err == nil && len(res) == 0 {
			fmt.Fprintln(stdout, "already up to date")
		}
		if err != nil {
			return err
		}
		if telErr != nil {
			return telErr
		}
		if tel != nil {
			applied, cerr := tel.Migrate(ctx)
			if cerr != nil {
				return cerr
			}
			if applied == 0 {
				fmt.Fprintln(stdout, "clickhouse already up to date")
			} else {
				fmt.Fprintf(stdout, "applied %d clickhouse migrations\n", applied)
			}
		}
		return nil
	case "down":
		r, err := p.Down(ctx)
		if r != nil {
			fmt.Fprintf(stdout, "rolled back %s\n", r.Source.Path)
		}
		return err
	case "status":
		all, err := p.Status(ctx)
		for _, s := range all {
			fmt.Fprintf(stdout, "%-8s %s\n", s.State, s.Source.Path)
		}
		if err != nil {
			return err
		}
		if telErr != nil {
			return telErr
		}
		if tel != nil {
			applied, cerr := tel.AppliedMigrations(ctx)
			if cerr != nil {
				return cerr
			}
			appliedSet := map[string]bool{}
			for _, v := range applied {
				appliedSet[v] = true
				fmt.Fprintf(stdout, "%-8s clickhouse:%s\n", "applied", v)
			}
			if len(applied) < telemetry.MigrationCount() {
				fmt.Fprintf(stdout, "%-8s clickhouse (run migrate up)\n", "pending")
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown migrate command %q\n%s", args[0], usage)
	}
}

// probeCommand runs regional checks through the existing probe API assignment
// and quorum code. `crowsnest probe` and `crowsnest agent --checks-only` share
// this path and configuration.
func probeCommand(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	private := strings.TrimSpace(getenv("CROWSNEST_ALLOW_PRIVATE_TARGETS"))
	allowPrivate := false
	if private != "" {
		var err error
		allowPrivate, err = strconv.ParseBool(private)
		if err != nil {
			return errors.New("CROWSNEST_ALLOW_PRIVATE_TARGETS must be a boolean")
		}
	}
	region := strings.TrimSpace(getenv("CROWSNEST_PROBE_REGION"))
	name := strings.TrimSpace(getenv("CROWSNEST_PROBE_NAME"))
	if name == "" {
		name = region
	}
	return probe.Run(ctx, probe.Config{
		Server: strings.TrimSpace(getenv("CROWSNEST_PROBE_SERVER")),
		Token:  strings.TrimSpace(getenv("CROWSNEST_PROBE_TOKEN")),
		Name:   name, Region: region, AllowPrivate: allowPrivate,
		DNSResolver: strings.TrimSpace(getenv("CROWSNEST_DNS_RESOLVER")),
	}, log)
}

func agentCommand(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	server := strings.TrimSpace(getenv("CROWSNEST_SERVER"))
	token := strings.TrimSpace(getenv("CROWSNEST_AGENT_TOKEN"))
	name := strings.TrimSpace(getenv("CROWSNEST_AGENT_NAME"))
	region := strings.TrimSpace(getenv("CROWSNEST_AGENT_REGION"))
	if name == "" {
		name = region
	}
	if name == "" {
		name = "agent"
	}
	if token == "" {
		return errors.New("CROWSNEST_AGENT_TOKEN is required")
	}
	private := strings.TrimSpace(getenv("CROWSNEST_ALLOW_PRIVATE_TARGETS"))
	allowPrivate := false
	if private != "" {
		var err error
		allowPrivate, err = strconv.ParseBool(private)
		if err != nil {
			return errors.New("CROWSNEST_ALLOW_PRIVATE_TARGETS must be a boolean")
		}
	}
	interval := 10 * time.Second
	if raw := strings.TrimSpace(getenv("CROWSNEST_AGENT_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return errors.New("CROWSNEST_AGENT_INTERVAL must be a positive duration")
		}
		interval = d
	}
	checksOnly := strings.TrimSpace(getenv("CROWSNEST_AGENT_CHECKS_ONLY"))
	checksOnlyBool := false
	if checksOnly != "" {
		var err error
		checksOnlyBool, err = strconv.ParseBool(checksOnly)
		if err != nil {
			return errors.New("CROWSNEST_AGENT_CHECKS_ONLY must be a boolean")
		}
	}
	scrapeTargets, err := parseAgentScrapeTargets(getenv("CROWSNEST_AGENT_SCRAPE_TARGETS"))
	if err != nil {
		return err
	}
	var logFiles []string
	for _, part := range strings.Split(getenv("CROWSNEST_AGENT_LOG_FILES"), ",") {
		if p := strings.TrimSpace(part); p != "" {
			logFiles = append(logFiles, p)
		}
	}
	logDocker, _ := strconv.ParseBool(strings.TrimSpace(getenv("CROWSNEST_AGENT_LOG_DOCKER")))
	logJournald, _ := strconv.ParseBool(strings.TrimSpace(getenv("CROWSNEST_AGENT_LOG_JOURNALD")))
	return agent.Run(ctx, agent.Config{
		Server:        server,
		Token:         token,
		Name:          name,
		Region:        region,
		Interval:      interval,
		ChecksOnly:    checksOnlyBool,
		AllowPrivate:  allowPrivate,
		DNSResolver:   strings.TrimSpace(getenv("CROWSNEST_DNS_RESOLVER")),
		DockerSocket:  strings.TrimSpace(getenv("CROWSNEST_DOCKER_SOCKET")),
		StatsDAddr:    strings.TrimSpace(getenv("CROWSNEST_STATSD_ADDR")),
		ScrapeTargets: scrapeTargets,
		LogFiles:      logFiles,
		LogStatePath:  strings.TrimSpace(getenv("CROWSNEST_AGENT_LOG_STATE")),
		LogDocker:     logDocker,
		LogJournald:   logJournald,
		BufferCap:     180,
	}, log)
}

func parseAgentScrapeTargets(raw string) ([]string, error) {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		u, err := url.Parse(part)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("CROWSNEST_AGENT_SCRAPE_TARGETS entry %q must be an http or https URL", part)
		}
		out = append(out, part)
		if len(out) > 32 {
			return nil, errors.New("CROWSNEST_AGENT_SCRAPE_TARGETS allows at most 32 targets")
		}
	}
	return out, nil
}

// openTelemetryStore chooses ClickHouse when CROWSNEST_CLICKHOUSE_URL is set
// and otherwise uses the PostgreSQL-first telemetry store on the Core pool.
func openTelemetryStore(ctx context.Context, cfg config, pool *pgxpool.Pool, log *slog.Logger) (telemetry.TelemetryStore, error) {
	if strings.TrimSpace(cfg.clickhouseURL) != "" {
		svc, err := telemetry.Open(ctx, telemetry.Config{URL: cfg.clickhouseURL, ReadURL: cfg.clickhouseReadURL})
		if err != nil {
			return nil, fmt.Errorf("telemetry: %w", err)
		}
		if svc != nil {
			if svc.Available(ctx) {
				log.Info("clickhouse telemetry plane available", "url", telemetry.TrimURL(cfg.clickhouseURL))
			} else {
				log.Warn("clickhouse telemetry plane unavailable; core continues", "url", telemetry.TrimURL(cfg.clickhouseURL), "error", svc.Err())
			}
		}
		return svc, nil
	}
	pg, err := telemetry.OpenPostgres(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("telemetry: %w", err)
	}
	if pg != nil {
		if pg.Available(ctx) {
			log.Info("postgres telemetry store available")
		} else {
			log.Warn("postgres telemetry store unavailable; core continues", "error", pg.Err())
		}
	}
	return pg, nil
}

// loadRuntimeSettings builds the runtime settings service, applies persisted
// overrides over ENV and defaults into cfg, and returns the service for the
// API process. Missing runtime_settings table is tolerated before migrations.
func loadRuntimeSettings(ctx context.Context, pool *pgxpool.Pool, cfg *config, getenv func(string) string) (*settings.Service, error) {
	rt := settings.New(settings.Config{Store: store.New(pool), SecretKey: cfg.secretKey, DataDir: cfg.dataDir, Env: getenv})
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.runtime_settings') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("runtime settings: %w", err)
	}
	if !exists {
		return rt, nil
	}
	if err := rt.Refresh(ctx); err != nil {
		return nil, fmt.Errorf("runtime settings: %w", err)
	}
	if err := applyRuntimeSettings(cfg, rt); err != nil {
		return nil, fmt.Errorf("runtime settings: %w", err)
	}
	return rt, nil
}

// applyRuntimeSettings resolves every registry setting through the service and
// writes the effective values into the process config.
func applyRuntimeSettings(cfg *config, rt *settings.Service) error {
	eff := map[string]string{}
	for _, def := range settings.Registry() {
		v := rt.Effective(def.Key)
		if err := settings.Validate(def, v); err != nil {
			return fmt.Errorf("%s: %w", def.Key, err)
		}
		eff[def.Key] = v
	}
	if err := settings.ValidateEffective(eff); err != nil {
		return err
	}
	cfg.publicURL = strings.TrimRight(strings.TrimSpace(eff["CROWSNEST_PUBLIC_URL"]), "/")
	cfg.blobURL = strings.TrimSpace(eff["CROWSNEST_BLOB_URL"])
	cfg.chromiumPath = strings.TrimSpace(eff["CROWSNEST_CHROMIUM_PATH"])
	cfg.dnsResolver = strings.TrimSpace(eff["CROWSNEST_DNS_RESOLVER"])
	cfg.allowPrivateTarget = rt.Bool("CROWSNEST_ALLOW_PRIVATE_TARGETS")
	cfg.smtpURL = strings.TrimSpace(eff["SMTP_URL"])
	cfg.inboxIMAPURL = strings.TrimSpace(eff["CROWSNEST_INBOX_IMAP_URL"])
	cfg.clickhouseURL = strings.TrimSpace(eff["CROWSNEST_CLICKHOUSE_URL"])
	cfg.clickhouseReadURL = strings.TrimSpace(eff["CROWSNEST_CLICKHOUSE_READ_URL"])
	cfg.syslogUDPAddr = strings.TrimSpace(eff["CROWSNEST_SYSLOG_UDP_ADDR"])
	cfg.syslogTCPAddr = strings.TrimSpace(eff["CROWSNEST_SYSLOG_TCP_ADDR"])
	cfg.syslogProject = strings.TrimSpace(eff["CROWSNEST_SYSLOG_PROJECT"])
	cfg.syslogTLSCert = strings.TrimSpace(eff["CROWSNEST_SYSLOG_TLS_CERT"])
	cfg.syslogTLSKey = strings.TrimSpace(eff["CROWSNEST_SYSLOG_TLS_KEY"])
	cfg.syslogTLSCA = strings.TrimSpace(eff["CROWSNEST_SYSLOG_TLS_CA"])
	cfg.mmdbASNPath = strings.TrimSpace(eff["CROWSNEST_MMDB_ASN"])
	cfg.mmdbCityPath = strings.TrimSpace(eff["CROWSNEST_MMDB_CITY"])
	cfg.oidcIssuer = strings.TrimSpace(eff["OIDC_ISSUER"])
	cfg.oidcClientID = strings.TrimSpace(eff["OIDC_CLIENT_ID"])
	cfg.oidcClientSecret = strings.TrimSpace(eff["OIDC_CLIENT_SECRET"])
	cfg.spoolDir = strings.TrimSpace(eff["CROWSNEST_SPOOL_DIR"])
	cfg.spoolMaxBytes = rt.Bytes("CROWSNEST_SPOOL_MAX_BYTES")
	cfg.metricsDir = strings.TrimSpace(eff["CROWSNEST_METRICS_DIR"])
	cfg.metricsRetention = rt.Duration("CROWSNEST_METRICS_RETENTION")
	cfg.metricsMaxBytes = rt.Bytes("CROWSNEST_METRICS_MAX_BYTES")
	cfg.metricsMaxSeriesPer = rt.Int("CROWSNEST_METRICS_MAX_SERIES_PER_METRIC")
	cfg.metricsRemoteWriteURL = strings.TrimSpace(eff["CROWSNEST_METRICS_REMOTE_WRITE_URL"])
	cfg.metricsRemoteQueryURL = strings.TrimSpace(eff["CROWSNEST_METRICS_REMOTE_QUERY_URL"])
	cfg.scrapeFileSDRoots = splitAbsolutePaths(eff["CROWSNEST_SCRAPE_FILE_SD_ROOTS"])
	cfg.scrapeDockerSockets = splitAbsolutePaths(eff["CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS"])
	cfg.secureCookies = rt.Bool("CROWSNEST_SECURE_COOKIES")
	cfg.crtshEnabled = rt.Bool("CROWSNEST_CRTSH_ENABLED")
	cfg.rdapEnabled = rt.Bool("CROWSNEST_RDAP_ENABLED")
	cfg.syslogAllowlist = splitCSV(eff["CROWSNEST_SYSLOG_ALLOWLIST"])
	switch strings.ToLower(strings.TrimSpace(eff["CROWSNEST_LOG_LEVEL"])) {
	case "debug":
		cfg.logLevel = slog.LevelDebug
	case "info":
		cfg.logLevel = slog.LevelInfo
	case "warn":
		cfg.logLevel = slog.LevelWarn
	case "error":
		cfg.logLevel = slog.LevelError
	}
	if cfg.publicURL != "" {
		if u, err := url.Parse(cfg.publicURL); err == nil && u.Scheme == "https" {
			cfg.secureCookies = true
		}
	}
	return nil
}

func splitAbsolutePaths(raw string) []string {
	var out []string
	for _, part := range filepath.SplitList(strings.TrimSpace(raw)) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, filepath.Clean(part))
	}
	return out
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func serve(ctx context.Context, cfg config, log *slog.Logger, pool *pgxpool.Pool, noWorker bool, rt *settings.Service) error {
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return errors.New("database has pending migrations; run `crowsnest migrate up` first")
	}

	st := store.New(pool)
	queue := jobs.NewQueue(pool)
	tel, terr := openTelemetryStore(ctx, cfg, pool, log)
	if terr != nil {
		return terr
	}
	if tel != nil {
		defer tel.Close()
	}
	plan := planMetrics(cfg, "serve", noWorker)
	ms, err := openMetricsStore(cfg, log, plan)
	if err != nil {
		return fmt.Errorf("open metrics store: %w", err)
	}
	if ms != nil {
		defer ms.Close()
	}
	if plan.warning != "" {
		log.Warn(plan.warning, "command", "serve")
	}
	probeAPI := api.NewProbeAPI(ctx, st, log, work.Deps{
		Log:          log,
		Store:        st,
		Queue:        queue,
		Metrics:      ms,
		DataDir:      cfg.dataDir,
		DNSResolver:  cfg.dnsResolver,
		AllowPrivate: cfg.allowPrivateTarget,
		PublicURL:    cfg.publicURL,
		SecretKey:    cfg.secretKey,
		SMTPURL:      cfg.smtpURL,
		MMDBASN:      cfg.mmdbASNPath,
		MMDBCity:     cfg.mmdbCityPath,
		ChromiumPath: cfg.chromiumPath,
	}, cfg.probeToken)
	blobs, err := openBlobStore(cfg, log)
	if err != nil {
		return err
	}

	var sp *spool.Spool
	var spooler *api.EventSpooler
	var telWriter *telemetry.SpoolWriter
	spoolCtx, stopSpool := context.WithCancel(ctx)
	defer stopSpool()
	if cfg.roles["ingest"] {
		sp, err = spool.Open(cfg.spoolDir, cfg.spoolMaxBytes)
		if err != nil {
			return fmt.Errorf("open spool: %w", err)
		}
		defer sp.Close()
		spooler = api.NewEventSpooler(sp, st, log)
		spooler.SetTelemetry(tel, ms, cfg.dataDir)
		go spooler.Run(spoolCtx)
		if tel != nil && tel.Enabled() {
			telSp, terr := spool.Open(filepath.Join(cfg.spoolDir, "telemetry"), cfg.spoolMaxBytes)
			if terr != nil {
				return fmt.Errorf("open telemetry spool: %w", terr)
			}
			defer telSp.Close()
			telWriter = telemetry.NewSpoolWriter(telSp, tel, log)
			go telWriter.Run(spoolCtx)
			if _, serr := startSyslog(spoolCtx, cfg, st, telWriter, log); serr != nil {
				return fmt.Errorf("start syslog listener: %w", serr)
			}
		}
	}

	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()
	var workerWG sync.WaitGroup
	if cfg.roles["serve"] {
		workerWG.Go(func() { jobs.WatchEvaluator(workerCtx, log, pool) })
	}
	if plan.loopsInServe {
		startMetricsLoops(workerCtx, cfg, log, pool, ms, tel, spooler, telWriter)
	}
	running, total := 0, 0
	if !noWorker && cfg.roles["worker"] {
		running, total = startWorkers(workerCtx, cfg, log, pool, ms, tel, telWriter, spooler, blobs, probeAPI.EnqueueCheck, plan.loopsInWorkers, &workerWG)
	}

	deps := api.Deps{
		Log:              log,
		DB:               pool,
		Store:            st,
		Queue:            queue,
		PublicURL:        cfg.publicURL,
		DataDir:          cfg.dataDir,
		ChromiumPath:     cfg.chromiumPath,
		DNSResolver:      cfg.dnsResolver,
		AllowPrivate:     cfg.allowPrivateTarget,
		SecureCookies:    cfg.secureCookies,
		Version:          version,
		WorkersRunning:   running,
		WorkersTotal:     total,
		TrustedProxies:   nil,
		SecretKey:        cfg.secretKey,
		SMTPURL:          cfg.smtpURL,
		MMDBASNPath:      cfg.mmdbASNPath,
		MMDBCityPath:     cfg.mmdbCityPath,
		OIDCIssuer:       cfg.oidcIssuer,
		OIDCClientID:     cfg.oidcClientID,
		OIDCClientSecret: cfg.oidcClientSecret,
		Probe:            probeAPI,
		Spooler:          spooler,
		Metrics:          ms,
		Telemetry:        tel,
		TelemetryWriter:  telWriter,
		Blobs:            blobs,
		Settings:         rt,
	}
	var engine http.Handler
	var closeEngine func()
	if !cfg.roles["serve"] && cfg.roles["ingest"] {
		e, closeFn := api.NewIngestOnlyWithClose(deps)
		engine = e
		closeEngine = closeFn
	} else {
		e, closeFn := api.NewWithClose(deps)
		engine = e
		closeEngine = closeFn
	}
	defer closeEngine()
	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.addr, "roles", cfg.roles)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	stopWorkers()
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	if spooler != nil {
		_ = spooler.Flush(shutdown)
	}
	if telWriter != nil {
		_ = telWriter.Flush(shutdown)
	}
	stopSpool()
	workerWG.Wait()
	return err
}

func serveIngestOnly(ctx context.Context, cfg config, log *slog.Logger, pool *pgxpool.Pool, rt *settings.Service) error {
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return errors.New("database has pending migrations; run `crowsnest migrate up` first")
	}
	st := store.New(pool)
	blobs, err := openBlobStore(cfg, log)
	if err != nil {
		return err
	}
	plan := planMetrics(cfg, "ingest", false)
	ms, err := openMetricsStore(cfg, log, plan)
	if err != nil {
		return fmt.Errorf("open metrics store: %w", err)
	}
	if ms != nil {
		defer ms.Close()
	}
	if plan.warning != "" {
		log.Warn(plan.warning, "command", "ingest")
	}
	sp, err := spool.Open(cfg.spoolDir, cfg.spoolMaxBytes)
	if err != nil {
		return fmt.Errorf("open spool: %w", err)
	}
	defer sp.Close()
	spooler := api.NewEventSpooler(sp, st, log)
	spoolCtx, stopSpool := context.WithCancel(ctx)
	defer stopSpool()
	go spooler.Run(spoolCtx)
	var tel telemetry.TelemetryStore
	var telWriter *telemetry.SpoolWriter
	tel, err = openTelemetryStore(ctx, cfg, pool, log)
	if err != nil {
		return err
	}
	if tel != nil {
		defer tel.Close()
		if tel.Enabled() {
			telSp, terr := spool.Open(filepath.Join(cfg.spoolDir, "telemetry"), cfg.spoolMaxBytes)
			if terr != nil {
				return fmt.Errorf("open telemetry spool: %w", terr)
			}
			defer telSp.Close()
			telWriter = telemetry.NewSpoolWriter(telSp, tel, log)
			go telWriter.Run(spoolCtx)
			if _, serr := startSyslog(spoolCtx, cfg, st, telWriter, log); serr != nil {
				return fmt.Errorf("start syslog listener: %w", serr)
			}
		}
	}

	spooler.SetTelemetry(tel, ms, cfg.dataDir)
	engine, closeEngine := api.NewIngestOnlyWithClose(api.Deps{
		Log:             log,
		DB:              pool,
		Store:           st,
		Queue:           jobs.NewQueue(pool),
		Version:         version,
		DataDir:         cfg.dataDir,
		Spooler:         spooler,
		Metrics:         ms,
		Telemetry:       tel,
		TelemetryWriter: telWriter,
		Blobs:           blobs,
		Settings:        rt,
	})
	defer closeEngine()
	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("ingest listening", "addr", cfg.addr, "spoolDir", cfg.spoolDir)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	_ = spooler.Flush(shutdown)
	if telWriter != nil {
		_ = telWriter.Flush(shutdown)
	}
	stopSpool()
	return err
}

func worker(ctx context.Context, cfg config, log *slog.Logger, pool *pgxpool.Pool) error {
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return errors.New("database has pending migrations; run `crowsnest migrate up` first")
	}
	blobs, err := openBlobStore(cfg, log)
	if err != nil {
		return err
	}
	plan := planMetrics(cfg, "worker", false)
	ms, err := openMetricsStore(cfg, log, plan)
	if err != nil {
		return fmt.Errorf("open metrics store: %w", err)
	}
	if ms != nil {
		defer ms.Close()
	}
	if plan.warning != "" {
		log.Warn(plan.warning, "command", "worker")
	}
	tel, err := openTelemetryStore(ctx, cfg, pool, log)
	if err != nil {
		return err
	}
	if tel != nil {
		defer tel.Close()
	}
	var wg sync.WaitGroup
	startWorkers(ctx, cfg, log, pool, ms, tel, nil, nil, blobs, nil, plan.loopsInWorkers, &wg)
	<-ctx.Done()
	wg.Wait()
	return nil
}

func startWorkers(ctx context.Context, cfg config, log *slog.Logger, pool *pgxpool.Pool, ms *metrics.Store, tel telemetry.TelemetryStore, telWriter *telemetry.SpoolWriter, spooler *api.EventSpooler, blobs blobstore.Store, probeEnqueue func(m store.Monitor) error, runMetrics bool, wg *sync.WaitGroup) (running, total int) {
	queue := jobs.NewQueue(pool)
	wd := workDeps(cfg, log, pool, ms, tel)
	wd.Blobs = blobs
	handlers := work.Handlers(wd)
	if ms != nil && runMetrics {
		startMetricsLoops(ctx, cfg, log, pool, ms, tel, spooler, telWriter)
	}
	run := func(fn func()) {
		if wg != nil {
			wg.Add(1)
		}
		go func() {
			if wg != nil {
				defer wg.Done()
			}
			fn()
		}()
	}
	sched := jobs.NewScheduler(log, pool, queue, probeEnqueue)
	sched.InboxIMAP = strings.TrimSpace(cfg.inboxIMAPURL) != ""
	run(func() { sched.Run(ctx) })
	total++
	run(func() {
		api.RunSentryDrainer(ctx, cfg.dataDir, blobs, store.New(pool), entity.New(pool), ms, tel, telWriter, log)
	})
	for i := 0; i < 3; i++ {
		i := i
		run(func() { jobs.NewWorker(fmt.Sprintf("worker-%d", i+1), log, queue, handlers).Run(ctx) })
		total++
	}
	return total, total
}

func workDeps(cfg config, log *slog.Logger, pool *pgxpool.Pool, ms *metrics.Store, tel telemetry.TelemetryStore) work.Deps {
	return work.Deps{
		Log:                    log,
		Store:                  store.New(pool),
		Queue:                  jobs.NewQueue(pool),
		Metrics:                ms,
		DataDir:                cfg.dataDir,
		DNSResolver:            cfg.dnsResolver,
		AllowPrivate:           cfg.allowPrivateTarget,
		PublicURL:              cfg.publicURL,
		SecretKey:              cfg.secretKey,
		SMTPURL:                cfg.smtpURL,
		InboxIMAPURL:           cfg.inboxIMAPURL,
		Telemetry:              tel,
		MMDBASN:                cfg.mmdbASNPath,
		MMDBCity:               cfg.mmdbCityPath,
		ChromiumPath:           cfg.chromiumPath,
		DisableCRTSH:           !cfg.crtshEnabled,
		DisableRDAP:            !cfg.rdapEnabled,
		FileSDAllowedRoots:     cfg.scrapeFileSDRoots,
		DockerSDAllowedSockets: cfg.scrapeDockerSockets,
	}
}

func startSyslog(ctx context.Context, cfg config, st *store.Store, telWriter *telemetry.SpoolWriter, log *slog.Logger) (*syslog.Server, error) {
	if strings.TrimSpace(cfg.syslogUDPAddr) == "" && strings.TrimSpace(cfg.syslogTCPAddr) == "" {
		return nil, nil
	}
	projectID := cfg.syslogProject
	if projectID == "" {
		projectID = store.DefaultProjectID
	}
	workspaceID := store.DefaultWorkspaceID
	if p, err := st.ProjectByID(ctx, projectID); err == nil && p.WorkspaceID != "" {
		workspaceID = p.WorkspaceID
	}
	srv, err := syslog.Start(ctx, syslog.Config{
		UDPAddr: cfg.syslogUDPAddr, TCPAddr: cfg.syslogTCPAddr, Allowlist: cfg.syslogAllowlist,
		ProjectID: projectID, WorkspaceID: workspaceID,
		TLSCertFile: cfg.syslogTLSCert, TLSKeyFile: cfg.syslogTLSKey, TLSCAFile: cfg.syslogTLSCA,
		Log: log,
		Sink: func(sctx context.Context, rec telemetry.LogRecord) error {
			scoped := st.ForProject(projectID).ForWorkspace(workspaceID)
			pctx := store.WithProject(store.WithWorkspace(sctx, workspaceID), projectID)
			if err := telWriter.AppendLogs(telemetry.LogEnvelope{
				ProjectID: projectID, WorkspaceID: workspaceID, Source: "syslog", Logs: []telemetry.LogRecord{rec},
			}); err != nil {
				return err
			}
			_ = scoped.RecordIngestSourceStats(pctx, "syslog", 1, 0, "")
			return nil
		},
	})
	if err == nil && srv != nil {
		log.Info("syslog listener started", "udp", srv.AddrUDP(), "tcp", srv.AddrTCP(), "project", projectID)
	}
	return srv, err
}

func startMetricsLoops(ctx context.Context, cfg config, log *slog.Logger, pool *pgxpool.Pool, ms *metrics.Store, tel telemetry.TelemetryStore, spooler *api.EventSpooler, telWriter *telemetry.SpoolWriter) {
	if ms == nil {
		return
	}
	var spoolFn func() (int64, int64, int64, int64)
	if spooler != nil || telWriter != nil {
		spoolFn = func() (int64, int64, int64, int64) {
			var acc, drop, drn, pend int64
			var evSp *spool.Spool
			if spooler != nil {
				st := spooler.Stats()
				evSp = spooler.Spool()
				acc += int64(st.Accepted)
				drop += int64(st.Dropped)
				drn += int64(st.Drained)
				pend += st.PendingBytes
			}
			if telWriter != nil && telWriter.Sp != nil && telWriter.Sp != evSp {
				st := telWriter.Stats()
				acc += int64(st.Accepted)
				drop += int64(st.Dropped)
				drn += int64(st.Drained)
				pend += st.PendingBytes
			}
			return acc, drop, drn, pend
		}
	}
	work.StartMetricsLoops(ctx, workDeps(cfg, log, pool, ms, tel), spoolFn)
}

type metricsPlan struct {
	open           bool
	remote         bool
	loopsInServe   bool
	loopsInWorkers bool
	warning        string
}

// planMetrics decides which process opens a metrics store and runs the
// scrape, metric-alert and self-metric loops. The embedded TSDB is owned by
// the serve role, which runs those loops even with --no-worker. Worker and
// ingest processes only open a remote store when both remote URLs are set.
func planMetrics(cfg config, command string, noWorker bool) metricsPlan {
	remote := cfg.metricsRemoteWriteURL != "" && cfg.metricsRemoteQueryURL != ""
	serveRole := cfg.roles["serve"]
	ingestRole := cfg.roles["ingest"]
	workerRole := cfg.roles["worker"]
	switch command {
	case "serve":
		if !serveRole {
			if remote && ingestRole {
				return metricsPlan{open: true, remote: true}
			}
			return metricsPlan{warning: "metrics ingest disabled: this process has no serve role and no remote metrics; metric writes are refused with 503"}
		}
		if remote {
			if !noWorker && workerRole {
				return metricsPlan{open: true, remote: true, loopsInWorkers: true}
			}
			if !workerRole {
				return metricsPlan{open: true, remote: true, loopsInServe: true}
			}
			return metricsPlan{open: true, remote: true, warning: "metrics loops were not started in serve because workers are disabled; run a worker with remote metrics configured"}
		}
		return metricsPlan{open: true, loopsInServe: true}
	case "ingest":
		if remote {
			return metricsPlan{open: true, remote: true}
		}
		return metricsPlan{warning: "metrics ingest disabled: this process does not own the embedded TSDB; metric writes are refused with 503. Send metrics to serve or configure CROWSNEST_METRICS_REMOTE_WRITE_URL and CROWSNEST_METRICS_REMOTE_QUERY_URL"}
	case "worker":
		if remote {
			return metricsPlan{open: true, remote: true, loopsInWorkers: true}
		}
		return metricsPlan{warning: "embedded metrics loops are not running on this worker; the serve process owns the local TSDB. Run serve, or configure remote metrics on workers"}
	default:
		return metricsPlan{}
	}
}

func openMetricsStore(cfg config, log *slog.Logger, plan metricsPlan) (*metrics.Store, error) {
	if !plan.open {
		return nil, nil
	}
	mc := metrics.Config{
		Retention:          cfg.metricsRetention,
		MaxBytes:           cfg.metricsMaxBytes,
		MaxSeriesPerMetric: cfg.metricsMaxSeriesPer,
		RemoteHTTPClient:   safenet.HTTPClient(cfg.allowPrivateTarget, 30*time.Second),
		Logger:             log,
	}
	if plan.remote {
		mc.RemoteWriteURL = cfg.metricsRemoteWriteURL
		mc.RemoteQueryURL = cfg.metricsRemoteQueryURL
	} else {
		mc.Dir = cfg.metricsDir
	}
	return metrics.Open(mc)
}
