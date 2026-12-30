// Package api is crowsnest's HTTP surface. api/openapi.yaml is the contract:
// every /api/v1 route registered here must exist there.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	openapi "github.com/Dvorinka/crowsnest/api"
	agentproto "github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	crowsnestmcp "github.com/Dvorinka/crowsnest/internal/mcp"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/webui"
	"github.com/Dvorinka/crowsnest/internal/work"
	"github.com/Dvorinka/crowsnest/migrations"
)

type Deps struct {
	Log              *slog.Logger
	DB               *pgxpool.Pool
	Store            *store.Store
	Queue            *jobs.Queue
	PublicURL        string
	DataDir          string
	ChromiumPath     string
	DNSResolver      string
	AllowPrivate     bool
	SecureCookies    bool
	Version          string
	WorkersRunning   int
	WorkersTotal     int
	TrustedProxies   []string
	SecretKey        string
	SMTPURL          string
	MMDBASNPath      string
	MMDBCityPath     string
	WebFS            fs.FS
	Probe            *ProbeAPI
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	Spooler          *EventSpooler
	Telemetry        telemetry.TelemetryStore
	TelemetryWriter  *telemetry.SpoolWriter
	Metrics          *metrics.Store
	Blobs            blobstore.Store
	Settings         *settings.Service
}

type handlers struct {
	probes           *ProbeAPI
	log              *slog.Logger
	db               *pgxpool.Pool
	store            *store.Store
	queue            *jobs.Queue
	publicURL        string
	dataDir          string
	chromiumPath     string
	screenshotSlot   chan struct{}
	dnsResolver      string
	allowPrivate     bool
	secureCookies    bool
	version          string
	workersRunning   int
	workersTotal     int
	secretKey        string
	smtpURL          string
	mmdbASNPath      string
	mmdbCityPath     string
	oidcIssuer       string
	oidcClientID     string
	oidcClientSecret string
	ingest           *ingestGate
	ingestPerf       *ingestPerf
	entities         *entity.Service
	spooler          *EventSpooler
	telemetry        telemetry.TelemetryStore
	telemetryWriter  *telemetry.SpoolWriter
	metrics          *metrics.Store
	blobs            blobstore.Store
	runtimeSettings  *settings.Service
	otlpDelta        *metrics.DeltaConverter
	agentHub         *agentHub
	beszelSigner     *beszelHubSigner
	webFS            fs.FS
	containerBoards  sync.Map
}

// New builds the full API and dashboard engine. Callers that manage a server
// lifecycle should use NewWithClose so the ingest stats flusher stops cleanly.
func New(d Deps) *gin.Engine {
	r, _ := NewWithClose(d)
	return r
}

// NewWithClose builds the full API engine and returns an idempotent shutdown
// hook that stops background ingest accounting work.
func NewWithClose(d Deps) (*gin.Engine, func()) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Blobs == nil {
		d.Blobs = blobstore.Local(d.DataDir)
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(d.TrustedProxies); err != nil {
		panic(err)
	}
	r.HandleMethodNotAllowed = true
	r.Use(requestID(), securityHeaders(), gzipMiddleware(), accessLog(d.Log), recovery(d.Log))
	webFS := d.WebFS
	if webFS == nil {
		sub, err := fs.Sub(webui.FS, "dist")
		if err != nil {
			panic(err)
		}
		webFS = sub
	}
	r.NoRoute(dashboardHandler(webFS))
	r.NoMethod(func(c *gin.Context) {
		fail(c, http.StatusMethodNotAllowed, "method_not_allowed", "This route does not take "+c.Request.Method+".")
	})

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", ready(d))
	r.GET("/openapi.yaml", func(c *gin.Context) { c.Data(http.StatusOK, "application/yaml; charset=utf-8", openapi.YAML) })

	if d.Store != nil {
		d.Store = d.Store.RequireProject()
	}
	if d.Probe != nil {
		if d.Probe.store != nil {
			d.Probe.store = d.Probe.store.RequireProject()
		}
		if d.Probe.deps.Store != nil {
			d.Probe.deps.Store = d.Probe.deps.Store.RequireProject()
		}
	}
	if d.Probe == nil {
		d.Probe = NewProbeAPI(context.Background(), d.Store, d.Log, work.Deps{}, "")
	}
	r.GET(probe.ConnectPath, d.Probe.probeConnect)
	rt := d.Settings
	if rt == nil {
		var rtStore settings.Store
		if d.Store != nil {
			rtStore = d.Store
		}
		rt = settings.New(settings.Config{Store: rtStore, SecretKey: d.SecretKey, DataDir: d.DataDir, Env: os.Getenv})
	}
	if err := rt.Refresh(context.Background()); err != nil && d.Log != nil {
		d.Log.Warn("runtime settings unavailable at startup", "error", err)
	}
	h := &handlers{
		probes: d.Probe,
		log:    d.Log, db: d.DB, store: d.Store, queue: d.Queue, publicURL: d.PublicURL, dataDir: d.DataDir,
		chromiumPath: d.ChromiumPath, screenshotSlot: make(chan struct{}, 1),
		dnsResolver: d.DNSResolver, allowPrivate: d.AllowPrivate, secureCookies: d.SecureCookies,
		version: d.Version, workersRunning: d.WorkersRunning, workersTotal: d.WorkersTotal,
		secretKey: d.SecretKey, smtpURL: d.SMTPURL, mmdbASNPath: d.MMDBASNPath, mmdbCityPath: d.MMDBCityPath,
		oidcIssuer: d.OIDCIssuer, oidcClientID: d.OIDCClientID, oidcClientSecret: d.OIDCClientSecret,
		ingest: newIngestGate(), ingestPerf: newIngestPerf(d.Store), spooler: d.Spooler, telemetry: d.Telemetry, telemetryWriter: d.TelemetryWriter, metrics: d.Metrics, blobs: d.Blobs, runtimeSettings: rt, otlpDelta: metrics.NewDeltaConverter(), agentHub: newAgentHub(), beszelSigner: newBeszelHubSigner(d.DataDir), webFS: webFS,
	}
	r.GET(agentproto.ConnectPath, h.connectAgent)
	r.GET(agentproto.BeszelConnectPath, h.connectBeszelAgent)
	if d.DB != nil {
		h.entities = entity.New(d.DB)
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.beszelSigner != nil {
		if _, err := h.beszelSigner.Signer(); err != nil {
			h.log.Warn("beszel hub signer unavailable", "error", err)
		}
	}

	sentryCLI := r.Group("/api/0", h.authenticate)
	sentryCLI.GET("/organizations/:org/chunk-upload/", h.sentryChunkUploadInfo)
	sentryCLI.GET("/organizations/:org/chunk-upload", h.sentryChunkUploadInfo)
	sentryCLI.POST("/chunk-upload/", h.sentryChunkUpload)
	sentryCLI.POST("/chunk-upload", h.sentryChunkUpload)
	sentryCLI.POST("/organizations/:org/artifactbundle/assemble/", h.sentryAssembleArtifactBundle)
	sentryCLI.POST("/organizations/:org/artifactbundle/assemble", h.sentryAssembleArtifactBundle)

	r.POST("/api/v1/auth/setup", h.setup)
	r.POST("/api/v1/auth/login", h.login)
	r.GET("/api/v1/auth/state", h.authState)
	r.GET("/api/v1/auth/oidc/start", h.oidcStart)
	r.GET("/api/v1/auth/oidc/callback", h.oidcCallback)
	r.POST("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/ack/:token", h.ackPageGET)
	r.POST("/ack/:token", h.ackPagePOST)
	r.POST("/api/push/:token", h.pushHeartbeat)
	r.GET("/api/push/:token", h.pushHeartbeat)
	r.GET("/api/v1/calendar.ics", h.calendarICS)
	r.GET("/api/v1/public/status/:slug", h.publicStatusPage)
	r.POST("/api/v1/public/status/:slug/unlock", h.unlockStatusPage)
	r.POST("/api/v1/public/status/:slug/subscribe", h.subscribeStatusPage)
	r.GET("/api/v1/public/status/:slug/confirm", h.confirmStatusPageSubscriber)
	r.GET("/api/v1/public/status/:slug/unsubscribe", h.unsubscribeStatusPage)
	r.GET("/metrics", h.metricsHandler)
	r.GET("/api/v1/public/badge/status/:slug", h.statusBadge)
	r.GET("/api/v1/public/badge/monitor/:id", h.monitorBadge)
	r.GET("/api/v1/public/badge/expiry/:name", h.domainExpiryBadge)

	// Public read-only dashboard share routes authenticate by share token only.
	r.GET("/api/v1/share/dashboards/:token", h.getPublicDashboardShare)
	r.GET("/api/v1/share/dashboards/:token/data", h.getPublicDashboardShareData)
	// Public Inbox intake: browser snippet, ingest-key reports and email webhook.
	r.GET("/api/v1/snippet.js", h.inboxSnippet)
	r.GET("/snippet.js", h.inboxSnippet)
	r.POST("/api/v1/ingest/reports", h.ingestInboxReport)
	r.OPTIONS("/api/v1/ingest/reports", func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Crowsnest-Ingest-Key")
		c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
		c.Status(http.StatusNoContent)
	})
	r.POST("/api/v1/ingest/email/:provider", h.ingestInboxEmail)
	v1 := r.Group("/api/v1", h.authenticate, h.resolveTenancy)
	v1.Use(etagMiddleware())
	v1.Use(h.auditAgentWrites())
	v1.POST("/auth/logout", h.logout)
	v1.GET("/me", h.me)
	v1.PATCH("/me/oidc", h.patchMyOIDC)
	v1.GET("/me/preferences", h.getPreferences)
	v1.PUT("/me/preferences", h.putPreferences)
	v1.GET("/users", ownerSession, h.listUsers)
	v1.POST("/users", ownerSession, h.createUser)
	v1.PATCH("/users/:id", ownerSession, h.updateUserRole)
	v1.DELETE("/users/:id", ownerSession, h.deleteUser)
	v1.GET("/bootstrap", need("settings:read"), h.bootstrap)
	v1.GET("/health", needAny("monitors:read", "hosts:read", "domains:read"), h.getHealth)
	v1.POST("/setup/cover", h.setupCover)

	v1.GET("/domains", need("domains:read"), h.requireModule("domains"), h.listDomains)
	v1.POST("/domains", need("domains:write"), h.requireModule("domains"), h.createDomains)
	v1.GET("/domains/:name", need("domains:read"), h.requireModule("domains"), h.getDomain)
	v1.GET("/domains/:name/favicon", need("domains:read"), h.requireModule("domains"), h.getDomainFavicon)
	v1.PATCH("/domains/:name", need("domains:write"), h.requireModule("domains"), h.updateDomain)
	v1.DELETE("/domains/:name", need("domains:write"), h.requireModule("domains"), h.archiveDomain)
	v1.POST("/domains/:name/refresh", need("domains:write"), h.requireModule("domains"), h.refreshDomain)
	v1.POST("/domains/:name/verify", need("domains:write"), h.requireModule("domains"), h.verifyDomain)
	v1.GET("/domains/:name/subdomains", need("domains:read"), h.requireModule("domains"), h.listSubdomains)
	v1.POST("/domains/:name/subdomains/discover", need("domains:write"), h.requireModule("domains"), h.discoverSubdomains)
	v1.DELETE("/domains/:name/subdomains/:subdomain", need("domains:write"), h.requireModule("domains"), h.deleteSubdomain)
	v1.GET("/domains/:name/screenshots", need("domains:read"), h.requireModule("domains"), h.listScreenshots)
	v1.POST("/domains/:name/screenshots", need("domains:write"), h.requireModule("domains"), h.captureScreenshot)
	v1.GET("/domains/:name/screenshots/:shotId", need("domains:read"), h.requireModule("domains"), h.getScreenshot)
	v1.DELETE("/domains/:name/screenshots/:shotId", need("domains:write"), h.requireModule("domains"), h.deleteScreenshot)
	v1.GET("/changes", need("domains:read"), h.requireModule("domains"), h.listChanges)
	v1.GET("/export", need("domains:read"), h.requireModule("domains"), h.exportData)
	v1.POST("/import/uptime-kuma", need("monitors:write"), h.requireModule("uptime"), h.importKuma)

	v1.GET("/monitors", need("monitors:read"), h.requireModule("uptime"), h.listMonitors)
	v1.POST("/monitors", need("monitors:write"), h.requireModule("uptime"), h.createMonitor)
	v1.GET("/monitors/:id", need("monitors:read"), h.requireModule("uptime"), h.getMonitor)
	v1.PATCH("/monitors/:id", need("monitors:write"), h.requireModule("uptime"), h.updateMonitor)
	v1.DELETE("/monitors/:id", need("monitors:write"), h.requireModule("uptime"), h.deleteMonitor)
	v1.POST("/monitors/:id/check", need("monitors:write"), h.requireModule("uptime"), h.checkMonitorNow)
	v1.POST("/monitors/:id/pause", need("monitors:write"), h.requireModule("uptime"), h.pauseMonitor)
	v1.POST("/monitors/:id/resume", need("monitors:write"), h.requireModule("uptime"), h.resumeMonitor)

	v1.GET("/incidents", need("incidents:read"), h.requireModule("uptime"), h.listIncidents)
	v1.GET("/incidents/:id", need("incidents:read"), h.requireModule("uptime"), h.getIncident)
	v1.GET("/incidents/:id/sightline", need("incidents:read"), h.requireModule("uptime"), h.getIncidentSightline)
	v1.POST("/incidents/:id/events", need("incidents:write"), h.requireModule("uptime"), h.addIncidentEvent)
	v1.POST("/incidents/:id/acknowledge", need("incidents:write"), h.requireModule("uptime"), h.acknowledgeIncident)
	v1.POST("/incidents/:id/resolve", need("incidents:write"), h.requireModule("uptime"), h.resolveIncidentManual)

	v1.GET("/silences", need("notifications:read"), h.listSilences)
	v1.POST("/silences", need("notifications:write"), h.createSilence)
	v1.DELETE("/silences/:id", need("notifications:write"), h.expireSilence)
	v1.GET("/oncall/schedules", need("notifications:read"), h.listOnCallSchedules)
	v1.POST("/oncall/schedules", need("notifications:write"), h.createOnCallSchedule)
	v1.DELETE("/oncall/schedules/:id", need("notifications:write"), h.deleteOnCallSchedule)
	v1.POST("/oncall/schedules/:id/overrides", need("notifications:write"), h.createOnCallOverride)
	v1.DELETE("/oncall/schedules/:id/overrides/:overrideId", need("notifications:write"), h.deleteOnCallOverride)
	v1.GET("/oncall/current", need("notifications:read"), h.getOnCallCurrent)
	v1.GET("/oncall/ical", need("notifications:read"), h.getOnCallICal)
	v1.POST("/oncall/import", need("notifications:write"), h.importOnCallSchedule)
	v1.GET("/escalation-policies", need("notifications:read"), h.listEscalationPolicies)
	v1.POST("/escalation-policies", need("notifications:write"), h.createEscalationPolicy)
	v1.DELETE("/escalation-policies/:id", need("notifications:write"), h.deleteEscalationPolicy)

	v1.GET("/alert-rules", need("notifications:read"), h.listAlertRules)
	v1.POST("/alert-rules", need("notifications:write"), h.createAlertRule)
	v1.POST("/alert-rules/preview", need("notifications:read"), h.previewAlertRule)
	v1.PATCH("/alert-rules/:id", need("notifications:write"), h.updateAlertRule)
	v1.DELETE("/alert-rules/:id", need("notifications:write"), h.deleteAlertRule)
	v1.POST("/alert-rules/:id/evaluate", need("notifications:write"), h.evaluateAlertRule)
	v1.GET("/alerts", need("notifications:read"), h.listAlerts)

	v1.GET("/calendar", need("calendar:read"), h.requireModule("uptime"), h.getCalendar)
	v1.GET("/maintenance-windows", need("maintenance:read"), h.requireModule("uptime"), h.listMaintenanceWindows)
	v1.POST("/maintenance-windows", need("maintenance:write"), h.requireModule("uptime"), h.createMaintenanceWindow)
	v1.DELETE("/maintenance-windows/:id", need("maintenance:write"), h.requireModule("uptime"), h.deleteMaintenanceWindow)
	v1.GET("/settings", need("settings:read"), h.getSettings)
	v1.PUT("/settings", need("settings:write"), h.updateSettings)
	v1.GET("/settings/schema", need("settings:read"), h.getRuntimeSettingsSchema)
	v1.GET("/settings/runtime", need("settings:read"), h.listRuntimeSettings)
	v1.GET("/settings/runtime/:key", need("settings:read"), h.getRuntimeSetting)
	v1.PATCH("/settings/runtime", need("settings:write"), h.updateRuntimeSettings)
	v1.DELETE("/settings/runtime/:key", need("settings:write"), h.unsetRuntimeSetting)
	v1.POST("/settings/runtime/sync", need("settings:write"), h.syncRuntimeSettings)
	v1.GET("/settings/diff", need("settings:read"), h.diffRuntimeSettings)

	v1.GET("/notification-channels", need("notifications:read"), h.listNotificationChannels)
	v1.POST("/notification-channels", need("notifications:write"), h.createNotificationChannel)
	v1.POST("/notification-channels/:id/test", need("notifications:write"), h.testNotificationChannel)
	v1.PATCH("/notification-channels/:id", need("notifications:write"), h.updateNotificationChannel)
	v1.DELETE("/notification-channels/:id", need("notifications:write"), h.deleteNotificationChannel)
	v1.GET("/webpush/vapid-key", need("notifications:read"), h.getWebPushVapidKey)
	v1.GET("/webpush/subscriptions", need("notifications:read"), h.listWebPushSubscriptions)
	v1.POST("/webpush/subscriptions", need("notifications:read"), h.createWebPushSubscription)
	v1.DELETE("/webpush/subscriptions/:id", need("notifications:read"), h.deleteWebPushSubscription)

	v1.GET("/notification-rules", need("notifications:read"), h.listNotificationRules)
	v1.POST("/notification-rules", need("notifications:write"), h.createNotificationRule)
	v1.PATCH("/notification-rules/:id", need("notifications:write"), h.updateNotificationRule)
	v1.DELETE("/notification-rules/:id", need("notifications:write"), h.deleteNotificationRule)

	v1.GET("/api-keys", need("keys:read"), h.listAPIKeys)
	v1.POST("/api-keys", need("keys:write"), h.createAPIKey)
	v1.DELETE("/api-keys/:id", need("keys:write"), h.revokeAPIKey)

	v1.GET("/status-pages", need("status:read"), h.requireModule("status_pages"), h.listStatusPages)
	v1.GET("/status-pages/:slug", need("status:read"), h.requireModule("status_pages"), h.getStatusPageConfig)
	v1.PUT("/status-pages/:slug", need("status:write"), h.requireModule("status_pages"), h.putStatusPageConfig)
	v1.GET("/status-pages/:slug/subscribers", need("status:read"), h.requireModule("status_pages"), h.listStatusPageSubscribers)
	v1.DELETE("/status-pages/:slug/subscribers/:id", need("status:write"), h.requireModule("status_pages"), h.deleteStatusPageSubscriber)

	v1.GET("/entities", need("monitors:read"), h.listEntities)
	v1.GET("/service-map", need("traces:read"), h.requireModule("traces"), h.getServiceMap)
	v1.GET("/traces", need("traces:read"), h.requireModule("traces"), h.listTraces)
	v1.GET("/traces/:traceId", need("traces:read"), h.requireModule("traces"), h.getTrace)
	v1.GET("/logs", need("logs:read"), h.requireModule("logs"), h.listLogs)
	v1.GET("/logs/tail", need("logs:read"), h.requireModule("logs"), h.tailLogs)
	v1.GET("/cloudflare/connection", need("domains:read"), h.requireModule("domains"), h.getCloudflareConnection)
	v1.PUT("/cloudflare/connection", need("domains:write"), h.requireModule("domains"), h.putCloudflareConnection)
	v1.DELETE("/cloudflare/connection", need("domains:write"), h.requireModule("domains"), h.deleteCloudflareConnection)
	v1.GET("/cloudflare/zones", need("domains:read"), h.requireModule("domains"), h.listCloudflareZones)
	v1.POST("/cloudflare/import", need("domains:write"), h.requireModule("domains"), h.importCloudflareZones)
	v1.GET("/telemetry/status", need("settings:read"), h.getTelemetryStatus)
	v1.POST("/telemetry/prune", need("settings:write"), h.pruneTelemetry)
	v1.POST("/telemetry/copy", need("settings:write"), h.copyTelemetry)
	v1.POST("/telemetry/sql", need("settings:write"), h.runTelemetrySQL)
	v1.GET("/telemetry/sql/audit", need("settings:read"), h.listTelemetrySQLAudit)
	v1.GET("/query-rules", need("monitors:read"), h.listQueryRules)
	v1.POST("/query-rules", need("monitors:write"), h.createQueryRule)
	v1.PATCH("/query-rules/:id", need("monitors:write"), h.updateQueryRule)
	v1.DELETE("/query-rules/:id", need("monitors:write"), h.deleteQueryRule)
	v1.POST("/query-rules/:id/evaluate", need("monitors:write"), h.evaluateQueryRuleNow)
	v1.GET("/entities/:id", need("monitors:read"), h.getEntity)
	v1.GET("/change-events", need("monitors:read"), h.listChangeEvents)
	v1.POST("/change-events", need("monitors:write"), h.createChangeEvent)
	v1.GET("/change-events/stream", need("monitors:read"), h.streamChangeEvents)

	v1.GET("/hosts", need("hosts:read"), h.requireModule("hosts"), h.listHosts)
	v1.POST("/hosts", need("hosts:write"), h.requireModule("hosts"), h.createHost)
	v1.GET("/hosts/:id", need("hosts:read"), h.requireModule("hosts"), h.getHost)
	v1.PATCH("/hosts/:id", need("hosts:write"), h.requireModule("hosts"), h.updateHost)
	v1.DELETE("/hosts/:id", need("hosts:write"), h.requireModule("hosts"), h.deleteHost)
	v1.POST("/hosts/:id/rotate-token", need("hosts:write"), h.requireModule("hosts"), h.rotateHostToken)
	v1.GET("/hosts/containers", need("hosts:read"), h.requireModule("hosts"), h.listHostContainers)
	v1.GET("/hosts/heatmap", need("hosts:read"), h.requireModule("hosts"), h.getHostsHeatmap)
	v1.POST("/hosts/default-alerts", need("hosts:write"), h.requireModule("hosts"), h.installDefaultHostAlerts)

	v1.GET("/proxmox/connections", need("hosts:read"), h.requireModule("hosts"), h.listProxmoxConnections)
	v1.POST("/proxmox/connections", need("hosts:write"), h.requireModule("hosts"), h.createProxmoxConnection)
	v1.GET("/proxmox/connections/:id", need("hosts:read"), h.requireModule("hosts"), h.getProxmoxConnection)
	v1.PATCH("/proxmox/connections/:id", need("hosts:write"), h.requireModule("hosts"), h.updateProxmoxConnection)
	v1.DELETE("/proxmox/connections/:id", need("hosts:write"), h.requireModule("hosts"), h.deleteProxmoxConnection)
	v1.GET("/proxmox/guests", need("hosts:read"), h.requireModule("hosts"), h.listProxmoxGuests)
	v1.POST("/proxmox/connections/:id/check", need("hosts:write"), h.requireModule("hosts"), h.checkProxmoxConnection)
	v1.POST("/proxmox/guests/:id/actions", need("hosts:write"), h.requireModule("hosts"), h.submitProxmoxGuestAction)
	v1.GET("/proxmox/tasks", need("hosts:read"), h.requireModule("hosts"), h.listProxmoxTasks)
	v1.GET("/proxmox/tasks/:id", need("hosts:read"), h.requireModule("hosts"), h.getProxmoxTask)
	v1.GET("/dashboards", need("metrics:read"), h.requireModule("metrics"), h.listDashboards)
	v1.POST("/dashboards", need("metrics:write"), h.requireModule("metrics"), h.createDashboard)
	v1.GET("/dashboards/:id", need("metrics:read"), h.requireModule("metrics"), h.getDashboard)
	v1.PATCH("/dashboards/:id", need("metrics:write"), h.requireModule("metrics"), h.updateDashboard)
	v1.DELETE("/dashboards/:id", need("metrics:write"), h.requireModule("metrics"), h.deleteDashboard)
	v1.POST("/dashboards/:id/panels", need("metrics:write"), h.requireModule("metrics"), h.createDashboardPanel)
	v1.PATCH("/panels/:id", need("metrics:write"), h.requireModule("metrics"), h.updateDashboardPanel)
	v1.DELETE("/panels/:id", need("metrics:write"), h.requireModule("metrics"), h.deleteDashboardPanel)
	v1.GET("/dashboards/:id/shares", need("metrics:read"), h.requireModule("metrics"), h.listDashboardShares)
	v1.POST("/dashboards/:id/shares", need("metrics:write"), h.requireModule("metrics"), h.createDashboardShare)
	v1.DELETE("/shares/:id", need("metrics:write"), h.requireModule("metrics"), h.revokeDashboardShare)
	v1.GET("/dashboard-builtins", need("metrics:read"), h.requireModule("metrics"), h.listBuiltinDashboards)
	v1.POST("/dashboard-builtins/:id", need("metrics:write"), h.requireModule("metrics"), h.applyBuiltinDashboard)
	v1.POST("/dashboards/import/grafana", need("metrics:write"), h.requireModule("metrics"), h.importGrafanaDashboard)
	v1.GET("/projects/:id/conversations", need("monitors:read"), h.requireModule("inbox"), h.listInboxConversations)
	v1.POST("/projects/:id/conversations", need("monitors:write"), h.requireModule("inbox"), h.createInboxConversation)
	v1.POST("/projects/:id/reports", need("monitors:write"), h.requireModule("inbox"), h.submitInboxReport)
	v1.GET("/projects/:id/inbox/misses", need("monitors:read"), h.requireModule("inbox"), h.listInboxMisses)
	v1.GET("/conversations/:id", need("monitors:read"), h.requireModule("inbox"), h.getInboxConversation)
	v1.PATCH("/conversations/:id", need("monitors:write"), h.requireModule("inbox"), h.updateInboxConversation)
	v1.POST("/conversations/:id/messages", need("monitors:write"), h.requireModule("inbox"), h.sendInboxMessage)
	v1.POST("/conversations/:id/links", need("monitors:write"), h.requireModule("inbox"), h.linkInboxConversation)
	v1.GET("/conversations/:id/context", need("monitors:read"), h.requireModule("inbox"), h.getInboxConversationContext)
	v1.GET("/projects/:id/routing-rules", need("monitors:read"), h.requireModule("inbox"), h.listInboxRoutingRules)
	v1.POST("/projects/:id/routing-rules", need("monitors:write"), h.requireModule("inbox"), h.createInboxRoutingRule)
	v1.PATCH("/routing-rules/:id", need("monitors:write"), h.requireModule("inbox"), h.updateInboxRoutingRule)
	v1.DELETE("/routing-rules/:id", need("monitors:write"), h.requireModule("inbox"), h.deleteInboxRoutingRule)
	v1.GET("/projects/:id/reply-targets", need("monitors:read"), h.requireModule("inbox"), h.listInboxReplyTargets)
	v1.POST("/projects/:id/reply-targets", need("monitors:write"), h.requireModule("inbox"), h.createInboxReplyTarget)
	v1.PATCH("/reply-targets/:id", need("monitors:write"), h.requireModule("inbox"), h.updateInboxReplyTarget)
	v1.DELETE("/reply-targets/:id", need("monitors:write"), h.requireModule("inbox"), h.deleteInboxReplyTarget)
	v1.GET("/customers/:id", need("monitors:read"), h.requireModule("inbox"), h.getInboxCustomer)
	v1.GET("/inbox/address", need("monitors:read"), h.requireModule("inbox"), h.getInboxAddress)
	v1.POST("/inbox/address", need("monitors:write"), h.requireModule("inbox"), h.createInboxAddress)

	v1.GET("/error-keys", need("monitors:read"), h.requireModule("issues"), h.listErrorKeys)
	v1.POST("/error-keys", need("monitors:write"), h.requireModule("issues"), h.createErrorKey)
	v1.POST("/error-keys/:id/rotate", need("monitors:write"), h.requireModule("issues"), h.rotateErrorKey)
	v1.PATCH("/error-keys/:id", need("monitors:write"), h.requireModule("issues"), h.updateErrorKey)
	v1.DELETE("/error-keys/:id", need("monitors:write"), h.requireModule("issues"), h.deleteErrorKey)
	v1.GET("/issues", need("monitors:read"), h.requireModule("issues"), h.listIssues)
	v1.GET("/issues/:id", need("monitors:read"), h.requireModule("issues"), h.getIssue)
	v1.PATCH("/issues/:id", need("monitors:write"), h.requireModule("issues"), h.updateIssue)
	v1.GET("/issues/:id/events", need("monitors:read"), h.requireModule("issues"), h.listIssueEvents)
	v1.GET("/issues/:id/attachments", need("monitors:read"), h.requireModule("issues"), h.listIssueAttachments)
	v1.GET("/attachments/:id", need("monitors:read"), h.requireModule("issues"), h.downloadErrorAttachment)
	v1.GET("/releases", need("monitors:read"), h.requireModule("issues"), h.listReleases)
	v1.GET("/error-rules", need("monitors:read"), h.requireModule("issues"), h.listErrorRules)
	v1.POST("/error-rules", need("monitors:write"), h.requireModule("issues"), h.createErrorRule)
	v1.PATCH("/error-rules/:id", need("monitors:write"), h.requireModule("issues"), h.updateErrorRule)
	v1.DELETE("/error-rules/:id", need("monitors:write"), h.requireModule("issues"), h.deleteErrorRule)

	mcpHandler := func(c *gin.Context) {
		access := crowsnestmcp.Access{Read: true}
		requested := strings.TrimSpace(c.GetHeader("X-Crowsnest-Project"))
		if requested == "" {
			requested = strings.TrimSpace(c.Query("project"))
		}
		if key, ok := apiKeyOf(c); ok {
			role := workspaceRoleOf(c)
			access.IsAPIKey = true
			access.Scopes = append([]string(nil), key.Scopes...)
			access.Read = scopeAllowed(key.Scopes, "mcp:read")
			access.Write = scopeExplicitlyAllowed(key.Scopes, "mcp:write") && (role == "owner" || role == "admin" || role == "member")
			access.Actor = store.MCPWriteActor{Type: "api_key", ID: key.ID, UserID: key.UserID}
			access.ProjectPinned = key.ProjectID != "" || requested != ""
			if !access.Read && !access.Write {
				fail(c, http.StatusForbidden, "missing_scope", "This API key lacks an allowed MCP scope.")
				return
			}
		} else {
			// Cookie sessions stay read-only. Bearer writes use only the scopes
			// authenticated above; client headers cannot grant them.
			access.Write = false
			access.ProjectPinned = requested != ""
		}
		if h.metrics != nil {
			access.Metrics = h.metrics
		}
		if h.telemetry != nil {
			access.Telemetry = h.telemetry
		}
		access.PublicURL = h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL)
		access.Settings = h.runtimeSettings
		access.UserID = userOf(c).ID
		access.UserRole = userOf(c).Role
		access.WorkspaceRole = workspaceRoleOf(c)
		access.WorkspaceID = workspaceOf(c)
		access.ProjectID = projectOf(c)
		if modules, err := h.store.ListProjectModules(c.Request.Context()); err == nil {
			access.Modules = make(map[string]bool, len(modules))
			for _, m := range modules {
				access.Modules[m.Module] = m.Enabled
			}
		}
		crowsnestmcp.HTTPHandlerWithAccess(d.Store, d.Version, access).ServeHTTP(c.Writer, c.Request)
	}
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		v1.Handle(method, "/mcp", needAny("mcp:read", "mcp:write"), mcpHandler)
	}

	r.POST("/api/v1/write", h.ingestPrometheusRemoteWrite)
	r.POST("/otlp/v1/metrics", h.ingestOTLPMetrics)
	r.POST("/otlp/v1/traces", h.ingestOTLPTraces)
	r.POST("/otlp/v1/logs", h.ingestOTLPLogs)
	r.POST("/loki/api/v1/push", h.ingestLokiPush)
	v1.GET("/query", need("metrics:read"), h.requireModule("metrics"), h.promQuery)
	v1.POST("/query", need("metrics:read"), h.requireModule("metrics"), h.promQuery)
	v1.GET("/query_range", need("metrics:read"), h.requireModule("metrics"), h.promQueryRange)
	v1.POST("/query_range", need("metrics:read"), h.requireModule("metrics"), h.promQueryRange)
	v1.GET("/series", need("metrics:read"), h.requireModule("metrics"), h.promSeries)
	v1.POST("/series", need("metrics:read"), h.requireModule("metrics"), h.promSeries)
	v1.GET("/labels", need("metrics:read"), h.requireModule("metrics"), h.promLabels)
	v1.POST("/labels", need("metrics:read"), h.requireModule("metrics"), h.promLabels)
	v1.GET("/label/:name/values", need("metrics:read"), h.requireModule("metrics"), h.promLabelValues)
	v1.GET("/metadata", need("metrics:read"), h.requireModule("metrics"), h.promMetadata)
	v1.GET("/metrics/cardinality", need("metrics:read"), h.requireModule("metrics"), h.metricsCardinality)
	v1.GET("/metrics/targets", need("metrics:read"), h.requireModule("metrics"), h.listScrapeTargets)
	v1.POST("/metrics/targets", need("metrics:write"), h.requireModule("metrics"), h.createScrapeTarget)
	v1.PATCH("/metrics/targets/:id", need("metrics:write"), h.requireModule("metrics"), h.updateScrapeTarget)
	v1.DELETE("/metrics/targets/:id", need("metrics:write"), h.requireModule("metrics"), h.deleteScrapeTarget)
	v1.POST("/metrics/targets/:id/scrape", need("metrics:write"), h.requireModule("metrics"), h.runScrapeTarget)
	v1.GET("/metrics/discoveries", need("metrics:read"), h.requireModule("metrics"), h.listScrapeDiscoveries)
	v1.POST("/metrics/discoveries", need("metrics:write"), h.requireModule("metrics"), h.createScrapeDiscovery)
	v1.PATCH("/metrics/discoveries/:id", need("metrics:write"), h.requireModule("metrics"), h.updateScrapeDiscovery)
	v1.DELETE("/metrics/discoveries/:id", need("metrics:write"), h.requireModule("metrics"), h.deleteScrapeDiscovery)
	v1.GET("/metrics/alerts", need("metrics:read"), h.requireModule("metrics"), h.listMetricAlertRules)
	v1.POST("/metrics/alerts", need("metrics:write"), h.requireModule("metrics"), h.createMetricAlertRule)
	v1.PATCH("/metrics/alerts/:id", need("metrics:write"), h.requireModule("metrics"), h.updateMetricAlertRule)
	v1.DELETE("/metrics/alerts/:id", need("metrics:write"), h.requireModule("metrics"), h.deleteMetricAlertRule)
	v1.POST("/metrics/alerts/:id/evaluate", need("metrics:write"), h.requireModule("metrics"), h.evaluateMetricAlertRule)
	v1.POST("/import/prometheus", need("metrics:write"), h.requireModule("metrics"), h.importPrometheusYAML)

	r.POST("/api/v1/events", h.ingestNativeRoute)
	v1.GET("/events", need("events:read"), h.listEvents)
	v1.GET("/events/schema", need("events:read"), h.eventSchema)
	v1.POST("/events/query", need("events:read"), h.queryEvents)
	v1.GET("/events/measures", need("events:read"), h.listSavedMeasures)
	v1.POST("/events/measures", need("events:write"), h.createSavedMeasure)
	v1.DELETE("/events/measures/:id", need("events:write"), h.deleteSavedMeasure)
	v1.GET("/events/field-roles", need("events:read"), h.listEventFieldRoles)
	v1.PUT("/events/field-roles/:key", need("events:write"), h.putEventFieldRole)
	v1.GET("/ingest-keys", need("keys:read"), h.listIngestKeys)
	v1.POST("/ingest-keys", need("keys:write"), h.createIngestKey)
	v1.POST("/ingest-keys/:id/rotate", need("keys:write"), h.rotateIngestKey)
	v1.DELETE("/ingest-keys/:id", need("keys:write"), h.revokeIngestKey)
	v1.GET("/ingest-sources", need("events:read"), h.listIngestSources)
	v1.GET("/webhook-mappings", need("events:read"), h.listWebhookMappings)
	v1.POST("/webhook-mappings", need("events:write"), h.createWebhookMapping)
	v1.PATCH("/webhook-mappings/:id", need("events:write"), h.updateWebhookMapping)
	v1.DELETE("/webhook-mappings/:id", need("events:write"), h.deleteWebhookMapping)

	v1.GET("/analytics/overview", need("events:read"), h.requireModule("analytics"), h.analyticsOverview)
	v1.GET("/analytics/trends", need("events:read"), h.requireModule("analytics"), h.analyticsTrends)
	v1.GET("/analytics/funnels", need("events:read"), h.requireModule("analytics"), h.analyticsFunnels)
	v1.GET("/analytics/retention", need("events:read"), h.requireModule("analytics"), h.analyticsRetention)
	v1.GET("/analytics/persons", need("events:read"), h.requireModule("analytics"), h.listAnalyticsPersons)
	v1.GET("/analytics/persons/:id", need("events:read"), h.requireModule("analytics"), h.getAnalyticsPerson)
	v1.POST("/analytics/delete", need("events:write"), h.requireModule("analytics"), h.deleteAnalyticsPerson)
	v1.GET("/privacy/deletions", need("events:read"), h.listDeletionRequests)
	v1.POST("/privacy/deletions", need("events:write"), h.createDeletionRequest)
	v1.GET("/privacy/deletions/:id", need("events:read"), h.getDeletionRequest)
	v1.POST("/privacy/deletions/:id/retry", need("events:write"), h.retryDeletionRequest)
	v1.GET("/admin/audit", need("settings:read"), h.listAdminAudit)
	v1.GET("/sessions", need("events:read"), h.requireModule("sessions"), h.listReplaySessions)
	v1.GET("/sessions/:id", need("events:read"), h.requireModule("sessions"), h.getReplaySession)
	registerIngest(r, h)

	v1.GET("/probes", need("monitors:read"), h.requireModule("uptime"), d.Probe.listProbes)
	v1.DELETE("/probes/:id", need("monitors:write"), h.requireModule("uptime"), d.Probe.deleteProbe)

	v1.GET("/flags", need("flags:read"), h.requireModule("flags"), h.listFlags)
	v1.POST("/flags", need("flags:write"), h.requireModule("flags"), h.createFlag)
	v1.POST("/flags/import", need("flags:write"), h.requireModule("flags"), h.importFlags)
	v1.GET("/flags/:key", need("flags:read"), h.requireModule("flags"), h.getFlag)
	v1.PATCH("/flags/:key", need("flags:write"), h.requireModule("flags"), h.updateFlag)
	v1.DELETE("/flags/:key", need("flags:write"), h.requireModule("flags"), h.deleteFlag)
	v1.GET("/flag-definitions", need("flags:read"), h.requireModule("flags"), h.getFlagDefinitions)
	v1.GET("/experiments", need("flags:read"), h.requireModule("flags"), h.listExperiments)
	v1.POST("/experiments", need("flags:write"), h.requireModule("flags"), h.createExperiment)
	v1.GET("/experiments/:id", need("flags:read"), h.requireModule("flags"), h.getExperiment)
	v1.PATCH("/experiments/:id", need("flags:write"), h.requireModule("flags"), h.updateExperiment)
	v1.DELETE("/experiments/:id", need("flags:write"), h.requireModule("flags"), h.deleteExperiment)
	v1.GET("/experiments/:id/results", need("flags:read"), h.requireModule("flags"), h.getExperimentResults)
	v1.GET("/project-modules", need("monitors:read"), h.listProjectModules)
	v1.PATCH("/project-modules/:module", need("monitors:write"), h.updateProjectModule)

	v1.GET("/workspaces", need("settings:read"), h.listWorkspaces)
	v1.GET("/workspaces/:workspaceId", need("settings:read"), h.getWorkspace)
	v1.GET("/workspaces/:workspaceId/projects", need("settings:read"), h.listProjects)
	v1.POST("/workspaces/:workspaceId/projects", need("settings:write"), h.createProject)
	v1.GET("/projects/:id", need("settings:read"), h.getProject)
	v1.PATCH("/projects/:id", need("settings:write"), h.updateProject)
	v1.DELETE("/projects/:id", need("settings:write"), h.deleteProject)
	return r, func() {
		if h.ingestPerf != nil {
			h.ingestPerf.Stop()
		}
	}
}

// NewIngestOnly builds the reduced HTTP surface for CROWSNEST_ROLES=ingest or
// `crowsnest ingest`. It serves health probes, push heartbeats, and protocol
// ingest endpoints without mounting the control-plane API or dashboard.
func NewIngestOnly(d Deps) *gin.Engine {
	r, _ := NewIngestOnlyWithClose(d)
	return r
}

// NewIngestOnlyWithClose is NewIngestOnly with a shutdown hook for the ingest
// stats flusher.
func NewIngestOnlyWithClose(d Deps) (*gin.Engine, func()) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Blobs == nil {
		d.Blobs = blobstore.Local(d.DataDir)
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(d.TrustedProxies); err != nil {
		panic(err)
	}
	r.HandleMethodNotAllowed = true
	r.Use(requestID(), securityHeaders(), accessLog(d.Log), recovery(d.Log))
	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", ready(d))

	if d.Store != nil {
		d.Store = d.Store.RequireProject()
	}
	h := &handlers{
		log: d.Log, db: d.DB, store: d.Store, queue: d.Queue, dataDir: d.DataDir,
		ingest: newIngestGate(), ingestPerf: newIngestPerf(d.Store), spooler: d.Spooler, telemetry: d.Telemetry, telemetryWriter: d.TelemetryWriter, metrics: d.Metrics, blobs: d.Blobs, runtimeSettings: d.Settings, otlpDelta: metrics.NewDeltaConverter(),
	}
	r.POST("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/ack/:token", h.ackPageGET)
	r.POST("/ack/:token", h.ackPagePOST)
	r.POST("/api/push/:token", h.pushHeartbeat)
	r.GET("/api/push/:token", h.pushHeartbeat)
	registerIngest(r, h)
	r.POST("/api/v1/events", h.ingestNativeRoute)
	r.POST("/api/v1/write", h.ingestPrometheusRemoteWrite)
	r.POST("/otlp/v1/metrics", h.ingestOTLPMetrics)
	r.POST("/otlp/v1/traces", h.ingestOTLPTraces)
	r.POST("/otlp/v1/logs", h.ingestOTLPLogs)
	r.POST("/loki/api/v1/push", h.ingestLokiPush)
	return r, func() {
		if h.ingestPerf != nil {
			h.ingestPerf.Stop()
		}
	}
}

func ready(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := d.DB.Ping(ctx); err != nil {
			fail(c, http.StatusServiceUnavailable, "not_ready", "The database is not reachable.")
			return
		}
		pending, err := migrations.Pending(ctx, d.DB)
		if err != nil || pending {
			fail(c, http.StatusServiceUnavailable, "not_ready", "The database needs migrating: run `crowsnest migrate up`.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	}
}
