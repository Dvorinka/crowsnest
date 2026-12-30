package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestRegistryCoversEveryRuntimeEnvSetting(t *testing.T) {
	envPattern := regexp.MustCompile(`getenv\("([A-Z0-9_]+)"\)`)
	seen := map[string]bool{}
	for _, file := range []string{"config.go", "main.go"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range envPattern.FindAllStringSubmatch(string(data), -1) {
			name := match[1]
			if !strings.HasPrefix(name, "CROWSNEST_") && name != "SMTP_URL" && !strings.HasPrefix(name, "OIDC_") {
				continue
			}
			seen[name] = true
		}
	}
	var missing []string
	for name := range seen {
		if _, ok := settings.Lookup(name); ok {
			continue
		}
		if settings.IsBootstrapOnly(name) {
			continue
		}
		missing = append(missing, name)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("runtime ENV variables missing from registry or bootstrap exceptions: %v", missing)
	}
}

func TestApplyRuntimeSettingsPrecedenceOverConfig(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	envFile := filepath.Join(t.TempDir(), "crowsnest.env")
	env := map[string]string{
		"DATABASE_URL":           "postgres://u:p@localhost/db",
		"CROWSNEST_SECRET_KEY":   strings.Repeat("s", 32),
		"CROWSNEST_PUBLIC_URL":   "http://env.example.com",
		"CROWSNEST_DNS_RESOLVER": "8.8.8.8:53",
		"CROWSNEST_SPOOL_DIR":    "/env/spool",
		"CROWSNEST_METRICS_DIR":  "/env/metrics",
		"CROWSNEST_LOG_LEVEL":    "info",
	}
	getenv := func(k string) string { return env[k] }
	cfg, err := loadConfig(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.dnsResolver != "8.8.8.8:53" {
		t.Fatalf("env resolver = %q", cfg.dnsResolver)
	}
	rt := settings.New(settings.Config{Store: st, SecretKey: strings.Repeat("s", 32), DataDir: "/data", EnvFile: envFile, Env: getenv})
	if err := rt.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := rt.Set(ctx, map[string]string{
		"CROWSNEST_PUBLIC_URL":                    "https://monitor.example.com",
		"CROWSNEST_DNS_RESOLVER":                  "9.9.9.9:53",
		"CROWSNEST_ALLOW_PRIVATE_TARGETS":         "true",
		"CROWSNEST_METRICS_RETENTION":             "45d",
		"CROWSNEST_METRICS_MAX_BYTES":             "4GiB",
		"CROWSNEST_METRICS_MAX_SERIES_PER_METRIC": "12000",
		"CROWSNEST_CLICKHOUSE_URL":                "http://user:pass@ch.local:8123/default",
		"CROWSNEST_BLOB_URL":                      "s3://minio.local:9000/crowsnest",
		"CROWSNEST_SPOOL_MAX_BYTES":               "512MiB",
		"CROWSNEST_SYSLOG_UDP_ADDR":               "127.0.0.1:5514",
		"CROWSNEST_SYSLOG_ALLOWLIST":              "127.0.0.1/32",
		"CROWSNEST_LOG_LEVEL":                     "debug",
		"SMTP_URL":                                "smtp://user:pass@mail.local:587",
		"OIDC_ISSUER":                             "https://idp.example.com",
		"OIDC_CLIENT_ID":                          "client",
		"OIDC_CLIENT_SECRET":                      "secret",
	}, settings.Actor{Type: "test", Email: "owner@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.EnvSync.Status != "synced" {
		t.Fatalf("env sync = %#v", res.EnvSync)
	}
	// Persisted overrides win over ENV when resolving the process config.
	if err := applyRuntimeSettings(&cfg, rt); err != nil {
		t.Fatal(err)
	}
	if cfg.publicURL != "https://monitor.example.com" || cfg.dnsResolver != "9.9.9.9:53" || !cfg.allowPrivateTarget || !cfg.secureCookies {
		t.Fatalf("config not overridden: public=%q dns=%q private=%v secure=%v", cfg.publicURL, cfg.dnsResolver, cfg.allowPrivateTarget, cfg.secureCookies)
	}
	if cfg.metricsRetention != 45*24*time.Hour || cfg.metricsMaxBytes != 4<<30 || cfg.metricsMaxSeriesPer != 12000 {
		t.Fatalf("metrics config = %v %d %d", cfg.metricsRetention, cfg.metricsMaxBytes, cfg.metricsMaxSeriesPer)
	}
	if cfg.clickhouseURL != "http://user:pass@ch.local:8123/default" || cfg.blobURL != "s3://minio.local:9000/crowsnest" || cfg.spoolMaxBytes != 512<<20 {
		t.Fatalf("storage config = %q %q %d", cfg.clickhouseURL, cfg.blobURL, cfg.spoolMaxBytes)
	}
	if cfg.syslogUDPAddr != "127.0.0.1:5514" || len(cfg.syslogAllowlist) != 1 || cfg.syslogAllowlist[0] != "127.0.0.1/32" {
		t.Fatalf("syslog config = %q %v", cfg.syslogUDPAddr, cfg.syslogAllowlist)
	}
	if cfg.logLevel.String() != "DEBUG" || cfg.smtpURL != "smtp://user:pass@mail.local:587" || cfg.oidcIssuer != "https://idp.example.com" {
		t.Fatalf("other config = %s %q %q", cfg.logLevel, cfg.smtpURL, cfg.oidcIssuer)
	}
	// Unset falls back to ENV (and derived defaults for unset directories).
	if _, err := rt.Unset(ctx, "CROWSNEST_DNS_RESOLVER", settings.Actor{Type: "test", Email: "owner@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := applyRuntimeSettings(&cfg, rt); err != nil {
		t.Fatal(err)
	}
	if cfg.dnsResolver != "8.8.8.8:53" {
		t.Fatalf("unset resolver = %q, want ENV fallback", cfg.dnsResolver)
	}
	if cfg.spoolDir != "/env/spool" || cfg.metricsDir != "/env/metrics" {
		t.Fatalf("ENV directories lost: %q %q", cfg.spoolDir, cfg.metricsDir)
	}
	// A persisted override for a directory replaces the ENV path and falls back to the derived default.
	if _, err := rt.Set(ctx, map[string]string{"CROWSNEST_SPOOL_DIR": "/srv/crowsnest/spool2"}, settings.Actor{Type: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := applyRuntimeSettings(&cfg, rt); err != nil {
		t.Fatal(err)
	}
	if cfg.spoolDir != "/srv/crowsnest/spool2" {
		t.Fatalf("override spool dir = %q", cfg.spoolDir)
	}
}

func TestApplyConfigRuntimeSettingsUsesSettingsService(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	envFile := filepath.Join(t.TempDir(), "crowsnest.env")
	rt := settings.New(settings.Config{Store: st, SecretKey: strings.Repeat("s", 32), DataDir: "/data", EnvFile: envFile, Env: func(string) string { return "" }})
	if err := rt.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	yamlPath := filepath.Join(t.TempDir(), "crowsnest.yaml")
	yaml := "version: 1\nruntimeSettings:\n  CROWSNEST_DNS_RESOLVER: \"9.9.9.9:53\"\n  CROWSNEST_ALLOW_PRIVATE_TARGETS: \"true\"\n"
	if err := os.WriteFile(yamlPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(string) string { return "" }
	var out strings.Builder
	if err := applyConfig(ctx, []string{"--dry-run", yamlPath}, pool, getenv, rt, &out); err != nil {
		t.Fatalf("dry-run apply: %v", err)
	}
	if !strings.Contains(out.String(), "would set runtime setting CROWSNEST_DNS_RESOLVER") {
		t.Fatalf("dry-run output missing preview: %s", out.String())
	}
	if rt.String("CROWSNEST_DNS_RESOLVER") == "9.9.9.9:53" {
		t.Fatal("dry-run apply stored the runtime setting")
	}
	out.Reset()
	if err := applyConfig(ctx, []string{yamlPath}, pool, getenv, rt, &out); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if rt.String("CROWSNEST_DNS_RESOLVER") != "9.9.9.9:53" || !rt.Bool("CROWSNEST_ALLOW_PRIVATE_TARGETS") {
		t.Fatalf("runtime settings not applied: dns=%q private=%v", rt.String("CROWSNEST_DNS_RESOLVER"), rt.Bool("CROWSNEST_ALLOW_PRIVATE_TARGETS"))
	}
	raw, err := os.ReadFile(envFile)
	if err != nil || !strings.Contains(string(raw), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53") {
		t.Fatalf("managed env missing config-as-code value: %v %s", err, raw)
	}
	// Invalid runtime settings fail before writing anything.
	badPath := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badPath, []byte("version: 1\nruntimeSettings:\n  CROWSNEST_LOG_LEVEL: loud\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := applyConfig(ctx, []string{badPath}, pool, getenv, rt, &out); err == nil {
		t.Fatal("invalid runtimeSettings accepted")
	}
}
