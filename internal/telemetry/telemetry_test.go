package telemetry

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/query"
)

func TestDisabledService(t *testing.T) {
	svc, err := Open(context.Background(), Config{})
	if err != nil || svc != nil {
		t.Fatalf("Open empty = %v, %v", svc, err)
	}
	if (*Service)(nil).Enabled() {
		t.Fatal("nil service reported enabled")
	}
	status := (*Service)(nil).Status(context.Background())
	if status.Configured || status.Available {
		t.Fatalf("nil status = %+v", status)
	}
	if _, err := (*Service)(nil).Migrate(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("nil migrate err = %v", err)
	}
}

func TestInvalidURL(t *testing.T) {
	for _, raw := range []string{"http://", "ftp://host/db", "clickhouse://host"} {
		if _, err := Open(context.Background(), Config{URL: raw}); err == nil && raw != "clickhouse://host" {
			t.Fatalf("Open(%q) accepted", raw)
		}
	}
	if _, err := Open(context.Background(), Config{URL: "nonsense"}); err == nil {
		t.Fatal("nonsense URL accepted")
	}
}

func TestUnreachableLeavesServiceUnavailable(t *testing.T) {
	svc, err := Open(context.Background(), Config{URL: "clickhouse://crowsnest:crowsnest@127.0.0.1:1/crowsnest"})
	if err != nil {
		t.Fatalf("unreachable server should not fail Open: %v", err)
	}
	if svc == nil || !svc.Enabled() {
		t.Fatal("configured service not returned")
	}
	defer svc.Close()
	if svc.Available(context.Background()) {
		t.Fatal("unreachable service reported available")
	}
	st := svc.Status(context.Background())
	if !st.Configured || st.Available || st.Error == "" {
		t.Fatalf("status = %+v", st)
	}
	if _, err := svc.Migrate(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("migrate err = %v", err)
	}
}

func TestTrimURL(t *testing.T) {
	got := TrimURL("clickhouse://user:secret@clickhouse:9000/crowsnest")
	if strings.Contains(got, "secret") || !strings.Contains(got, "clickhouse:9000/crowsnest") {
		t.Fatalf("TrimURL = %q", got)
	}
	if TrimURL("") != "" {
		t.Fatal("empty TrimURL")
	}
}

func TestSchemasCompileWithProjectBound(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		schema query.Schema
		input  string
	}{
		{TraceSchema, `service:api kind:server duration>=500ms "deadline"`},
		{LogSchema, `service:api level:error trace:abc123`},
	} {
		compiled, err := query.Compile(tc.input, query.Options{
			Schema: tc.schema, ProjectID: "proj_a", Start: now.Add(-time.Hour), End: now, Limit: 50, Timeout: 5 * time.Second,
		})
		if err != nil {
			t.Fatalf("compile %q: %v", tc.input, err)
		}
		if !strings.Contains(compiled.SQL, "ProjectId = ?") || !strings.Contains(compiled.SQL, "Timestamp >= ?") {
			t.Fatalf("sql missing mandatory scope: %s", compiled.SQL)
		}
		if strings.Contains(compiled.SQL, "api") {
			t.Fatalf("user text leaked into sql: %s", compiled.SQL)
		}
		if compiled.Args[0] != "proj_a" {
			t.Fatalf("project arg = %v", compiled.Args[0])
		}
	}
}
