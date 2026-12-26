package work

import (
	"context"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
)

const maxReplayBlobDeletesPerSweep = 1000

// pruneReplayBlobs deletes replay chunks older than each project's effective
// sessions retention window. It is bounded to one thousand deletions per sweep
// and leaves stores that cannot report modification times untouched.
func (d Deps) pruneReplayBlobs(ctx context.Context, fallbackDays int) error {
	if d.Blobs == nil || d.Store == nil {
		return nil
	}
	aged, ok := d.Blobs.(blobstore.AgedStore)
	if !ok {
		return nil
	}
	policies, err := d.Store.ProjectRetentionDays(ctx, "sessions", fallbackDays)
	if err != nil {
		return err
	}
	objects, err := aged.ListModified(ctx, "replays/")
	if err != nil {
		return err
	}
	if len(objects) == 0 {
		return nil
	}
	now := time.Now().UTC()
	deleted := 0
	for _, obj := range objects {
		if deleted >= maxReplayBlobDeletesPerSweep {
			break
		}
		if strings.HasPrefix(strings.TrimPrefix(obj.Key, "replays/"), ".") {
			continue
		}
		rest := strings.TrimPrefix(obj.Key, "replays/")
		projectID, _, ok := strings.Cut(rest, "/")
		if !ok || projectID == "" {
			continue
		}
		days, ok := policies[projectID]
		if !ok {
			days = fallbackDays
		}
		if days < 1 {
			days = fallbackDays
		}
		if obj.Modified.IsZero() {
			continue
		}
		if obj.Modified.Before(now.Add(-time.Duration(days) * 24 * time.Hour)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := d.Blobs.Delete(ctx, obj.Key); err != nil {
				return err
			}
			deleted++
		}
	}
	return nil
}
