package store

import (
	"context"
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestReleaseArtifactsAndProjectResolution(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool).ForProject(DefaultProjectID)
	art, err := st.UpsertReleaseArtifact(ctx, ReleaseArtifact{DebugID: "eaf46137-a73c-5700-b3a1-28d4410c59b4", Release: "test@1.0.0", Path: "sentry-artifacts/proj_default/eaf46137-a73c-5700-b3a1-28d4410c59b4", SizeBytes: 123})
	if err != nil {
		t.Fatal(err)
	}
	if art.ID == "" || art.Kind != "artifact_bundle" || art.ProjectID != DefaultProjectID {
		t.Fatalf("artifact = %+v", art)
	}
	updated, err := st.UpsertReleaseArtifact(ctx, ReleaseArtifact{DebugID: art.DebugID, Release: "test@1.0.1", Path: "new/path", SizeBytes: 456})
	if err != nil || updated.ID != art.ID || updated.Release != "test@1.0.1" || updated.SizeBytes != 456 {
		t.Fatalf("updated artifact = %+v (%v)", updated, err)
	}
	listed, err := st.ListReleaseArtifacts(ctx, "")
	if err != nil || len(listed) != 1 || listed[0].Path != "new/path" {
		t.Fatalf("listed = %+v (%v)", listed, err)
	}
	if _, err := st.UpsertReleaseArtifact(ctx, ReleaseArtifact{DebugID: "", Path: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid artifact err = %v", err)
	}
	if _, err := st.ReleaseArtifactByDebugID(ctx, art.DebugID, "artifact_bundle"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReleaseArtifactByDebugID(ctx, "missing", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing artifact err = %v", err)
	}

	key := APIKey{WorkspaceID: DefaultWorkspaceID, ProjectID: ""}
	resolved, err := st.ResolveArtifactProject(ctx, key, []string{"production-site"})
	if err != nil || resolved.ID != DefaultProjectID || resolved.WorkspaceID != DefaultWorkspaceID {
		t.Fatalf("workspace key resolve = %+v (%v)", resolved, err)
	}
	if _, err := st.ResolveArtifactProject(ctx, key, []string{"proj_default"}); err != nil {
		t.Fatalf("resolve by id: %v", err)
	}
	if _, err := st.ResolveArtifactProject(ctx, key, []string{"missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project err = %v", err)
	}
	projectKey := APIKey{WorkspaceID: DefaultWorkspaceID, ProjectID: DefaultProjectID}
	if p, err := st.ResolveArtifactProject(ctx, projectKey, []string{"production-site"}); err != nil || p.ID != DefaultProjectID {
		t.Fatalf("project key resolve = %+v (%v)", p, err)
	}
	if _, err := st.ResolveArtifactProject(ctx, APIKey{WorkspaceID: "ws_other", ProjectID: DefaultProjectID}, []string{"production-site"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong workspace err = %v", err)
	}
}
