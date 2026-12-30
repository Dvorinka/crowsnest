// Package work contains the job handlers behind crowsnest's scheduler.
package work

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

type Deps struct {
	Log          *slog.Logger
	Store        *store.Store
	Queue        *jobs.Queue
	Metrics      *metrics.Store
	DataDir      string
	DNSResolver  string
	AllowPrivate bool
	PublicURL    string
	SecretKey    string
	SMTPURL      string
	Telemetry    telemetry.TelemetryStore
	Blobs        blobstore.Store
	InboxIMAPURL string
	MMDBASN      string
	MMDBCity     string
	ChromiumPath string
	// DisableCRTSH and DisableRDAP switch off optional domain intelligence
	// sources without changing the rest of the lookup pipeline.
	DisableCRTSH bool
	DisableRDAP  bool
	// File and Docker discovery read the server's own machine and stay off
	// unless the operator allow-lists paths through environment config.
	FileSDAllowedRoots     []string
	DockerSDAllowedSockets []string
}

func Handlers(d Deps) map[string]jobs.HandlerFunc {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return map[string]jobs.HandlerFunc{
		"domain.refresh":         d.domainRefresh,
		"subdomain.discover":     d.subdomainDiscover,
		"monitor.check":          d.monitorCheck,
		"notify.drain":           d.notifyDrain,
		"escalation.check":       d.escalationCheck,
		"alerting.evaluate":      d.alertingEvaluate,
		"retention.sweep":        d.retentionSweep,
		"inbox.identify":         d.inboxIdentify,
		"inbox.context":          d.inboxContext,
		"inbox.link":             d.inboxLink,
		"inbox.route":            d.inboxRoute,
		"inbox.notify":           d.inboxNotify,
		"inbox.watch":            d.inboxWatch,
		"inbox.outbox.retry":     d.inboxOutboxRetry,
		"inbox.autoreply":        d.inboxAutoreply,
		"inbox.imap.poll":        d.inboxIMAPPoll,
		"cloudflare.sync":        d.cloudflareSync,
		"statuspage.maintenance": d.statusPageMaintenance,
	}
}

func payloadOf(j jobs.Job, out any) error {
	if err := json.Unmarshal(j.Payload, out); err != nil {
		return fmt.Errorf("decode %s payload: %w", j.Kind, err)
	}
	return nil
}

// forJobProject pins an entity job to its payload's project. Jobs written
// before project propagation have the default workspace and explicitly retain
// proj_default; a non-default workspace without a project is rejected rather
// than guessed.
func (d Deps) forJobProject(ctx context.Context, projectID, workspaceID string) (Deps, context.Context, error) {
	if projectID == "" {
		if workspaceID != "" && workspaceID != store.DefaultWorkspaceID {
			return d, ctx, store.ErrInvalid
		}
		projectID = store.DefaultProjectID
	}
	project, err := d.Store.ProjectByID(ctx, projectID)
	if err != nil {
		return d, ctx, err
	}
	if workspaceID != "" && project.WorkspaceID != workspaceID {
		return d, ctx, store.ErrNotFound
	}
	ctx = store.WithProject(ctx, project.ID)
	ctx = store.WithWorkspace(ctx, project.WorkspaceID)
	d.Store = d.Store.ForProject(project.ID).ForWorkspace(project.WorkspaceID)
	return d, ctx, nil
}

func (d Deps) forWorkspace(ctx context.Context, workspaceID string) (Deps, context.Context, error) {
	if workspaceID == "" {
		// Legacy workspace jobs predate workspace propagation and keep ws_default.
		workspaceID = store.DefaultWorkspaceID
	}
	ctx = store.WithWorkspace(ctx, workspaceID)
	d.Store = d.Store.ForWorkspace(workspaceID)
	return d, ctx, nil
}

func (d Deps) httpClient(timeout time.Duration) *http.Client {
	return safenet.HTTPClient(d.AllowPrivate, timeout)
}
