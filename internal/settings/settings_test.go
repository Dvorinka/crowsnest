package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func testDef(t *testing.T, key string) Definition {
	t.Helper()
	d, ok := Lookup(key)
	if !ok {
		t.Fatalf("missing registry key %s", key)
	}
	return d
}

func TestRegistryDefaultsAreValidAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range Registry() {
		if d.Key == "" || d.Env != d.Key {
			t.Fatalf("definition key/env mismatch: %+v", d)
		}
		if seen[d.Key] {
			t.Fatalf("duplicate registry key %s", d.Key)
		}
		seen[d.Key] = true
		if IsBootstrapOnly(d.Key) {
			t.Fatalf("%s is both a runtime setting and bootstrap-only", d.Key)
		}
		if err := Validate(d, d.DefaultValue("./data")); err != nil {
			t.Fatalf("default for %s invalid: %v", d.Key, err)
		}
	}
	if len(Registry()) < 25 {
		t.Fatalf("registry too small: %d", len(Registry()))
	}
	for _, ex := range BootstrapOnly() {
		if _, ok := Lookup(ex.Name); ok {
			t.Fatalf("bootstrap exception %s is in the registry", ex.Name)
		}
		if ex.Reason == "" {
			t.Fatalf("bootstrap exception %s has no reason", ex.Name)
		}
	}
}

func TestValidationMatrix(t *testing.T) {
	cases := []struct {
		key   string
		value string
		ok    bool
	}{
		{"CROWSNEST_ALLOW_PRIVATE_TARGETS", "true", true},
		{"CROWSNEST_ALLOW_PRIVATE_TARGETS", "maybe", false},
		{"CROWSNEST_METRICS_MAX_SERIES_PER_METRIC", "1000", true},
		{"CROWSNEST_METRICS_MAX_SERIES_PER_METRIC", "0", false},
		{"CROWSNEST_METRICS_MAX_SERIES_PER_METRIC", "abc", false},
		{"CROWSNEST_METRICS_RETENTION", "30d", true},
		{"CROWSNEST_METRICS_RETENTION", "720h", true},
		{"CROWSNEST_METRICS_RETENTION", "-5h", false},
		{"CROWSNEST_SPOOL_MAX_BYTES", "512MiB", true},
		{"CROWSNEST_SPOOL_MAX_BYTES", "0", false},
		{"CROWSNEST_SPOOL_MAX_BYTES", "lots", false},
		{"CROWSNEST_PUBLIC_URL", "https://monitor.example.com", true},
		{"CROWSNEST_PUBLIC_URL", "ftp://monitor.example.com", false},
		{"CROWSNEST_PUBLIC_URL", "/relative", false},
		{"CROWSNEST_DNS_RESOLVER", "9.9.9.9:53", true},
		{"CROWSNEST_DNS_RESOLVER", "9.9.9.9", false},
		{"CROWSNEST_BLOB_URL", "s3://minio.local:9000/crowsnest", true},
		{"CROWSNEST_BLOB_URL", "local://tmp", false},
		{"CROWSNEST_CLICKHOUSE_URL", "http://ch.local:8123/default", true},
		{"CROWSNEST_SYSLOG_UDP_ADDR", "0.0.0.0:5514", true},
		{"CROWSNEST_SYSLOG_UDP_ADDR", "not-an-addr", false},
		{"CROWSNEST_SYSLOG_ALLOWLIST", "10.0.0.0/8,192.168.1.5", true},
		{"CROWSNEST_SYSLOG_ALLOWLIST", "not-an-ip", false},
		{"CROWSNEST_SCRAPE_FILE_SD_ROOTS", "/etc/crowsnest/sd:/srv/sd", true},
		{"CROWSNEST_SCRAPE_FILE_SD_ROOTS", "relative/path", false},
		{"CROWSNEST_LOG_LEVEL", "debug", true},
		{"CROWSNEST_LOG_LEVEL", "trace", false},
		{"SMTP_URL", "smtp://user:pass@mail.local:587", true},
		{"SMTP_URL", "not a url", false},
	}
	for _, tc := range cases {
		d := testDef(t, tc.key)
		err := Validate(d, tc.value)
		if tc.ok && err != nil {
			t.Errorf("%s=%q rejected: %v", tc.key, tc.value, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s=%q accepted, want error", tc.key, tc.value)
		}
	}
	if err := ValidateEffective(map[string]string{"CROWSNEST_METRICS_REMOTE_WRITE_URL": "http://a"}); err == nil {
		t.Fatal("remote write without query accepted")
	}
	if err := ValidateEffective(map[string]string{"CROWSNEST_SYSLOG_UDP_ADDR": "0.0.0.0:514"}); err == nil {
		t.Fatal("syslog without allowlist accepted")
	}
	if err := ValidateEffective(map[string]string{"OIDC_ISSUER": "https://idp.example.com"}); err == nil {
		t.Fatal("partial OIDC accepted")
	}
	ok := map[string]string{
		"CROWSNEST_METRICS_REMOTE_WRITE_URL": "http://a", "CROWSNEST_METRICS_REMOTE_QUERY_URL": "http://b",
		"CROWSNEST_SYSLOG_UDP_ADDR": "0.0.0.0:514", "CROWSNEST_SYSLOG_ALLOWLIST": "10.0.0.0/8",
		"OIDC_ISSUER": "https://idp.example.com", "OIDC_CLIENT_ID": "id", "OIDC_CLIENT_SECRET": "s",
	}
	if err := ValidateEffective(ok); err != nil {
		t.Fatalf("valid cross-field rejected: %v", err)
	}
}

func TestSealRoundTripAndWrongKey(t *testing.T) {
	sealer, err := NewSealer(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealer.Seal("super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "super-secret-value") || !strings.HasPrefix(sealed, sealPrefix) {
		t.Fatalf("sealed value not protected: %q", sealed)
	}
	got, err := sealer.Unseal(sealed)
	if err != nil || got != "super-secret-value" {
		t.Fatalf("unseal = %q, %v", got, err)
	}
	other, _ := NewSealer(strings.Repeat("x", 32))
	if _, err := other.Unseal(sealed); err == nil {
		t.Fatal("unsealed with wrong key")
	}
	if _, err := sealer.Unseal(sealed + "AAAA"); err == nil {
		t.Fatal("tampered value accepted")
	}
	if _, err := NewSealer(""); err == nil {
		t.Fatal("empty secret key accepted")
	}
}

func TestEnvFileAtomicPreservesUnmanagedAndBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crowsnest.env")
	original := "# operator note\nCUSTOM_FLAG=keepme\n\nexport CROWSNEST_DNS_RESOLVER=8.8.8.8:53\nCROWSNEST_PUBLIC_URL=https://old.example.com\n# trailing\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	f := EnvFile{Path: path}
	if err := f.Apply(map[string]string{
		"CROWSNEST_DNS_RESOLVER":    "9.9.9.9:53",
		"CROWSNEST_SPOOL_MAX_BYTES": "1GiB",
	}, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"# operator note", "CUSTOM_FLAG=keepme", "export CROWSNEST_DNS_RESOLVER=9.9.9.9:53",
		"CROWSNEST_PUBLIC_URL=https://old.example.com", "# trailing", "CROWSNEST_SPOOL_MAX_BYTES=1GiB",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("managed file missing %q:\n%s", want, text)
		}
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
	}
	if !strings.Contains(text, "\nCROWSNEST_SPOOL_MAX_BYTES=1GiB\n") {
		t.Fatalf("unmanaged trailing line order changed:\n%s", text)
	}
	// Unset removes only the managed key.
	if err := f.Apply(nil, map[string]bool{"CROWSNEST_PUBLIC_URL": true}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "CROWSNEST_PUBLIC_URL") || !strings.Contains(string(raw), "CUSTOM_FLAG=keepme") {
		t.Fatalf("unset result wrong:\n%s", string(raw))
	}
	// Repeated updates retain at most five timestamped backups.
	for i := 0; i < 8; i++ {
		if err := f.Apply(map[string]string{"CROWSNEST_LOG_LEVEL": []string{"debug", "info", "warn", "error", "debug", "info", "warn", "error"}[i]}, nil); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	backups := 0
	for _, e := range entries {
		if strings.Contains(e.Name(), ".bak.") {
			backups++
		}
	}
	if backups > 5 {
		t.Fatalf("backup count = %d, want <= 5", backups)
	}
	managed, err := f.ReadManaged()
	if err != nil || managed["CROWSNEST_DNS_RESOLVER"] != "9.9.9.9:53" {
		t.Fatalf("ReadManaged = %#v, %v", managed, err)
	}
}

func TestEnvFileRefusesSymlinkReadOnlyAndSerializesWriters(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.env")
	if err := os.WriteFile(target, []byte("CUSTOM=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.env")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := (EnvFile{Path: link}).Apply(map[string]string{"CROWSNEST_LOG_LEVEL": "debug"}, nil); err == nil {
		t.Fatal("symlink target accepted")
	}
	if _, err := (EnvFile{Path: link}).ReadManaged(); err == nil {
		t.Fatal("symlink read accepted")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if err := (EnvFile{Path: filepath.Join(dir, "new.env")}).Apply(map[string]string{"CROWSNEST_LOG_LEVEL": "debug"}, nil); err == nil {
		t.Log("running with privileges that ignore read-only directory")
	}

	sharedDir := t.TempDir()
	concurrent := filepath.Join(sharedDir, "crowsnest.env")
	keys := []string{"CROWSNEST_DNS_RESOLVER", "CROWSNEST_LOG_LEVEL", "CROWSNEST_CRTSH_ENABLED", "CROWSNEST_RDAP_ENABLED", "CROWSNEST_ALLOW_PRIVATE_TARGETS"}
	values := []string{"9.9.9.9:53", "debug", "false", "false", "true"}
	var wg sync.WaitGroup
	for i, key := range keys {
		wg.Add(1)
		go func(key, value string) {
			defer wg.Done()
			if err := (EnvFile{Path: concurrent}).Apply(map[string]string{key: value}, nil); err != nil {
				t.Errorf("concurrent apply %s: %v", key, err)
			}
		}(key, values[i])
	}
	wg.Wait()
	managed, err := (EnvFile{Path: concurrent}).ReadManaged()
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range keys {
		if managed[key] != values[i] {
			t.Fatalf("concurrent write lost %s=%s, got %q", key, values[i], managed[key])
		}
	}
}

func newTestService(t *testing.T, env map[string]string, envFile string) (*Service, *store.Store) {
	t.Helper()
	pool := testdb.New(t)
	st := store.New(pool)
	svc := New(Config{
		Store: st, DataDir: "/srv/crowsnest", SecretKey: strings.Repeat("s", 32),
		EnvFile: envFile,
		Env:     func(k string) string { return env[k] },
	})
	return svc, st
}

func TestServicePrecedencePersistenceDriftAndUnset(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "crowsnest.env")
	env := map[string]string{}
	svc, st := newTestService(t, env, envFile)
	ctx := context.Background()

	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Settings) == 0 {
		t.Fatal("empty snapshot")
	}
	if got := svc.String("CROWSNEST_DNS_RESOLVER"); got != "1.1.1.1:53" {
		t.Fatalf("default resolver = %q", got)
	}
	// ENV wins over default.
	env["CROWSNEST_DNS_RESOLVER"] = "8.8.8.8:53"
	if got := svc.Effective("CROWSNEST_DNS_RESOLVER"); got != "8.8.8.8:53" {
		t.Fatalf("env resolver = %q", got)
	}
	// Invalid values are rejected without writes.
	if _, err := svc.Set(ctx, map[string]string{"CROWSNEST_LOG_LEVEL": "loud"}, Actor{Type: "test", Email: "o@example.com"}); err == nil {
		t.Fatal("invalid value accepted")
	}
	if _, err := svc.Set(ctx, map[string]string{"CROWSNEST_UNKNOWN": "x"}, Actor{Type: "test"}); err == nil {
		t.Fatal("unknown key accepted")
	}
	if _, err := svc.Set(ctx, map[string]string{"DATABASE_URL": "x"}, Actor{Type: "test"}); err == nil {
		t.Fatal("unknown bootstrap key accepted")
	}
	// Preview makes no writes.
	preview, err := svc.Preview(ctx, map[string]string{"CROWSNEST_DNS_RESOLVER": "9.9.9.9:53", "SMTP_URL": "smtp://user:pass@mail.local:587"})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Preview || !preview.DryRun || len(preview.Applied) != 2 {
		t.Fatalf("preview = %#v", preview)
	}
	if _, err := os.Stat(envFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview wrote env file: %v", err)
	}
	rows, _ := st.ListRuntimeSettings(ctx)
	if len(rows) != 0 {
		t.Fatalf("preview wrote rows: %#v", rows)
	}

	// Set overrides ENV, seals at rest and updates the managed ENV file.
	effective := map[string]string{
		"CROWSNEST_DNS_RESOLVER":          "9.9.9.9:53",
		"CROWSNEST_ALLOW_PRIVATE_TARGETS": "true",
		"CROWSNEST_METRICS_RETENTION":     "45d",
		"CROWSNEST_METRICS_MAX_BYTES":     "4GiB",
		"CROWSNEST_CLICKHOUSE_URL":        "http://user:pass@ch.local:8123/default",
		"CROWSNEST_BLOB_URL":              "s3://minio.local:9000/crowsnest",
		"CROWSNEST_SPOOL_MAX_BYTES":       "512MiB",
		"CROWSNEST_SYSLOG_UDP_ADDR":       "127.0.0.1:5514",
		"CROWSNEST_SYSLOG_ALLOWLIST":      "127.0.0.1/32",
		"SMTP_URL":                        "smtp://user:pass@mail.local:587",
		"OIDC_ISSUER":                     "https://idp.example.com",
		"OIDC_CLIENT_ID":                  "client",
		"OIDC_CLIENT_SECRET":              "oidc-secret-value",
	}
	res, err := svc.Set(ctx, effective, Actor{Type: "user", ID: "usr_1", Email: "owner@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.EnvSync.Status != "synced" || len(res.EnvSync.DriftedKeys) != 0 {
		t.Fatalf("env sync after set = %#v", res.EnvSync)
	}
	if got := svc.Effective("CROWSNEST_DNS_RESOLVER"); got != "9.9.9.9:53" {
		t.Fatalf("override resolver = %q", got)
	}
	if !svc.Bool("CROWSNEST_ALLOW_PRIVATE_TARGETS") || svc.Duration("CROWSNEST_METRICS_RETENTION").Hours() != 45*24 || svc.Bytes("CROWSNEST_METRICS_MAX_BYTES") != 4<<30 {
		t.Fatalf("typed getters wrong")
	}
	rows, _ = st.ListRuntimeSettings(ctx)
	if len(rows) != len(effective) {
		t.Fatalf("rows = %d, want %d", len(rows), len(effective))
	}
	for _, r := range rows {
		if !strings.HasPrefix(r.SealedValue, sealPrefix) {
			t.Fatalf("row %s not sealed: %q", r.Key, r.SealedValue)
		}
		for _, secret := range []string{"oidc-secret-value", "user:pass", "9.9.9.9:53"} {
			if strings.Contains(r.SealedValue, secret) {
				t.Fatalf("row %s leaks %q", r.Key, secret)
			}
		}
		if r.UpdatedBy != "owner@example.com" {
			t.Fatalf("updated_by = %q", r.UpdatedBy)
		}
	}
	fileText, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	mode, _ := os.Stat(envFile)
	if mode.Mode().Perm() != 0o600 {
		t.Fatalf("env file mode = %o", mode.Mode().Perm())
	}
	if !strings.Contains(string(fileText), "SMTP_URL=smtp://user:pass@mail.local:587") || !strings.Contains(string(fileText), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53") {
		t.Fatalf("managed env missing values:\n%s", string(fileText))
	}

	// Secret redaction in snapshot/get and preview.
	entry, err := svc.Get(ctx, "OIDC_CLIENT_SECRET")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Value != nil || !entry.IsSet || entry.Source != "override" || !entry.Secret {
		t.Fatalf("secret entry = %#v", entry)
	}
	snap, err = svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rawSnap := string(mustJSON(t, snap))
	if strings.Contains(rawSnap, "oidc-secret-value") || strings.Contains(rawSnap, "user:pass") {
		t.Fatalf("snapshot leaked secret: %s", rawSnap)
	}

	// Restart: a new service on the same database keeps the effective overrides.
	restarted := New(Config{
		Store: st, DataDir: "/srv/crowsnest", SecretKey: strings.Repeat("s", 32), EnvFile: envFile,
		Env: func(k string) string { return env[k] },
	})
	if err := restarted.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if got := restarted.Effective("CROWSNEST_CLICKHOUSE_URL"); got != "http://user:pass@ch.local:8123/default" {
		t.Fatalf("after restart clickhouse = %q", got)
	}
	if got := restarted.Effective("CROWSNEST_DNS_RESOLVER"); got != "9.9.9.9:53" {
		t.Fatalf("after restart resolver = %q", got)
	}

	// Wrong secret key fails closed instead of silently falling back.
	wrongKey := New(Config{
		Store: st, DataDir: "/srv/crowsnest", SecretKey: strings.Repeat("z", 32), EnvFile: envFile,
		Env: func(k string) string { return env[k] },
	})
	if err := wrongKey.Refresh(ctx); err == nil {
		t.Fatal("wrong secret key refresh succeeded")
	}

	// Drift: an operator hand-edits the managed entry.
	drifted := strings.Replace(string(fileText), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53", "CROWSNEST_DNS_RESOLVER=1.0.0.1:53", 1)
	if err := os.WriteFile(envFile, []byte(drifted), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := restarted.Diff(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !diff.DryRun || len(diff.Changed) != 1 || diff.Changed[0] != "CROWSNEST_DNS_RESOLVER" {
		t.Fatalf("diff = %#v", diff)
	}
	// The persisted override still wins over the edited ENV entry.
	if got := restarted.Effective("CROWSNEST_DNS_RESOLVER"); got != "9.9.9.9:53" {
		t.Fatalf("drift changed effective value: %q", got)
	}
	snap, _ = restarted.Snapshot(ctx)
	if snap.EnvSync.Status != "pending" || len(snap.EnvSync.DriftedKeys) != 1 {
		t.Fatalf("env sync on drift = %#v", snap.EnvSync)
	}
	syncRes, err := restarted.Sync(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if syncRes.EnvSync.Status != "synced" || len(syncRes.Repaired) != 1 || syncRes.Repaired[0] != "CROWSNEST_DNS_RESOLVER" {
		t.Fatalf("sync = %#v", syncRes)
	}
	repaired, _ := os.ReadFile(envFile)
	if !strings.Contains(string(repaired), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53") {
		t.Fatalf("sync did not repair:\n%s", string(repaired))
	}

	// Unset removes the override and managed ENV entry, falling back to ENV/default.
	unset, err := restarted.Unset(ctx, "CROWSNEST_DNS_RESOLVER", Actor{Type: "user", Email: "owner@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if !unset.Removed || unset.EnvSync.Status != "synced" {
		t.Fatalf("unset = %#v", unset)
	}
	if got := restarted.Effective("CROWSNEST_DNS_RESOLVER"); got != "8.8.8.8:53" {
		t.Fatalf("unset resolver = %q, want env fallback", got)
	}
	afterUnset, _ := os.ReadFile(envFile)
	if strings.Contains(string(afterUnset), "CROWSNEST_DNS_RESOLVER") {
		t.Fatalf("unset left managed entry:\n%s", string(afterUnset))
	}
	// Unset a secret that had no env fallback returns to unset state.
	if _, err := restarted.Unset(ctx, "OIDC_CLIENT_SECRET", Actor{Type: "user", Email: "owner@example.com"}); err != nil {
		t.Fatal(err)
	}
	// Removing the OIDC secret while issuer/client remain is rejected by cross-field validation? Unset
	// intentionally removes the override; the remaining pair is reported by validation on read.
	entry, _ = restarted.Get(ctx, "OIDC_CLIENT_SECRET")
	if entry.IsSet || entry.OverrideSet {
		t.Fatalf("unset secret still set: %#v", entry)
	}
	if _, err := restarted.Unset(ctx, "CROWSNEST_NOT_REAL", Actor{Type: "user"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unset unknown error = %v", err)
	}
}

func TestServiceEnvWriteFailureIsReportedAndRetriable(t *testing.T) {
	// A path under a regular file cannot be created, so writeback fails.
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(blocker, "crowsnest.env")
	svc, _ := newTestService(t, map[string]string{}, envFile)
	ctx := context.Background()
	res, err := svc.Set(ctx, map[string]string{"CROWSNEST_LOG_LEVEL": "warn"}, Actor{Type: "user", Email: "o@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.EnvSync.Status != "error" || res.EnvSync.LastError == "" {
		t.Fatalf("failed writeback reported as %#v", res.EnvSync)
	}
	if svc.String("CROWSNEST_LOG_LEVEL") != "warn" {
		t.Fatal("stored override not effective after writeback failure")
	}
	// Fix the path and retry sync.
	fixed := filepath.Join(dir, "crowsnest.env")
	svc.envFile = EnvFile{Path: fixed}
	syncRes, err := svc.Sync(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if syncRes.EnvSync.Status != "synced" || len(syncRes.Repaired) != 1 {
		t.Fatalf("retry sync = %#v", syncRes)
	}
	raw, _ := os.ReadFile(fixed)
	if !strings.Contains(string(raw), "CROWSNEST_LOG_LEVEL=warn") {
		t.Fatalf("repaired env = %s", string(raw))
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := jsonMarshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
