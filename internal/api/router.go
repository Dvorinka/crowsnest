// Package api is crowsnest's HTTP surface. api/openapi.yaml is the contract:
// every /api/v1 route registered here must exist there.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	openapi "github.com/Dvorinka/crowsnest/api"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	crowsnestmcp "github.com/Dvorinka/crowsnest/internal/mcp"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/webui"
	"github.com/Dvorinka/crowsnest/internal/work"
	"github.com/Dvorinka/crowsnest/migrations"
)

type Deps struct {
	Log            *slog.Logger
	DB             *pgxpool.Pool
	Store          *store.Store
	Queue          *jobs.Queue
	PublicURL      string
	DataDir        string
	ChromiumPath   string
	DNSResolver    string
	AllowPrivate   bool
	SecureCookies  bool
	Version        string
	WorkersRunning int
	WorkersTotal   int
	TrustedProxies []string
	SecretKey      string
	SMTPURL        string
	MMDBASNPath    string
	MMDBCityPath   string
	WebFS          fs.FS
	Probe          *ProbeAPI
}

type handlers struct {
	probes         *ProbeAPI
	log            *slog.Logger
	db             *pgxpool.Pool
	store          *store.Store
	queue          *jobs.Queue
	publicURL      string
	dataDir        string
	chromiumPath   string
	screenshotSlot chan struct{}
	dnsResolver    string
	allowPrivate   bool
	secureCookies  bool
	version        string
	workersRunning int
	workersTotal   int
	secretKey      string
	smtpURL        string
	mmdbASNPath    string
	mmdbCityPath   string
}

func New(d Deps) *gin.Engine {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(d.TrustedProxies); err != nil {
		panic(err)
	}
	r.HandleMethodNotAllowed = true
	r.Use(requestID(), accessLog(d.Log), recovery(d.Log))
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

	if d.Probe == nil {
		d.Probe = NewProbeAPI(context.Background(), d.Store, d.Log, work.Deps{}, "")
	}
	r.GET(probe.ConnectPath, d.Probe.probeConnect)
	h := &handlers{
		probes: d.Probe,
		log:    d.Log, db: d.DB, store: d.Store, queue: d.Queue, publicURL: d.PublicURL, dataDir: d.DataDir,
		chromiumPath: d.ChromiumPath, screenshotSlot: make(chan struct{}, 1),
		dnsResolver: d.DNSResolver, allowPrivate: d.AllowPrivate, secureCookies: d.SecureCookies,
		version: d.Version, workersRunning: d.WorkersRunning, workersTotal: d.WorkersTotal,
		secretKey: d.SecretKey, smtpURL: d.SMTPURL, mmdbASNPath: d.MMDBASNPath, mmdbCityPath: d.MMDBCityPath,
	}
	if h.log == nil {
		h.log = slog.Default()
	}

	r.POST("/api/v1/auth/setup", h.setup)
	r.POST("/api/v1/auth/login", h.login)
	r.GET("/api/v1/auth/state", h.authState)
	r.POST("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/api/v1/push/:token", h.pushHeartbeat)
	r.GET("/api/v1/calendar.ics", h.calendarICS)
	r.GET("/api/v1/public/status/:slug", h.publicStatusPage)
	r.GET("/metrics", h.metricsHandler)
	r.GET("/api/v1/public/badge/status/:slug", h.statusBadge)
	r.GET("/api/v1/public/badge/monitor/:id", h.monitorBadge)
	r.GET("/api/v1/public/badge/expiry/:name", h.domainExpiryBadge)

	v1 := r.Group("/api/v1", h.authenticate)
	v1.POST("/auth/logout", h.logout)
	v1.GET("/me", h.me)
	v1.GET("/users", ownerSession, h.listUsers)
	v1.POST("/users", ownerSession, h.createUser)
	v1.PATCH("/users/:id", ownerSession, h.updateUserRole)
	v1.DELETE("/users/:id", ownerSession, h.deleteUser)
	v1.GET("/bootstrap", need("settings:read"), h.bootstrap)

	v1.GET("/domains", need("domains:read"), h.listDomains)
	v1.POST("/domains", need("domains:write"), h.createDomains)
	v1.GET("/domains/:name", need("domains:read"), h.getDomain)
	v1.GET("/domains/:name/favicon", need("domains:read"), h.getDomainFavicon)
	v1.PATCH("/domains/:name", need("domains:write"), h.updateDomain)
	v1.DELETE("/domains/:name", need("domains:write"), h.archiveDomain)
	v1.POST("/domains/:name/refresh", need("domains:write"), h.refreshDomain)
	v1.POST("/domains/:name/verify", need("domains:write"), h.verifyDomain)
	v1.GET("/domains/:name/subdomains", need("domains:read"), h.listSubdomains)
	v1.POST("/domains/:name/subdomains/discover", need("domains:write"), h.discoverSubdomains)
	v1.DELETE("/domains/:name/subdomains/:subdomain", need("domains:write"), h.deleteSubdomain)
	v1.GET("/domains/:name/screenshots", need("domains:read"), h.listScreenshots)
	v1.POST("/domains/:name/screenshots", need("domains:write"), h.captureScreenshot)
	v1.GET("/domains/:name/screenshots/:shotId", need("domains:read"), h.getScreenshot)
	v1.DELETE("/domains/:name/screenshots/:shotId", need("domains:write"), h.deleteScreenshot)
	v1.GET("/changes", need("domains:read"), h.listChanges)
	v1.GET("/export", need("domains:read"), h.exportData)
	v1.POST("/import/uptime-kuma", need("monitors:write"), h.importKuma)

	v1.GET("/monitors", need("monitors:read"), h.listMonitors)
	v1.POST("/monitors", need("monitors:write"), h.createMonitor)
	v1.GET("/monitors/:id", need("monitors:read"), h.getMonitor)
	v1.PATCH("/monitors/:id", need("monitors:write"), h.updateMonitor)
	v1.DELETE("/monitors/:id", need("monitors:write"), h.deleteMonitor)
	v1.POST("/monitors/:id/check", need("monitors:write"), h.checkMonitorNow)
	v1.POST("/monitors/:id/pause", need("monitors:write"), h.pauseMonitor)
	v1.POST("/monitors/:id/resume", need("monitors:write"), h.resumeMonitor)

	v1.GET("/incidents", need("incidents:read"), h.listIncidents)
	v1.GET("/incidents/:id", need("incidents:read"), h.getIncident)
	v1.POST("/incidents/:id/events", need("incidents:write"), h.addIncidentEvent)

	v1.GET("/calendar", need("calendar:read"), h.getCalendar)
	v1.GET("/maintenance-windows", need("maintenance:read"), h.listMaintenanceWindows)
	v1.POST("/maintenance-windows", need("maintenance:write"), h.createMaintenanceWindow)
	v1.DELETE("/maintenance-windows/:id", need("maintenance:write"), h.deleteMaintenanceWindow)
	v1.GET("/settings", need("settings:read"), h.getSettings)
	v1.PUT("/settings", need("settings:write"), h.updateSettings)

	v1.GET("/notification-channels", need("notifications:read"), h.listNotificationChannels)
	v1.POST("/notification-channels", need("notifications:write"), h.createNotificationChannel)
	v1.PATCH("/notification-channels/:id", need("notifications:write"), h.updateNotificationChannel)
	v1.DELETE("/notification-channels/:id", need("notifications:write"), h.deleteNotificationChannel)
	v1.POST("/notification-channels/:id/test", need("notifications:write"), h.testNotificationChannel)
	v1.GET("/notification-rules", need("notifications:read"), h.listNotificationRules)
	v1.POST("/notification-rules", need("notifications:write"), h.createNotificationRule)
	v1.PATCH("/notification-rules/:id", need("notifications:write"), h.updateNotificationRule)
	v1.DELETE("/notification-rules/:id", need("notifications:write"), h.deleteNotificationRule)

	v1.GET("/api-keys", need("keys:read"), h.listAPIKeys)
	v1.POST("/api-keys", need("keys:write"), h.createAPIKey)
	v1.DELETE("/api-keys/:id", need("keys:write"), h.revokeAPIKey)

	v1.GET("/status-pages/:slug", need("status:read"), h.getStatusPageConfig)
	v1.PUT("/status-pages/:slug", need("status:write"), h.putStatusPageConfig)

	mcpHandler := gin.WrapH(crowsnestmcp.HTTPHandler(d.Store, d.Version))
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		v1.Handle(method, "/mcp", need("mcp:read"), mcpHandler)
	}

	v1.GET("/probes", need("monitors:read"), d.Probe.listProbes)
	v1.DELETE("/probes/:id", need("monitors:write"), d.Probe.deleteProbe)
	return r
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
