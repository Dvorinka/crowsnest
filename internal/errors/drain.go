package errors

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// Drainer turns scrubbed Sentry spool records into issues, events and release
// health rows. It is safe to retry: event IDs and session IDs are idempotent.
type Drainer struct {
	Store    *store.Store
	Entities *entity.Service
	Log      *slog.Logger
}

// Process handles one record inside its owning project and workspace.
func (d *Drainer) Process(ctx context.Context, rec SentryRecord) error {
	if d.Store == nil {
		return store.ErrInvalid
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	scoped := d.Store.ForProject(rec.ProjectID)
	if rec.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(rec.WorkspaceID)
	}
	writeCtx := store.WithProject(ctx, rec.ProjectID)
	if rec.WorkspaceID != "" {
		writeCtx = store.WithWorkspace(writeCtx, rec.WorkspaceID)
	}
	switch strings.ToLower(strings.TrimSpace(rec.Kind)) {
	case "event":
		in, err := EventFromPayload(rec.Payload, rec.EventID, rec.ReceivedAt, ScrubConfig{})
		if err != nil {
			d.Log.Warn("error spool event skipped", "error", err, "project", rec.ProjectID)
			return nil
		}
		if _, _, err := scoped.InsertErrorEvent(writeCtx, in); err != nil {
			return err
		}
		if in.Release != "" {
			if _, created, err := scoped.EnsureRelease(writeCtx, in.Release); err != nil {
				return err
			} else if created && d.Entities != nil {
				if _, err := d.Entities.RecordChangeEvent(writeCtx, entity.ChangeInput{
					Kind: "deploy", Title: "Release " + in.Release, Version: in.Release,
					Environment: in.Environment, OccurredAt: &in.OccurredAt,
				}); err != nil {
					d.Log.Warn("record release change event", "error", err, "release", in.Release)
				}
			}
		}
	case "session":
		sess, err := ParseSession(rec.Payload)
		if err != nil {
			d.Log.Warn("error spool session skipped", "error", err, "project", rec.ProjectID)
			return nil
		}
		if sess.Release == "" {
			return nil
		}
		if err := scoped.UpsertReleaseSession(writeCtx, store.ReleaseSession{
			ProjectID: rec.ProjectID, Release: sess.Release, SessionID: sess.SID,
			DistinctID: sess.DID, Environment: sess.Environment, Status: sess.Status,
			Errors: sess.Errors, StartedAt: sess.Started, ReceivedAt: rec.ReceivedAt,
			DurationMS: sess.DurationMS,
		}); err != nil {
			return err
		}
	case "sessions":
		// Aggregated sessions items carry counts without distinct user IDs.
		// They are accepted and retained for release metrics in v1.4-4.
		return nil
	case "check_in":
		return d.processCheckIn(writeCtx, scoped, rec)
	default:
		// transaction, user_report, log and attachment items are accepted by
		// the receiver for later phase slices.
		return nil
	}
	return nil
}

// DrainAll drains every pending record from spool. A handler error stops the
// drain without advancing the spool offset for that record.
func (d *Drainer) DrainAll(ctx context.Context, sp *SentrySpool) (int, error) {
	return sp.Drain(ctx, func(rec SentryRecord) error {
		return d.Process(ctx, rec)
	})
}
