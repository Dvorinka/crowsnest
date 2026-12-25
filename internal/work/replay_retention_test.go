package work

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestPruneReplayBlobsFollowsSessionsRetentionAndKeepsRecent(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'sessions', true, '{}'::jsonb, 7)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true, retention_days = 7`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	blobs := blobstore.Local(dir)
	oldKey := "replays/proj_default/sess-old/c1.json.gz"
	newKey := "replays/proj_default/sess-new/c1.json.gz"
	if err := blobs.Put(ctx, oldKey, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := blobs.Put(ctx, newKey, []byte("new")); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(oldKey)), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st, Blobs: blobs}
	if err := deps.pruneReplayBlobs(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Get(ctx, oldKey); err == nil {
		t.Fatal("old replay chunk survived sessions retention")
	}
	if data, err := blobs.Get(ctx, newKey); err != nil || string(data) != "new" {
		t.Fatalf("recent replay chunk removed: %q (%v)", data, err)
	}
	// Disabling the module falls back to the caller's fallback retention.
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false WHERE project_id='proj_default' AND module='sessions'`); err != nil {
		t.Fatal(err)
	}
	midKey := "replays/proj_default/sess-mid/c1.json.gz"
	if err := blobs.Put(ctx, midKey, []byte("mid")); err != nil {
		t.Fatal(err)
	}
	midTime := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(midKey)), midTime, midTime); err != nil {
		t.Fatal(err)
	}
	if err := deps.pruneReplayBlobs(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Get(ctx, midKey); err != nil {
		t.Fatalf("fallback retention should keep a 10-day chunk: %v", err)
	}
	if err := deps.pruneReplayBlobs(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Get(ctx, midKey); err == nil {
		t.Fatal("fallback 5-day sweep kept a 10-day chunk")
	}
}
