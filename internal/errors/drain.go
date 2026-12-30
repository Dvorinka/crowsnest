package errors

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

// Drainer turns scrubbed Sentry spool records into issues, events and release
// health rows. It is safe to retry: event IDs and session IDs are idempotent.
type Drainer struct {
	Store           *store.Store
	Entities        *entity.Service
	Metrics         *metrics.Store
	Telemetry       telemetry.TelemetryStore
	TelemetryWriter *telemetry.SpoolWriter
	DataDir         string
	Blobs           blobstore.Store
	Log             *slog.Logger

	metricMu    sync.Mutex
	errorCounts map[string]float64
}

func (d *Drainer) blobStore() blobstore.Store {
	if d.Blobs != nil {
		return d.Blobs
	}
	return blobstore.Local(d.DataDir)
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
		seen, err := scoped.ErrorEventRecorded(writeCtx, in.EventID)
		if err != nil {
			return err
		}
		if !seen {
			if mapped, serr := SymbolicateEvent(writeCtx, scoped, d.blobStore(), in.Stacktrace, in.Release); serr == nil {
				in.Stacktrace = mapped
			} else {
				d.log().Warn("source map symbolication failed", "error", serr, "project", rec.ProjectID)
				if fallback, ferr := NewArtifactResolver(writeCtx, d.blobStore(), nil).SymbolicateStacktrace(in.Stacktrace, in.Release); ferr == nil {
					in.Stacktrace = fallback
				}
			}
		}
		issue, created, err := scoped.InsertErrorEvent(writeCtx, in)
		if err != nil {
			return err
		}
		if !seen {
			d.recordErrorMetric(writeCtx, rec.ProjectID, in)
			d.evaluateErrorRulesForEvent(writeCtx, scoped, in, issue, created)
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
		d.evaluateErrorRulesForSession(writeCtx, scoped, sess.Release)
	case "sessions":
		// Aggregated sessions items carry counts without distinct user IDs.
		// They are accepted and retained for release metrics in v1.4-4.
		return nil
	case "check_in":
		return d.processCheckIn(writeCtx, scoped, rec)
	case "attachment":
		return d.processAttachment(writeCtx, scoped, rec)
	case "feedback":
		return d.processFeedback(writeCtx, scoped, rec)
	case "transaction":
		return d.processTransaction(writeCtx, scoped, rec)
	case "log":
		return d.processLog(writeCtx, scoped, rec)
	default:
		// Unsupported or client_report items are accepted and skipped cleanly.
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

// recordErrorMetric writes crowsnest_errors_total by service, environment and
// level for each newly stored event. Metric write failures are logged without
// replaying the already persisted event.
func (d *Drainer) recordErrorMetric(ctx context.Context, projectID string, in store.ErrorEventInput) {
	if d.Metrics == nil {
		return
	}
	tags := map[string]any{}
	if len(in.Tags) > 0 {
		_ = json.Unmarshal(in.Tags, &tags)
	}
	service := firstTag(tags, "service", "service.name", "app")
	if service == "" {
		service = in.Platform
	}
	if service == "" {
		service = "unknown"
	}
	environment := in.Environment
	if environment == "" {
		environment = "unknown"
	}
	level := strings.ToLower(strings.TrimSpace(in.Level))
	if level == "" {
		level = "error"
	}
	at := in.OccurredAt
	if at.IsZero() {
		at = in.ReceivedAt
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	serviceLabel := labelText(service, 120)
	environmentLabel := labelText(environment, 80)
	levelLabel := labelText(level, 32)
	sample := metrics.Sample{
		Labels: []metrics.Label{
			{Name: "__name__", Value: "crowsnest_errors_total"},
			{Name: "service", Value: serviceLabel},
			{Name: "environment", Value: environmentLabel},
			{Name: "level", Value: levelLabel},
		},
		TimestampMS: at.UnixMilli(),
	}
	// crowsnest_errors_total is a standard process counter: each restart starts
	// from zero and Prometheus rate/increase handles the reset.
	counterKey := projectID + "\x00" + serviceLabel + "\x00" + environmentLabel + "\x00" + levelLabel
	d.metricMu.Lock()
	if d.errorCounts == nil {
		d.errorCounts = map[string]float64{}
	}
	d.errorCounts[counterKey]++
	sample.Value = d.errorCounts[counterKey]
	d.metricMu.Unlock()
	meta := []metrics.MetricMetadata{{
		MetricFamilyName: "crowsnest_errors_total", Type: "counter",
		Help: "Error events accepted by crowsnest, by service, environment and level.",
	}}
	if _, err := d.Metrics.WriteSamples(ctx, projectID, []metrics.Sample{sample}, meta); err != nil {
		d.log().Warn("error metric write failed", "error", err, "project", projectID)
	}
}

func firstTag(tags map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := tags[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func labelText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > max {
		s = string(runes[:max])
	}
	if s == "" {
		return "unknown"
	}
	return s
}

func (d *Drainer) log() *slog.Logger {
	if d.Log == nil {
		return slog.Default()
	}
	return d.Log
}
