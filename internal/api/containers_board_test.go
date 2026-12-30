package api

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestFirstContainerDataCreatesContainersReadyBoardOnce(t *testing.T) {
	pool := testdb.New(t)
	ctx := store.WithProject(context.Background(), store.DefaultProjectID)
	st := store.New(pool).ForProject(store.DefaultProjectID).ForWorkspace(store.DefaultWorkspaceID)
	h := &handlers{store: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h.maybeEnsureContainersBoard(ctx, st, store.DefaultProjectID)
	h.maybeEnsureContainersBoard(ctx, st, store.DefaultProjectID)
	boards, err := st.ListDashboards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, b := range boards {
		if b.Name == "Containers" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("Containers dashboards = %d, want 1 (boards=%+v)", count, boards)
	}
}
