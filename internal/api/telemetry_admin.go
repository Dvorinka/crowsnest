package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/query"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/work"
)

func (h *handlers) getTelemetryStatus(c *gin.Context) {
	ctx := c.Request.Context()
	chStatus := telemetry.Status{Configured: false, Available: false}
	storeStatus := telemetry.Status{Configured: false, Available: false}
	tables := []telemetry.TableStat{}
	roConfigured := false
	var usage telemetry.DiskUsage
	if h.telemetry != nil && h.telemetry.Enabled() {
		storeStatus = h.telemetry.Status(ctx)
		if chSvc, ok := h.telemetry.(*telemetry.Service); ok {
			chStatus = storeStatus
			roConfigured = chSvc.ReadOnlyUserConfigured()
			if chStatus.Available {
				if stats, err := chSvc.StoreStats(ctx); err == nil {
					tables = stats
				}
			}
		}
		if storeStatus.Backend == "" {
			storeStatus.Backend = "clickhouse"
		}
		if storeStatus.Available {
			if du, err := h.telemetry.DiskUsage(ctx); err == nil {
				usage = du
			}
		}
	}
	var pgSize int64
	retentionDays := 90
	if h.store != nil {
		if sz, err := h.store.PostgresSizeBytes(ctx); err == nil {
			pgSize = sz
		}
		if settings, err := h.store.Settings(ctx); err == nil && settings.RetentionDays > 0 {
			retentionDays = settings.RetentionDays
		}
	}
	metricsInfo := gin.H{"configured": h.metrics != nil, "mode": "none", "series": 0, "droppedSeries": 0}
	if h.metrics != nil {
		if h.metrics.IsRemote() {
			metricsInfo["mode"] = "remote"
		} else {
			metricsInfo["mode"] = "embedded"
		}
		if card, err := h.metrics.Cardinality(ctx, projectOf(c), 12); err == nil {
			metricsInfo["mode"] = card.Mode
			metricsInfo["series"] = card.ActiveSeries
			metricsInfo["droppedSeries"] = card.DroppedSeries
		}
	}
	spoolInfo := gin.H{"enabled": false, "pendingBytes": 0, "accepted": 0, "dropped": 0, "drained": 0}
	if st, ok := h.combinedSpoolStats(); ok {
		spoolInfo["enabled"] = true
		spoolInfo["pendingBytes"] = st.PendingBytes
		spoolInfo["accepted"] = st.Accepted
		spoolInfo["dropped"] = st.Dropped
		spoolInfo["drained"] = st.Drained
	}
	metricsMode := "none"
	if h.metrics != nil {
		if h.metrics.IsRemote() {
			metricsMode = "remote"
		} else {
			metricsMode = "embedded"
		}
	}
	deps := []gin.H{
		{"name": "postgres", "category": "external_required", "configured": h.db != nil, "status": map[bool]string{true: "connected", false: "missing"}[h.db != nil], "detail": "Required control-plane database (PostgreSQL 16+)."},
		{"name": "tsdb", "category": map[bool]string{true: "external_optional", false: "self_contained"}[metricsMode == "remote"], "configured": h.metrics != nil, "status": map[bool]string{true: "ready", false: "disabled"}[h.metrics != nil], "detail": "Metrics engine mode: " + metricsMode + "."},
		{"name": "telemetry_store", "category": "self_contained", "configured": storeStatus.Configured, "status": map[bool]string{true: "ready", false: map[bool]string{true: "unavailable", false: "disabled"}[storeStatus.Configured]}[storeStatus.Available], "detail": "Telemetry backend: " + firstNonEmpty(storeStatus.Backend, "none") + " (PostgreSQL by default; ClickHouse is optional)."},
		{"name": "clickhouse", "category": "external_optional", "configured": chStatus.Configured, "status": map[bool]string{true: "connected", false: map[bool]string{true: "unavailable", false: "off"}[chStatus.Configured]}[chStatus.Available], "detail": "Optional high-volume telemetry backend; PostgreSQL serves logs, traces, sessions and analytics by default."},
		{"name": "dns_resolver", "category": "external_optional", "configured": h.settingString("CROWSNEST_DNS_RESOLVER", h.dnsResolver) != "", "status": "ready", "detail": map[bool]string{true: "Custom resolver configured", false: "Default public resolver (1.1.1.1:53); override via CROWSNEST_DNS_RESOLVER"}[h.settingString("CROWSNEST_DNS_RESOLVER", h.dnsResolver) != ""]},
		{"name": "geoip", "category": "self_contained", "configured": h.mmdbASNPath != "" || h.mmdbCityPath != "", "status": map[bool]string{true: "loaded", false: "off"}[h.mmdbASNPath != "" || h.mmdbCityPath != ""], "detail": "Offline MaxMind MMDB files (CROWSNEST_MMDB_ASN / CITY)."},
		{"name": "chromium", "category": "external_optional", "configured": h.settingString("CROWSNEST_CHROMIUM_PATH", h.chromiumPath) != "", "status": map[bool]string{true: "configured", false: "off"}[h.settingString("CROWSNEST_CHROMIUM_PATH", h.chromiumPath) != ""], "detail": "Optional local Chromium binary for domain screenshots."},
		{"name": "smtp", "category": "external_optional", "configured": h.settingString("SMTP_URL", h.smtpURL) != "", "status": map[bool]string{true: "configured", false: "off"}[h.settingString("SMTP_URL", h.smtpURL) != ""], "detail": "Optional outbound email notifications (SMTP_URL)."},
		{"name": "oidc", "category": "external_optional", "configured": h.settingString("OIDC_ISSUER", h.oidcIssuer) != "", "status": map[bool]string{true: "configured", false: "off"}[h.settingString("OIDC_ISSUER", h.oidcIssuer) != ""], "detail": "Optional OIDC SSO; local password auth works without an IdP."},
	}
	c.JSON(http.StatusOK, gin.H{
		"store": gin.H{
			"backend":     storeStatus.Backend,
			"configured":  storeStatus.Configured,
			"available":   storeStatus.Available,
			"error":       storeStatus.Error,
			"tables":      usage.Tables,
			"totalRows":   usage.TotalRows,
			"totalBytes":  usage.TotalBytes,
			"diskCeiling": int64(5 << 30),
		},
		"clickhouse": gin.H{
			"configured":             chStatus.Configured,
			"available":              chStatus.Available,
			"error":                  chStatus.Error,
			"schemaVersion":          chStatus.SchemaVersion,
			"readOnlyUserConfigured": roConfigured,
			"tables":                 tables,
		},
		"postgres":     gin.H{"sizeBytes": pgSize, "retentionDays": retentionDays},
		"metrics":      metricsInfo,
		"spool":        spoolInfo,
		"dependencies": deps,
	})
}

func (h *handlers) pruneTelemetry(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The telemetry store is not available.")
		return
	}
	var req struct {
		Before string `json:"before"`
	}
	_ = c.ShouldBindJSON(&req)
	ctx := c.Request.Context()
	now := time.Now().UTC()
	cutoff := now.AddDate(0, 0, -90)
	if h.store != nil {
		if settings, err := h.store.Settings(ctx); err == nil && settings.RetentionDays > 0 {
			cutoff = now.AddDate(0, 0, -settings.RetentionDays)
		}
	}
	if raw := strings.TrimSpace(req.Before); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_before", "Use an RFC3339 before timestamp.")
			return
		}
		cutoff = parsed.UTC()
	}
	res, err := h.telemetry.DropBefore(ctx, cutoff)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not prune telemetry rows.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"cutoff": cutoff, "deleted": res.TotalDeleted, "result": res})
}

func (h *handlers) combinedSpoolStats() (spool.Stats, bool) {
	var out spool.Stats
	ok := false
	var eventSp *spool.Spool
	if h.spooler != nil {
		out = h.spooler.Stats()
		eventSp = h.spooler.Spool()
		ok = true
	}
	if h.telemetryWriter != nil && h.telemetryWriter.Sp != nil && h.telemetryWriter.Sp != eventSp {
		ts := h.telemetryWriter.Stats()
		out.PendingBytes += ts.PendingBytes
		out.Accepted += ts.Accepted
		out.Dropped += ts.Dropped
		out.Drained += ts.Drained
		out.Segments += ts.Segments
		ok = true
	}
	return out, ok
}

type sqlConsoleRequest struct {
	SQL     string `json:"sql"`
	MaxRows int    `json:"maxRows"`
}

func (h *handlers) runTelemetrySQL(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	chSvc, ok := h.telemetry.(*telemetry.Service)
	if !ok || chSvc == nil || !chSvc.Enabled() || !chSvc.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The SQL console needs the optional ClickHouse telemetry plane. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	var req sqlConsoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a JSON body with sql.")
		return
	}
	sqlPreview := strings.TrimSpace(req.SQL)
	if len(sqlPreview) > 500 {
		sqlPreview = sqlPreview[:500]
	}
	actor := userOf(c)
	projectID := projectOf(c)
	res, err := chSvc.ExecuteReadOnlySQL(c.Request.Context(), req.SQL, req.MaxRows, 10*time.Second)
	status := "ok"
	errMsg := ""
	if err != nil {
		status = "error"
		errMsg = err.Error()
	}
	auditPayload := map[string]any{
		"actorUserId": actor.ID,
		"actorEmail":  actor.Email,
		"projectId":   projectID,
		"sql":         sqlPreview,
		"status":      status,
		"rowCount":    res.RowCount,
		"elapsedMs":   res.ElapsedMS,
	}
	if errMsg != "" {
		auditPayload["error"] = errMsg
	}
	_ = h.store.QueueEvent(c.Request.Context(), "telemetry.sql", "project", projectID, auditPayload)
	if err != nil {
		fail(c, http.StatusBadRequest, "sql_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *handlers) listTelemetrySQLAudit(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	entries, err := h.store.ListSQLAudit(c.Request.Context(), 30)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load SQL audit history.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

type queryRuleInput struct {
	Name          string  `json:"name"`
	Signal        string  `json:"signal"`
	QueryText     string  `json:"queryText"`
	Condition     string  `json:"condition"`
	Threshold     float64 `json:"threshold"`
	WindowSeconds int     `json:"windowSeconds"`
	ForSeconds    int     `json:"forSeconds"`
	Severity      string  `json:"severity"`
	Enabled       *bool   `json:"enabled"`
	ChannelID     *string `json:"channelId"`
}

func validateQueryRule(in queryRuleInput) (string, bool) {
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > 120 {
		return "Enter a rule name up to 120 characters.", false
	}
	if in.Signal != "logs" && in.Signal != "traces" {
		return "Use logs or traces as the signal.", false
	}
	if in.Condition != "count_above" && in.Condition != "count_below" && in.Condition != "absence" {
		return "Use count_above, count_below or absence.", false
	}
	if in.WindowSeconds != 0 && (in.WindowSeconds < 60 || in.WindowSeconds > 86400) {
		return "Use a window between 60 and 86400 seconds.", false
	}
	if in.ForSeconds < 0 || in.ForSeconds > 86400 {
		return "Use a pending duration between 0 and 86400 seconds.", false
	}
	if in.Severity != "" && in.Severity != "info" && in.Severity != "warn" && in.Severity != "critical" {
		return "Use info, warn or critical severity.", false
	}
	schema := telemetry.LogSchema
	if in.Signal == "traces" {
		schema = telemetry.TraceSchema
	}
	now := time.Now().UTC()
	if _, err := query.Compile(in.QueryText, query.Options{
		Schema: schema, ProjectID: "validate", Start: now.Add(-time.Minute), End: now,
	}); err != nil {
		return err.Error(), false
	}
	return "", true
}

func (h *handlers) listQueryRules(c *gin.Context) {
	rules, err := h.store.ListQueryRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list query rules.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}

func (h *handlers) createQueryRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req queryRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the query rule fields as JSON.")
		return
	}
	if msg, ok := validateQueryRule(req); !ok {
		fail(c, http.StatusBadRequest, "invalid_rule", msg)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.WindowSeconds == 0 {
		req.WindowSeconds = 300
	}
	if req.Severity == "" {
		req.Severity = "warn"
	}
	rule, err := h.store.CreateQueryRule(c.Request.Context(), store.QueryRule{
		Name: strings.TrimSpace(req.Name), Signal: req.Signal, QueryText: strings.TrimSpace(req.QueryText),
		Condition: req.Condition, Threshold: req.Threshold, WindowSeconds: req.WindowSeconds,
		ForSeconds: req.ForSeconds, Severity: req.Severity, Enabled: enabled, ChannelID: req.ChannelID,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create query rule.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"rule": rule})
}

func (h *handlers) updateQueryRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	existing, err := h.store.QueryRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Query rule not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load query rule.")
		return
	}
	var patch struct {
		Name          *string  `json:"name"`
		Signal        *string  `json:"signal"`
		QueryText     *string  `json:"queryText"`
		Condition     *string  `json:"condition"`
		Threshold     *float64 `json:"threshold"`
		WindowSeconds *int     `json:"windowSeconds"`
		ForSeconds    *int     `json:"forSeconds"`
		Severity      *string  `json:"severity"`
		Enabled       *bool    `json:"enabled"`
		ChannelID     *string  `json:"channelId"`
	}
	if err := c.ShouldBindJSON(&patch); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the fields to update as JSON.")
		return
	}
	if patch.Name != nil {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Signal != nil {
		existing.Signal = *patch.Signal
	}
	if patch.QueryText != nil {
		existing.QueryText = strings.TrimSpace(*patch.QueryText)
	}
	if patch.Condition != nil {
		existing.Condition = *patch.Condition
	}
	if patch.Threshold != nil {
		existing.Threshold = *patch.Threshold
	}
	if patch.WindowSeconds != nil {
		existing.WindowSeconds = *patch.WindowSeconds
	}
	if patch.ForSeconds != nil {
		existing.ForSeconds = *patch.ForSeconds
	}
	if patch.Severity != nil {
		existing.Severity = *patch.Severity
	}
	if patch.Enabled != nil {
		existing.Enabled = *patch.Enabled
	}
	if patch.ChannelID != nil {
		if *patch.ChannelID == "" {
			existing.ChannelID = nil
		} else {
			existing.ChannelID = patch.ChannelID
		}
	}
	if msg, ok := validateQueryRule(queryRuleInput{
		Name: existing.Name, Signal: existing.Signal, QueryText: existing.QueryText,
		Condition: existing.Condition, Threshold: existing.Threshold,
		WindowSeconds: existing.WindowSeconds, ForSeconds: existing.ForSeconds, Severity: existing.Severity,
	}); !ok {
		fail(c, http.StatusBadRequest, "invalid_rule", msg)
		return
	}
	updated, err := h.store.UpdateQueryRule(c.Request.Context(), existing)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update query rule.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": updated})
}

func (h *handlers) deleteQueryRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.DeleteQueryRule(c.Request.Context(), c.Param("id")); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Query rule not found.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete query rule.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) evaluateQueryRuleNow(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	rule, err := h.store.QueryRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Query rule not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load query rule.")
		return
	}
	updated, err := work.EvaluateQueryRule(c.Request.Context(), work.Deps{
		Store: h.store, Queue: h.queue, Telemetry: h.telemetry, PublicURL: h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), Log: h.log,
	}, rule, time.Now().UTC())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": updated})
}

var _ = json.Marshal
