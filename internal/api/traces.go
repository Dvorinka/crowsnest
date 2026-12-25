package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/query"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func parseTelemetryWindow(c *gin.Context, defaultRange string) (time.Time, time.Time, string, bool) {
	now := time.Now().UTC()
	fromRaw := strings.TrimSpace(c.Query("from"))
	toRaw := strings.TrimSpace(c.Query("to"))
	if fromRaw != "" && toRaw != "" {
		start, err1 := time.Parse(time.RFC3339Nano, fromRaw)
		end, err2 := time.Parse(time.RFC3339Nano, toRaw)
		if err1 != nil || err2 != nil || !start.Before(end) {
			fail(c, http.StatusBadRequest, "invalid_range", "Provide valid RFC3339 from and to timestamps with from before to.")
			return time.Time{}, time.Time{}, "", false
		}
		return start.UTC(), end.UTC(), "custom", true
	}
	rangeKey := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", defaultRange)))
	dur, ok := serviceMapRanges[rangeKey]
	if !ok {
		if rangeKey == "15m" {
			dur = 15 * time.Minute
			ok = true
		} else if rangeKey == "30d" {
			dur = 30 * 24 * time.Hour
			ok = true
		}
	}
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_range", "Use 15m, 1h, 6h, 24h, 7d, 30d or from/to.")
		return time.Time{}, time.Time{}, "", false
	}
	return now.Add(-dur), now, rangeKey, true
}

func (h *handlers) listTraces(c *gin.Context) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is not available. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	start, end, rangeKey, ok := parseTelemetryWindow(c, "1h")
	if !ok {
		return
	}
	var minDur, maxDur int64
	if raw := strings.TrimSpace(c.Query("minDurationMs")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			fail(c, http.StatusBadRequest, "invalid_duration", "Use a non-negative minDurationMs.")
			return
		}
		minDur = int64(v * 1e6)
	}
	if raw := strings.TrimSpace(c.Query("maxDurationMs")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			fail(c, http.StatusBadRequest, "invalid_duration", "Use a non-negative maxDurationMs.")
			return
		}
		maxDur = int64(v * 1e6)
	}
	limit := 50
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a trace limit between 1 and 200.")
			return
		}
		limit = n
	}
	sortMode := strings.ToLower(strings.TrimSpace(c.DefaultQuery("sort", "slow")))
	if sortMode != "slow" && sortMode != "new" {
		sortMode = "slow"
	}
	projectID := projectOf(c)
	ctx := store.WithProject(c.Request.Context(), projectID)
	res, err := h.telemetry.ListTraces(ctx, telemetry.TraceListOptions{
		ProjectID: projectID,
		Query:     c.Query("q"),
		Start:     start,
		End:       end,
		MinDurNS:  minDur,
		MaxDurNS:  maxDur,
		Service:   c.Query("service"),
		Status:    strings.ToLower(strings.TrimSpace(c.Query("status"))),
		Sort:      sortMode,
		Limit:     limit,
		Timeout:   10 * time.Second,
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "query: invalid") {
			fail(c, http.StatusBadRequest, "invalid_query", err.Error())
			return
		}
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not query traces.")
		return
	}
	res.Range["range"] = rangeKey
	c.JSON(http.StatusOK, res)
}

func (h *handlers) getTrace(c *gin.Context) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is not available. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	traceID := strings.TrimSpace(c.Param("traceId"))
	if traceID == "" || len(traceID) > 128 {
		fail(c, http.StatusBadRequest, "invalid_trace_id", "Provide a valid trace ID.")
		return
	}
	limit := telemetry.MaxTraceSpans
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > telemetry.MaxTraceSpans {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a span limit between 1 and 5000.")
			return
		}
		limit = n
	}
	projectID := projectOf(c)
	ctx := store.WithProject(c.Request.Context(), projectID)
	res, err := h.telemetry.GetTrace(ctx, projectID, traceID, limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not load trace spans.")
		return
	}
	if len(res.Spans) == 0 {
		fail(c, http.StatusNotFound, "not_found", "Trace not found in this project.")
		return
	}
	linkedIssues := []gin.H{}
	if h.store != nil {
		if pm, perr := h.store.ForProject(projectID).ProjectModuleByModule(ctx, "issues"); perr == nil && pm.Enabled {
			if issues, ierr := h.store.ForProject(projectID).IssuesByTraceID(ctx, traceID); ierr == nil {
				for _, it := range issues {
					linkedIssues = append(linkedIssues, gin.H{
						"id": it.ID, "title": it.Title, "level": it.Level, "status": it.Status, "eventCount": it.EventCount,
					})
				}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"traceId":      res.TraceID,
		"spans":        res.Spans,
		"truncated":    res.Truncated,
		"logCount":     res.LogCount,
		"linkedIssues": linkedIssues,
	})
}

var _ = query.Compile
