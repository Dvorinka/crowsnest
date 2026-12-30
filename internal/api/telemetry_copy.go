package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

type telemetryCopyRequest struct {
	DryRun       bool `json:"dryRun"`
	BatchSize    int  `json:"batchSize"`
	LimitBatches int  `json:"limitBatches"`
}

func (h *handlers) copyTelemetry(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	projectID := projectOf(c)
	if strings.TrimSpace(projectID) == "" {
		fail(c, http.StatusBadRequest, "project_required", "Choose a project before copying telemetry.")
		return
	}
	var req telemetryCopyRequest
	if c.Request.ContentLength != 0 {
		_ = c.ShouldBindJSON(&req)
	}
	if raw := strings.TrimSpace(c.Query("dryRun")); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			req.DryRun = v
		}
	}
	if raw := strings.TrimSpace(c.Query("batchSize")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			req.BatchSize = v
		}
	}
	if raw := strings.TrimSpace(c.Query("limitBatches")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			req.LimitBatches = v
		}
	}
	if req.BatchSize < 0 || req.BatchSize > 5000 {
		fail(c, http.StatusBadRequest, "invalid_batch_size", "Use batchSize between 1 and 5000.")
		return
	}
	if req.LimitBatches < 0 {
		fail(c, http.StatusBadRequest, "invalid_limit_batches", "Use limitBatches 0 or a positive integer.")
		return
	}
	chSvc, ok := h.telemetry.(*telemetry.Service)
	if !ok || chSvc == nil || !chSvc.Enabled() {
		fail(c, http.StatusBadRequest, "clickhouse_not_configured", "ClickHouse is not configured. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up before copying telemetry.")
		return
	}
	if !chSvc.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "clickhouse_unavailable", "ClickHouse is configured but not reachable. Check the connection and migrations, then retry.")
		return
	}
	if h.db == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "PostgreSQL is not available for the telemetry copy source.")
		return
	}
	source, err := telemetry.OpenPostgres(c.Request.Context(), h.db)
	if err != nil || source == nil || !source.Enabled() {
		fail(c, http.StatusServiceUnavailable, "unavailable", "PostgreSQL is not available for the telemetry copy source.")
		return
	}
	res, err := telemetry.CopyPostgresToClickHouse(c.Request.Context(), h.db, source, chSvc, telemetry.CopyOptions{
		ProjectID:    projectID,
		DryRun:       req.DryRun,
		BatchSize:    req.BatchSize,
		LimitBatches: req.LimitBatches,
	})
	if err != nil {
		if errors.Is(err, telemetry.ErrBadQuery) {
			fail(c, http.StatusBadRequest, "invalid_copy_request", err.Error())
			return
		}
		fail(c, http.StatusServiceUnavailable, "telemetry_copy_failed", "Could not copy telemetry to ClickHouse: "+err.Error())
		return
	}
	if h.store != nil && !req.DryRun {
		_ = h.store.QueueEvent(c.Request.Context(), "telemetry.copy", "project", projectID, map[string]any{
			"projectId": projectID,
			"totalRows": res.TotalRows,
			"scope":     "project",
			"actor":     userOf(c).ID,
		})
	}
	c.JSON(http.StatusOK, res)
}
