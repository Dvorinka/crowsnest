package work

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestJobProjectScopeAndLegacyFallback(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'workspace-b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'project-b');
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
			('dom_a', 'a.example', 'a.example', 'a.example', 'token-a', 'proj_default'),
			('dom_b', 'b.example', 'b.example', 'b.example', 'token-b', 'proj_b')`); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: store.New(pool)}
	scoped, scopedCtx, err := deps.forJobProject(ctx, "proj_b", "ws_b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.Store.DomainByID(scopedCtx, "dom_b"); err != nil {
		t.Fatalf("read project B domain: %v", err)
	}
	if _, err := scoped.Store.DomainByID(scopedCtx, "dom_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-project read error = %v, want ErrNotFound", err)
	}
	if _, _, err := deps.forJobProject(ctx, "proj_b", "ws_default"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("mismatched workspace error = %v, want ErrNotFound", err)
	}
	if _, _, err := deps.forJobProject(ctx, "", "ws_b"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("missing non-default project error = %v, want ErrInvalid", err)
	}
	legacy, legacyCtx, err := deps.forJobProject(ctx, "", "ws_default")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Store.DomainByID(legacyCtx, "dom_a"); err != nil {
		t.Fatalf("legacy default read: %v", err)
	}
	if _, err := legacy.Store.DomainByID(legacyCtx, "dom_b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("legacy cross-project read error = %v, want ErrNotFound", err)
	}
}

func TestQueueClaimRetainsWorkspaceAndProjectPayload(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'workspace-b')`); err != nil {
		t.Fatal(err)
	}
	queue := jobs.NewQueue(pool)
	payload := map[string]any{"domain_id": "dom_b", "project_id": "proj_b"}
	if err := queue.EnqueueForWorkspace(ctx, "ws_b", "domain.refresh", payload, time.Now(), 3); err != nil {
		t.Fatal(err)
	}
	job, err := queue.Claim(ctx, "tenancy-test")
	if err != nil {
		t.Fatal(err)
	}
	if job.WorkspaceID != "ws_b" {
		t.Fatalf("job workspace = %q, want ws_b", job.WorkspaceID)
	}
	var decoded map[string]any
	if err := json.Unmarshal(job.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["project_id"] != "proj_b" || decoded["domain_id"] != "dom_b" {
		t.Fatalf("job payload = %#v", decoded)
	}
}
