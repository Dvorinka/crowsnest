package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/ingest/loki"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func (h *handlers) ingestLokiPush(c *gin.Context) {
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "logs")
	if !ok {
		return
	}
	if !h.telemetryReady(c, auth, "loki", "logs") {
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID)
	scoped := h.store.ForProject(auth.ProjectID)
	logs, rejected, err := loki.DecodePush(c.Request.Body, c.GetHeader("Content-Type"), c.GetHeader("Content-Encoding"), auth.ProjectID, auth.WorkspaceID)
	if errors.Is(err, loki.ErrTooLarge) {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", err.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_payload", "Could not decode the Loki push payload.")
		return
	}
	total := len(logs) + rejected
	if allowed, retry := h.ingest.allow("loki:"+auth.ID, max(1, total), auth.RateLimitPerMin*4, time.Now()); !allowed {
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many log lines. Retry shortly.")
		return
	}
	if len(logs) > 0 {
		err = h.telemetryWriter.AppendLogs(telemetry.LogEnvelope{
			ProjectID: auth.ProjectID, WorkspaceID: auth.WorkspaceID, Source: "loki", Logs: logs,
		})
		if errors.Is(err, spool.ErrFull) {
			_ = scoped.RecordIngestSourceStats(ingestCtx, "loki", 0, int64(total), "spool_full")
			c.Header("Retry-After", "5")
			fail(c, http.StatusTooManyRequests, "spool_full", "The ingest spool is full. Retry after the Retry-After seconds.")
			return
		}
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the log batch.")
			return
		}
	}
	reason := ""
	if rejected > 0 {
		reason = "rejected malformed Loki entries"
	}
	_ = scoped.RecordIngestSourceStats(ingestCtx, "loki", int64(len(logs)), int64(rejected), reason)
	if auth.IsIngestKey {
		_ = h.store.TouchIngestKey(ingestCtx, auth.ID)
	}
	c.Status(http.StatusNoContent)
}
