package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listLogs(c *gin.Context) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is not available. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	start, end, rangeKey, ok := parseTelemetryWindow(c, "1h")
	if !ok {
		return
	}
	limit := 200
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a log limit between 1 and 1000.")
			return
		}
		limit = n
	}
	projectID := projectOf(c)
	ctx := store.WithProject(c.Request.Context(), projectID)
	res, err := h.telemetry.QueryLogs(ctx, projectID, c.Query("q"), start, end, limit, 10*time.Second)
	if err != nil {
		if strings.HasPrefix(err.Error(), "query: invalid") {
			fail(c, http.StatusBadRequest, "invalid_query", err.Error())
			return
		}
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not query logs.")
		return
	}
	res.Range["range"] = rangeKey
	c.JSON(http.StatusOK, res)
}

func (h *handlers) tailLogs(c *gin.Context) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is not available. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		fail(c, http.StatusInternalServerError, "streaming_unsupported", "Streaming is not supported by this response writer.")
		return
	}
	projectID := projectOf(c)
	serviceFilter := strings.ToLower(strings.TrimSpace(c.Query("service")))
	levelFilter := strings.ToLower(strings.TrimSpace(c.Query("level")))
	needle := strings.ToLower(strings.TrimSpace(c.Query("q")))
	// Keep simple free-text matching bounded for live tail; structured search runs via GET /logs.
	if strings.Contains(needle, ":") {
		needle = ""
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	writeEvent := func(event string, payload any) bool {
		raw, err := json.Marshal(payload)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	sub := h.telemetry.TailHub().Subscribe(projectID)
	defer sub.Close()
	if !writeEvent("connected", gin.H{"projectId": projectID, "time": time.Now().UTC()}) {
		return
	}
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	var lastDropped uint64
	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case rec := <-sub.C:
			if serviceFilter != "" && !strings.EqualFold(rec.ServiceName, serviceFilter) {
				continue
			}
			if levelFilter != "" && !strings.EqualFold(rec.SeverityText, levelFilter) {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(rec.Body), needle) && !strings.Contains(strings.ToLower(rec.ServiceName), needle) {
				continue
			}
			if !writeEvent("log", rec) {
				return
			}
			if d := sub.Dropped(); d > lastDropped {
				lastDropped = d
				if !writeEvent("dropped", gin.H{"count": d}) {
					return
				}
			}
		case <-keepalive.C:
			if d := sub.Dropped(); d > lastDropped {
				lastDropped = d
				if !writeEvent("dropped", gin.H{"count": d}) {
					return
				}
			}
			if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
