package errors

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestResymbolicateProjectEventsUpdatesWaitingError(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	scoped := store.New(pool).ForProject(store.DefaultProjectID)
	now := time.Now().UTC()
	_, _, err := scoped.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", OccurredAt: now, ReceivedAt: now,
		Level: "error", Release: "test@1.0.0", Environment: "production", Message: "minified boom",
		GroupKey: "exc:minified-boom", GroupingVersion: 1, Title: "TypeError: minified boom", DistinctID: "u1",
		Stacktrace: json.RawMessage(`[{"filename":"assets/min.js","lineno":1,"colno":11,"function":"a","in_app":true}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	blobs := blobstore.Local(dir)
	// No map yet: symbolication marks the raw frame unmapped.
	mapped, err := SymbolicateEvent(ctx, scoped, blobs, json.RawMessage(`[{"filename":"assets/min.js","lineno":1,"colno":11,"function":"a","in_app":true}]`), "test@1.0.0")
	if err != nil || !strings.Contains(string(mapped), `"mapped":false`) || !strings.Contains(string(mapped), "assets/min.js") {
		t.Fatalf("unmapped = %s (%v)", mapped, err)
	}
	events, err := scoped.ListSymbolicationEvents(ctx, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %+v (%v)", events, err)
	}
	if err := scoped.UpdateEventStacktrace(ctx, events[0].ID, mapped); err != nil {
		t.Fatal(err)
	}

	// Upload the artifact bundle and verify the waiting event is updated.
	art, err := SaveArtifactBundle(ctx, blobs, store.DefaultProjectID, "production-site", "test@1.0.0", "c", buildTestBundle(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.UpsertReleaseArtifact(ctx, art); err != nil {
		t.Fatal(err)
	}
	changed, err := ResymbolicateProjectEvents(ctx, scoped, blobs, 50)
	if err != nil || changed != 1 {
		t.Fatalf("resymbolicate changed=%d err=%v", changed, err)
	}
	events, err = scoped.ListSymbolicationEvents(ctx, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events after remap = %+v (%v)", events, err)
	}
	var frames []map[string]any
	if err := json.Unmarshal(events[0].Stacktrace, &frames); err != nil {
		t.Fatal(err)
	}
	if frames[0]["mapped"] != true || frames[0]["filename"] != "src/app.js" || frames[0]["lineno"] != float64(2) || frames[0]["context_line"] != "  const value = b + 1;" {
		t.Fatalf("resymbolicated frame = %#v", frames[0])
	}
}
