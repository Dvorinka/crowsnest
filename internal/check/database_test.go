package check

import (
	"os"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestDatabaseMonitorPostgres(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Fatal("DATABASE_URL is required for the PostgreSQL integration test")
	}
	t.Setenv("CROWSNEST_MONITOR_POSTGRES_TEST", dsn)
	m := store.Monitor{Type: "postgres", Target: "TEST", TimeoutSeconds: 5}
	d := Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}
	if out := Run(t.Context(), m, d); out.Status != "up" {
		t.Fatalf("PostgreSQL monitor: %+v", out)
	}
}

func TestDatabaseProfileErrorsDoNotExposeDSN(t *testing.T) {
	const secret = "sample-secret-never-returned"
	for _, tc := range []struct {
		kind string
		dsn  string
	}{
		{"postgres", "postgres://probe:" + secret + "@127.0.0.1/test"},
		{"mysql", "probe:" + secret + "@tcp(127.0.0.1:3306)/test"},
		{"redis", "redis://probe:" + secret + "@127.0.0.1:6379"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			env := "CROWSNEST_MONITOR_" + strings.ToUpper(tc.kind) + "_TEST"
			t.Setenv(env, tc.dsn)
			m := store.Monitor{Type: tc.kind, Target: "TEST", TimeoutSeconds: 2}
			out := Run(t.Context(), m, Deps{})
			if out.Status != "down" || out.Error != errDatabaseUnavailable.Error() {
				t.Fatalf("expected a safe connection error, got %+v", out)
			}
			t.Setenv(env, secret+"?bad-dsn")
			out = Run(t.Context(), m, Deps{})
			if out.Status != "down" || strings.Contains(out.Error, secret) {
				t.Fatalf("invalid profile leaked details: %+v", out)
			}
		})
	}
}
