package errors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// SymbolicateEvent resolves one event's stacktrace against the project's
// stored artifact bundles. If artifacts are unavailable the raw stacktrace is
// still marked unmapped; callers should keep the event either way.
func SymbolicateEvent(ctx context.Context, scoped *store.Store, blobs blobstore.Store, stacktrace json.RawMessage, release string) (json.RawMessage, error) {
	if len(stacktrace) == 0 {
		return stacktrace, nil
	}
	artifacts, err := scoped.ListReleaseArtifacts(ctx, "artifact_bundle")
	if err != nil {
		return stacktrace, err
	}
	resolver := NewArtifactResolver(ctx, blobs, artifacts)
	return resolver.SymbolicateStacktrace(stacktrace, release)
}

// ResymbolicateProjectEvents re-runs symbolication for recent events, used
// when an artifact bundle arrives after the error. It updates only events
// whose resolved stacktrace changed and never drops or rewrites raw payload.
func ResymbolicateProjectEvents(ctx context.Context, scoped *store.Store, blobs blobstore.Store, limit int) (int, error) {
	if scoped == nil {
		return 0, store.ErrInvalid
	}
	artifacts, err := scoped.ListReleaseArtifacts(ctx, "artifact_bundle")
	if err != nil {
		return 0, err
	}
	if len(artifacts) == 0 {
		return 0, nil
	}
	resolver := NewArtifactResolver(ctx, blobs, artifacts)
	events, err := scoped.ListSymbolicationEvents(ctx, limit)
	if err != nil {
		return 0, err
	}
	changed := 0
	var firstErr error
	for _, ev := range events {
		updated, err := resolver.SymbolicateStacktrace(ev.Stacktrace, ev.Release)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if bytes.Equal(bytes.TrimSpace(updated), bytes.TrimSpace(ev.Stacktrace)) {
			continue
		}
		if err := scoped.UpdateEventStacktrace(ctx, ev.ID, updated); err != nil && !errors.Is(err, store.ErrNotFound) {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		changed++
	}
	return changed, firstErr
}
