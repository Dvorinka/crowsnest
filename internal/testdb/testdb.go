// Package testdb gives a test its own scratch Postgres database, dropped when
// the test ends. Without DATABASE_URL it fails rather than skips: a skipped
// integration test counts as a failure here.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/migrations"
)

const (
	// templateLockID serializes template DB creation and cloning across parallel test packages.
	templateLockID int64 = 4851026586420725075
	testPoolMax          = 6
)

// New returns a pool on a fresh database migrated to the latest version,
// cloned from a schema-hashed template database to avoid re-running all
// migrations on every test.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL is not set. Run `just db` and copy .env.example to .env, or point it at any Postgres whose role may CREATE DATABASE.")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect to DATABASE_URL: %v", err)
	}

	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockID); err != nil {
		admin.Close(ctx)
		t.Fatalf("acquire template lock: %v", err)
	}
	locked := true
	unlock := func() {
		if !locked {
			return
		}
		locked = false
		_, _ = admin.Exec(ctx, "SELECT pg_advisory_unlock($1)", templateLockID)
	}
	defer unlock()

	tplName := "crowsnest_tpl_" + migrations.SchemaHash()
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, tplName).Scan(&exists); err != nil {
		admin.Close(ctx)
		t.Fatalf("check template database: %v", err)
	}
	if !exists {
		// Other checkouts can still be running against their own schema templates.
		if _, err := admin.Exec(ctx, "CREATE DATABASE "+tplName); err != nil {
			admin.Close(ctx)
			t.Fatalf("create template database %s: %v", tplName, err)
		}
		tplCfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			_, _ = admin.Exec(ctx, "DROP DATABASE "+tplName+" WITH (FORCE)")
			admin.Close(ctx)
			t.Fatal(err)
		}
		tplCfg.ConnConfig.Database = tplName
		tplCfg.MaxConns = 2
		tplPool, err := pgxpool.NewWithConfig(ctx, tplCfg)
		if err != nil {
			_, _ = admin.Exec(ctx, "DROP DATABASE "+tplName+" WITH (FORCE)")
			admin.Close(ctx)
			t.Fatal(err)
		}
		p, err := migrations.Provider(tplPool)
		if err != nil {
			tplPool.Close()
			_, _ = admin.Exec(ctx, "DROP DATABASE "+tplName+" WITH (FORCE)")
			admin.Close(ctx)
			t.Fatal(err)
		}
		if _, err := p.Up(ctx); err != nil {
			_ = p.Close()
			tplPool.Close()
			_, _ = admin.Exec(ctx, "DROP DATABASE "+tplName+" WITH (FORCE)")
			admin.Close(ctx)
			t.Fatalf("migrate template up: %v", err)
		}
		_ = p.Close()
		tplPool.Close()
		if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, tplName); err != nil {
			admin.Close(ctx)
			t.Fatalf("disconnect template backends: %v", err)
		}
	}

	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "crowsnest_test_" + hex.EncodeToString(b) // ours, never user input
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+tplName); err != nil {
		admin.Close(ctx)
		t.Fatalf("clone scratch database from template: %v", err)
	}
	unlock()

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	cfg.MaxConns = testPoolMax
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop scratch database %s: %v", name, err)
		}
		admin.Close(ctx)
	})
	return pool
}

// Empty returns a pool on a fresh database with no migrations applied.
func Empty(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL is not set. Run `just db` and copy .env.example to .env, or point it at any Postgres whose role may CREATE DATABASE.")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect to DATABASE_URL: %v", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "crowsnest_test_" + hex.EncodeToString(b) // ours, never user input
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close(ctx)
		t.Fatalf("create scratch database: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	cfg.MaxConns = testPoolMax
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop scratch database %s: %v", name, err)
		}
		admin.Close(ctx)
	})
	return pool
}
