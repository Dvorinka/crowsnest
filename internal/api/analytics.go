package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

var analyticsRanges = map[string]time.Duration{
	"15m": 15 * time.Minute,
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"30d": 30 * 24 * time.Hour,
	"90d": 90 * 24 * time.Hour,
}

func parseAnalyticsRange(c *gin.Context, def string) (string, time.Time, time.Time, bool) {
	raw := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", def)))
	d, ok := analyticsRanges[raw]
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_range", "Use range 15m, 1h, 6h, 24h, 7d, 30d or 90d.")
		return "", time.Time{}, time.Time{}, false
	}
	end := time.Now().UTC()
	return raw, end.Add(-d), end, true
}

func parseAnalyticsLimit(c *gin.Context, def int) (int, bool) {
	raw := strings.TrimSpace(c.DefaultQuery("limit", strconv.Itoa(def)))
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 200 {
		fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 200.")
		return 0, false
	}
	return n, true
}

func validAnalyticsEvent(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > events.MaxNameLen || strings.ContainsRune(name, 0) {
		return "", false
	}
	return name, true
}

func validAnalyticsDimension(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	if utf8.RuneCountInString(v) > 200 || strings.ContainsAny(v, "\x00\r\n") {
		return "", false
	}
	return v, true
}

// analyticsTelemetry returns 503 with a calm error when the optional
// ClickHouse plane is unset, disabled, or unreachable.
func (h *handlers) analyticsTelemetry(c *gin.Context) (*telemetry.Service, bool) {
	tel := h.telemetry
	if tel == nil || !tel.Enabled() || !tel.Available(c.Request.Context()) {
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "Product analytics needs the ClickHouse telemetry plane. Configure CROWSNEST_CLICKHOUSE_URL and retry.")
		return nil, false
	}
	return tel, true
}

func (h *handlers) analyticsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, telemetry.ErrPersonNotFound):
		fail(c, http.StatusNotFound, "not_found", "That person does not exist in this project.")
	case errors.Is(err, telemetry.ErrDisabled), errors.Is(err, telemetry.ErrUnavailable):
		fail(c, http.StatusServiceUnavailable, "telemetry_unavailable", "The ClickHouse telemetry plane is unavailable. Retry shortly.")
	default:
		if h.log != nil {
			h.log.Error("analytics query", "err", err)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not query product analytics. Retry shortly.")
	}
}

func (h *handlers) analyticsOverview(c *gin.Context) {
	rangeName, start, end, ok := parseAnalyticsRange(c, "30d")
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	out, err := tel.AnalyticsOverview(c.Request.Context(), telemetry.ProductAnalyticsFilter{
		ProjectID: projectOf(c), Start: start, End: end,
	})
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	out.Range = rangeName
	c.JSON(http.StatusOK, out)
}

func (h *handlers) analyticsTrends(c *gin.Context) {
	event, ok := validAnalyticsEvent(c.DefaultQuery("event", "$pageview"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_event", "Name an event up to 200 characters.")
		return
	}
	rangeName, start, end, ok := parseAnalyticsRange(c, "30d")
	if !ok {
		return
	}
	breakdown, ok := validAnalyticsDimension(c.Query("breakdown"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_breakdown", "Use a breakdown property up to 200 characters.")
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	out, err := tel.AnalyticsTrends(c.Request.Context(), telemetry.ProductAnalyticsFilter{
		ProjectID: projectOf(c), Event: event, Breakdown: breakdown, Start: start, End: end,
	})
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	out.Event = event
	out.Range = rangeName
	c.JSON(http.StatusOK, out)
}

func (h *handlers) analyticsFunnels(c *gin.Context) {
	rawSteps := strings.TrimSpace(c.Query("steps"))
	if rawSteps == "" {
		fail(c, http.StatusBadRequest, "invalid_steps", "Provide comma-separated event steps.")
		return
	}
	parts := strings.Split(rawSteps, ",")
	if len(parts) < 1 || len(parts) > 8 {
		fail(c, http.StatusBadRequest, "invalid_steps", "Use between 1 and 8 comma-separated steps.")
		return
	}
	steps := make([]string, 0, len(parts))
	for _, part := range parts {
		step, ok := validAnalyticsEvent(part)
		if !ok {
			fail(c, http.StatusBadRequest, "invalid_steps", "Each step needs an event name up to 200 characters.")
			return
		}
		steps = append(steps, step)
	}
	_, start, end, ok := parseAnalyticsRange(c, "30d")
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	out, err := tel.AnalyticsFunnels(c.Request.Context(), projectOf(c), steps, start, end)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *handlers) analyticsRetention(c *gin.Context) {
	startEvent, ok := validAnalyticsEvent(c.DefaultQuery("startEvent", "$pageview"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_event", "Name the start event up to 200 characters.")
		return
	}
	returnEvent, ok := validAnalyticsEvent(c.DefaultQuery("returnEvent", "$pageview"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_event", "Name the return event up to 200 characters.")
		return
	}
	_, start, end, ok := parseAnalyticsRange(c, "30d")
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	out, err := tel.AnalyticsRetention(c.Request.Context(), projectOf(c), startEvent, returnEvent, start, end)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *handlers) listAnalyticsPersons(c *gin.Context) {
	search, ok := validAnalyticsDimension(c.Query("search"))
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_search", "Use a search up to 200 characters.")
		return
	}
	limit, ok := parseAnalyticsLimit(c, 50)
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	persons, err := tel.AnalyticsPersons(c.Request.Context(), projectOf(c), search, limit)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	if persons == nil {
		persons = []telemetry.AnalyticsPerson{}
	}
	c.JSON(http.StatusOK, gin.H{"persons": persons})
}

func (h *handlers) getAnalyticsPerson(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" || utf8.RuneCountInString(id) > 200 || strings.ContainsRune(id, 0) {
		fail(c, http.StatusBadRequest, "invalid_id", "Use a person id up to 200 characters.")
		return
	}
	limit, ok := parseAnalyticsLimit(c, 50)
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	out, err := tel.AnalyticsPersonDetail(c.Request.Context(), projectOf(c), id, limit)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *handlers) deleteAnalyticsPerson(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req struct {
		DistinctID string `json:"distinctId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send distinctId.")
		return
	}
	distinctID := strings.TrimSpace(req.DistinctID)
	if distinctID == "" || utf8.RuneCountInString(distinctID) > 200 || strings.ContainsRune(distinctID, 0) {
		fail(c, http.StatusBadRequest, "invalid_distinct_id", "Use a distinctId between 1 and 200 characters.")
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	projectID := projectOf(c)
	sessions, err := tel.ReplaySessionsByDistinctID(ctx, projectID, distinctID, 200)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	counts, err := tel.DeleteProductPerson(ctx, projectID, distinctID)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	replayDeleted, err := tel.DeleteReplaySessionsByDistinctID(ctx, projectID, distinctID)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	for _, session := range sessions {
		if err := removeReplaySessionBlobs(h.dataDir, projectID, session.SessionID); err != nil {
			if h.log != nil {
				h.log.Warn("delete replay blobs", "err", err, "project", projectID, "session", session.SessionID)
			}
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not remove stored replay chunks. Retry shortly.")
			return
		}
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Local event storage is unavailable.")
		return
	}
	pgDeleted, err := h.store.ForProject(projectID).DeleteEventsByDistinctID(ctx, distinctID)
	if err != nil {
		if h.log != nil {
			h.log.Error("delete analytics postgres rows", "err", err, "project", projectID)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete local event rows. Retry shortly.")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"distinctId":      distinctID,
		"deletedEvents":   counts.Events,
		"deletedPersons":  counts.Persons,
		"deletedSessions": counts.Sessions + replayDeleted,
		"deletedPostgres": pgDeleted,
	})
}
