package entity

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestEntityLifecycleAndProjectIsolation(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'ws-b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'proj-b')`); err != nil {
		t.Fatal(err)
	}
	svc := New(pool)

	// Missing project fails closed.
	if _, err := svc.UpsertEntity(context.Background(), "", "service", "api", "API", nil); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("missing project error = %v, want ErrInvalid", err)
	}

	ctxA := store.WithProject(ctx, store.DefaultProjectID)
	ctxB := store.WithProject(ctx, "proj_b")

	apiA, err := svc.UpsertEntity(ctxA, "", "service", "api", "API A", json.RawMessage(`{"tier":"core"}`))
	if err != nil {
		t.Fatal(err)
	}
	domA, err := svc.UpsertEntity(ctxA, "", "domain", "a.example", "a.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Cached hit within debounce window returns same ID.
	domAAgain, err := svc.UpsertEntity(ctxA, "", "domain", "a.example", "a.example", nil)
	if err != nil || domAAgain.ID != domA.ID {
		t.Fatalf("expected cached entity id %s, got %+v err=%v", domA.ID, domAAgain, err)
	}

	domB, err := svc.UpsertEntity(ctxB, "", "domain", "b.example", "b.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.LinkEntities(ctxA, domA.ID, apiA.ID, "serves", "test"); err != nil {
		t.Fatal(err)
	}
	// Cross-project link must fail closed.
	if err := svc.LinkEntities(ctxA, domA.ID, domB.ID, "serves", "test"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-project link error = %v, want ErrNotFound", err)
	}
	// Cross-project read returns ErrNotFound.
	if _, err := svc.GetEntity(ctxA, domB.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-project get error = %v, want ErrNotFound", err)
	}
	// Record change event in A; invisible in B.
	ce, err := svc.RecordChangeEvent(ctxA, ChangeInput{
		EntityID: &apiA.ID, Kind: "deploy", Title: "Deploy v1.2.3", Version: "1.2.3", Environment: "production",
	})
	if err != nil {
		t.Fatal(err)
	}
	listA, err := svc.ListChangeEvents(ctxA, "production", apiA.ID, 10)
	if err != nil || len(listA) != 1 || listA[0].ID != ce.ID {
		t.Fatalf("project A changes = %+v err=%v", listA, err)
	}
	listB, err := svc.ListChangeEvents(ctxB, "", "", 10)
	if err != nil || len(listB) != 0 {
		t.Fatalf("project B changes leaked: %+v err=%v", listB, err)
	}
	// Cross-project change event targeting A's entity fails closed.
	if _, err := svc.RecordChangeEvent(ctxB, ChangeInput{EntityID: &apiA.ID, Kind: "deploy", Title: "Leak"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-project change error = %v, want ErrNotFound", err)
	}
	// SyncDomainService creates a domain->serves->service link inside the project.
	svcEnt, err := svc.SyncDomainService(ctxA, store.Domain{ID: "dom_1", Name: "app.example"}, "app.example", "App Service")
	if err != nil || svcEnt.Kind != "service" {
		t.Fatalf("SyncDomainService = %+v err=%v", svcEnt, err)
	}
	links, err := svc.ListLinksForEntity(ctxA, svcEnt.ID)
	if err != nil || len(links) != 1 || links[0].Kind != "serves" {
		t.Fatalf("serves links = %+v err=%v, want 1 serves link", links, err)
	}
}

func TestDependencyEntityCapFoldsIntoOther(t *testing.T) {
	pool := testdb.New(t)
	svc := New(pool)
	ctx := store.WithProject(context.Background(), store.DefaultProjectID)
	for i := 0; i < DependencyEntityLimit; i++ {
		key := "postgresql:db-" + itoa(i)
		if _, err := svc.ResolveDependencyEntity(ctx, "database", key, "db-"+itoa(i)); err != nil {
			t.Fatalf("upsert %d: %v", i, err)
		}
	}
	overflow, err := svc.ResolveDependencyEntity(ctx, "database", "postgresql:db-overflow", "db-overflow")
	if err != nil {
		t.Fatal(err)
	}
	if overflow.Key != "other:database" || overflow.Name != "other" || overflow.Kind != "database" {
		t.Fatalf("overflow entity = %+v", overflow)
	}
	// Existing distinct targets are still capped and another type gets its own other node.
	queueOther, err := svc.ResolveDependencyEntity(ctx, "queue", "kafka:orders", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if queueOther.Key != "other:queue" || queueOther.Kind != "queue" {
		t.Fatalf("queue overflow = %+v", queueOther)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entities WHERE project_id = $1 AND kind IN ('database','queue','rpc','http')`, store.DefaultProjectID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != DependencyEntityLimit+2 {
		t.Fatalf("dependency entity count = %d, want %d", count, DependencyEntityLimit+2)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}
