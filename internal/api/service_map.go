package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

var serviceMapRanges = map[string]time.Duration{
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

func (h *handlers) getServiceMap(c *gin.Context) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is not available. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up.")
		return
	}
	rangeKey := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", "1h")))
	duration, ok := serviceMapRanges[rangeKey]
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_range", "Use 1h, 6h, 24h or 7d.")
		return
	}
	end := time.Now().UTC()
	start := end.Add(-duration)
	limit := 20000
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 25000 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a span sample limit between 1 and 25000.")
			return
		}
		limit = n
	}
	projectID := projectOf(c)
	ctx := store.WithProject(c.Request.Context(), projectID)
	services, err := h.telemetry.ServiceMetrics(ctx, projectID, start, end)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not load service span metrics.")
		return
	}
	deps, err := h.telemetry.DependencyMetrics(ctx, projectID, start, end)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not load dependency span metrics.")
		return
	}
	spans, _, truncated, err := h.telemetry.SampleSpans(ctx, projectID, start, end, limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Could not load newest span sample.")
		return
	}
	spark, err := h.telemetry.ServiceSparklines(ctx, projectID, start, end, 12)
	if err != nil {
		spark = nil
	}
	serviceEntities := map[string]string{}
	if h.entities != nil {
		if entities, lerr := h.entities.ListEntities(ctx, "service"); lerr == nil {
			for _, e := range entities {
				serviceEntities[e.Key] = e.ID
			}
		}
	}
	m := telemetry.BuildServiceMap(telemetry.MapInput{
		ProjectID: projectID, Start: start, End: end,
		Services: services, Dependencies: deps, Spans: spans, Sparklines: spark,
		ServiceEntities: serviceEntities, MaxSpans: limit, Truncated: truncated,
	})
	if focusRaw := strings.TrimSpace(c.Query("focus")); focusRaw != "" {
		var focus []string
		for _, part := range strings.Split(focusRaw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				focus = append(focus, part)
			}
		}
		hops := 1
		if raw := strings.TrimSpace(c.Query("hops")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 2 {
				hops = n
			}
		}
		if len(focus) > 0 {
			m = telemetry.FilterServiceMap(m, focus, hops)
		}
	}
	m.Range["range"] = rangeKey
	c.JSON(http.StatusOK, m)
}
