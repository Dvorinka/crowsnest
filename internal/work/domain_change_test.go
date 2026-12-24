package work

import (
	"context"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestRecordDomainChangeWritesScopedMarker(t *testing.T) {
	ctx := store.WithProject(context.Background(), store.DefaultProjectID)
	pool := testdb.New(t)
	st := store.New(pool)
	domain, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordDomainChange(ctx, st, domain, "dns"); err != nil {
		t.Fatalf("record dns change: %v", err)
	}
	if err := recordDomainChange(ctx, st, domain, "tls"); err != nil {
		t.Fatalf("record tls change: %v", err)
	}
	entID := "ent_dom_" + domain.ID
	changes, err := entity.New(pool).ListChangeEvents(ctx, "", entID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 {
		t.Fatalf("entity %s changes = %d, want 2", entID, len(changes))
	}
	kinds := map[string]bool{}
	for _, c := range changes {
		kinds[c.Kind] = true
		if c.EntityID == nil || *c.EntityID != entID || !strings.Contains(c.Title, domain.Name) {
			t.Fatalf("change = %+v, want entity %s marker for %s", c, entID, domain.Name)
		}
	}
	if !kinds["dns"] || !kinds["tls"] {
		t.Fatalf("change kinds = %v, want dns and tls", kinds)
	}
	// Other projects see none of this project's domain markers.
	otherCtx := store.WithProject(ctx, "proj_other")
	if _, err := pool.Exec(ctx, `INSERT INTO workspace (id, name, slug) VALUES ('ws_other', 'Other', 'other');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_other', 'Other', 'other')`); err != nil {
		t.Fatal(err)
	}
	seen, err := entity.New(pool).ListChangeEvents(otherCtx, "", entID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 {
		t.Fatalf("another project saw %d change events", len(seen))
	}
}

func TestRecordDomainChangeReturnsStoreFailure(t *testing.T) {
	ctx := store.WithProject(context.Background(), store.DefaultProjectID)
	pool := testdb.New(t)
	st := store.New(pool)
	domain, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if err := recordDomainChange(ctx, st, domain, "dns"); err == nil {
		t.Fatal("recordDomainChange with a closed store = nil, want error")
	}
}
