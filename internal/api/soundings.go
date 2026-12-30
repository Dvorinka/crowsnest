package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/common/model"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

func (h *handlers) metricsEnabled(ctx context.Context, projectID string) bool {
	enabled, found, err := h.cachedModuleEnabled(ctx, projectID, "metrics")
	return err == nil && found && enabled
}

func (h *handlers) requireMetricsStore(c *gin.Context) bool {
	if h.metrics == nil {
		promFail(c, http.StatusServiceUnavailable, "unavailable", "Metrics store is not configured on this process.")
		return false
	}
	return true
}

func promFail(c *gin.Context, status int, errType, msg string) {
	c.JSON(status, gin.H{"status": "error", "errorType": errType, "error": msg})
}

func promParam(c *gin.Context, name string) string {
	if v := c.Query(name); v != "" {
		return v
	}
	return c.PostForm(name)
}

func promParams(c *gin.Context, name string) []string {
	if vals := c.QueryArray(name); len(vals) > 0 {
		return vals
	}
	_ = c.Request.ParseForm()
	return c.Request.PostForm[name]
}

func parsePromTime(raw string, fallback time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		sec, frac := math.Modf(f)
		return time.Unix(int64(sec), int64(frac*1e9)).UTC(), nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q", raw)
}

func parsePromStep(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 60 * time.Second, nil
	}
	const minStep = time.Millisecond
	tooSmall := func() error { return fmt.Errorf("step %q must be at least 1ms", raw) }
	if f, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		if f <= 0 {
			return 0, fmt.Errorf("cannot parse step %q", raw)
		}
		ns := math.Round(f * float64(time.Second))
		if ns < float64(minStep) {
			return 0, tooSmall()
		}
		if ns > float64(math.MaxInt64) {
			return 0, fmt.Errorf("step %q is too large", raw)
		}
		return time.Duration(ns), nil
	}
	if d, err := model.ParseDuration(raw); err == nil {
		step := time.Duration(d)
		if step <= 0 {
			return 0, fmt.Errorf("cannot parse step %q", raw)
		}
		if step < minStep {
			return 0, tooSmall()
		}
		return step, nil
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d <= 0 {
			return 0, fmt.Errorf("cannot parse step %q", raw)
		}
		if d < minStep {
			return 0, tooSmall()
		}
		return d, nil
	}
	return 0, fmt.Errorf("cannot parse step %q", raw)
}

func (h *handlers) promQuery(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	q := strings.TrimSpace(promParam(c, "query"))
	if q == "" {
		promFail(c, http.StatusBadRequest, "bad_data", "query parameter is required")
		return
	}
	ts, err := parsePromTime(promParam(c, "time"), time.Now().UTC())
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	payload, err := h.metrics.InstantQueryPayload(c.Request.Context(), projectOf(c), q, ts)
	if errors.Is(err, metrics.ErrBadQuery) {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if err != nil {
		promFail(c, http.StatusUnprocessableEntity, "execution", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": payload})
}

// rangeStepForMaxPoints clamps a range query step so a series returns at most
// maxPoints samples. The requested step is never made finer; timestamps stay on
// clean whole-second steps. maxPoints <= 0 preserves the caller's exact step.
func rangeStepForMaxPoints(start, end time.Time, step time.Duration, maxPoints int) time.Duration {
	if maxPoints <= 0 || !end.After(start) || step <= 0 {
		return step
	}
	maxStep := end.Sub(start) / time.Duration(maxPoints)
	if maxStep < time.Second {
		maxStep = time.Second
	}
	if rem := maxStep % time.Second; rem != 0 {
		maxStep += time.Second - rem
	}
	if maxStep > step {
		return maxStep
	}
	return step
}

func (h *handlers) promQueryRange(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	q := strings.TrimSpace(promParam(c, "query"))
	if q == "" {
		promFail(c, http.StatusBadRequest, "bad_data", "query parameter is required")
		return
	}
	now := time.Now().UTC()
	start, err := parsePromTime(promParam(c, "start"), now.Add(-time.Hour))
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	end, err := parsePromTime(promParam(c, "end"), now)
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if end.Before(start) {
		promFail(c, http.StatusBadRequest, "bad_data", "end timestamp must not be before start")
		return
	}
	step, err := parsePromStep(promParam(c, "step"))
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	maxPoints := 0
	rawMax := strings.TrimSpace(promParam(c, "maxPoints"))
	if rawMax == "" {
		rawMax = strings.TrimSpace(promParam(c, "pixels"))
	}
	if rawMax != "" {
		n, err := strconv.Atoi(rawMax)
		if err != nil || n < 1 || n > 11_000 {
			promFail(c, http.StatusBadRequest, "bad_data", "maxPoints must be an integer between 1 and 11000")
			return
		}
		maxPoints = n
	}
	step = rangeStepForMaxPoints(start, end, step, maxPoints)
	// Cap total evaluated steps per series so an accidental 1s over 30d query cannot exhaust memory.
	if int64(end.Sub(start)/step) > 11_000 {
		promFail(c, http.StatusBadRequest, "bad_data", "exceeded maximum resolution of 11,000 points per timeseries")
		return
	}
	c.Header("X-Crowsnest-Step-Seconds", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
	payload, err := h.metrics.RangeQueryPayload(c.Request.Context(), projectOf(c), q, start, end, step)
	if errors.Is(err, metrics.ErrBadQuery) {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if err != nil {
		promFail(c, http.StatusUnprocessableEntity, "execution", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": payload})
}

func (h *handlers) promSeries(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	now := time.Now().UTC()
	start, err := parsePromTime(promParam(c, "start"), now.Add(-24*time.Hour))
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	end, err := parsePromTime(promParam(c, "end"), now)
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	matchers := promParams(c, "match[]")
	items, err := h.metrics.Series(c.Request.Context(), projectOf(c), matchers, start, end)
	if errors.Is(err, metrics.ErrBadQuery) {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if err != nil {
		promFail(c, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": items})
}

func (h *handlers) promLabels(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	now := time.Now().UTC()
	start, err := parsePromTime(promParam(c, "start"), now.Add(-24*time.Hour))
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	end, err := parsePromTime(promParam(c, "end"), now)
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	names, err := h.metrics.LabelNames(c.Request.Context(), projectOf(c), promParams(c, "match[]"), start, end)
	if errors.Is(err, metrics.ErrBadQuery) {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if err != nil {
		promFail(c, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": names})
}

func (h *handlers) promLabelValues(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	now := time.Now().UTC()
	start, err := parsePromTime(promParam(c, "start"), now.Add(-24*time.Hour))
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	end, err := parsePromTime(promParam(c, "end"), now)
	if err != nil {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	values, err := h.metrics.LabelValues(c.Request.Context(), projectOf(c), c.Param("name"), promParams(c, "match[]"), start, end)
	if errors.Is(err, metrics.ErrBadQuery) {
		promFail(c, http.StatusBadRequest, "bad_data", err.Error())
		return
	}
	if err != nil {
		promFail(c, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": values})
}

func (h *handlers) promMetadata(c *gin.Context) {
	if !h.requireMetricsStore(c) {
		return
	}
	limit := 0
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	data := h.metrics.Metadata(projectOf(c), strings.TrimSpace(c.Query("metric")), limit)
	c.JSON(http.StatusOK, gin.H{"status": "success", "data": data})
}

func (h *handlers) ingestPrometheusRemoteWrite(c *gin.Context) {
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "metrics")
	if !ok {
		return
	}
	if h.metrics == nil {
		if h.log != nil {
			h.log.Warn("metrics ingest refused", "status", http.StatusServiceUnavailable, "path", c.Request.URL.Path, "reason", "this process does not own the embedded TSDB; send metrics to serve or configure remote metrics")
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics ingest is disabled on this process: it does not own the embedded TSDB. Send metrics to serve or configure remote metrics.")
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID)
	scoped := h.store.ForProject(auth.ProjectID)
	if !h.metricsEnabled(ingestCtx, auth.ProjectID) {
		_ = scoped.RecordIngestSourceStats(ingestCtx, "prometheus", 0, 1, "metrics module disabled")
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": "metrics module disabled"})
		return
	}
	samples, metas, isV2, err := metrics.DecodeRemoteWrite(c.Request.Body, c.GetHeader("Content-Type"), c.GetHeader("X-Prometheus-Remote-Write-Version"))
	if errors.Is(err, metrics.ErrTooLarge) {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", err.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_payload", err.Error())
		return
	}
	if allowed, retry := h.ingest.allow("metrics:"+auth.ID, max(1, len(samples)), auth.RateLimitPerMin*4, time.Now()); !allowed {
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many metric samples. Retry shortly.")
		return
	}
	res, err := h.metrics.WriteSamples(ingestCtx, auth.ProjectID, samples, metas)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not write metric samples.")
		return
	}
	dropReason := ""
	if res.DroppedSeries > 0 {
		dropReason = "series cap or out-of-order sample"
	}
	h.recordIngestStats(ingestCtx, "prometheus", int64(res.Accepted), int64(res.DroppedSeries), dropReason)
	if auth.IsIngestKey {
		h.touchIngestKey(ingestCtx, auth.ID)
	}
	if isV2 {
		c.Header("X-Prometheus-Remote-Write-Written-Samples", strconv.Itoa(res.Accepted))
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) ingestOTLPMetrics(c *gin.Context) {
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "metrics")
	if !ok {
		return
	}
	if h.metrics == nil {
		if h.log != nil {
			h.log.Warn("metrics ingest refused", "status", http.StatusServiceUnavailable, "path", c.Request.URL.Path, "reason", "this process does not own the embedded TSDB; send metrics to serve or configure remote metrics")
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics ingest is disabled on this process: it does not own the embedded TSDB. Send metrics to serve or configure remote metrics.")
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID)
	scoped := h.store.ForProject(auth.ProjectID)
	if !h.metricsEnabled(ingestCtx, auth.ProjectID) {
		_ = scoped.RecordIngestSourceStats(ingestCtx, "otlp_metrics", 0, 1, "metrics module disabled")
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": "metrics module disabled"})
		return
	}
	if h.otlpDelta == nil {
		h.otlpDelta = metrics.NewDeltaConverter()
	}
	samples, metas, hints, err := metrics.DecodeOTLP(c.Request.Body, c.GetHeader("Content-Type"), c.GetHeader("Content-Encoding"), auth.ProjectID, h.otlpDelta)
	if errors.Is(err, metrics.ErrTooLarge) {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", err.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_payload", err.Error())
		return
	}
	if allowed, retry := h.ingest.allow("metrics:"+auth.ID, max(1, len(samples)), auth.RateLimitPerMin*4, time.Now()); !allowed {
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many metric samples. Retry shortly.")
		return
	}
	res, err := h.metrics.WriteSamples(ingestCtx, auth.ProjectID, samples, metas)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not write OTLP metric samples.")
		return
	}
	if h.entities != nil {
		for _, hint := range hints {
			if hint.Service != "" {
				_, _ = h.entities.UpsertEntity(ingestCtx, "", "service", hint.Service, hint.Service, nil)
			}
			if hint.Host != "" {
				_, _ = h.entities.UpsertEntity(ingestCtx, "", "host", hint.Host, hint.Host, nil)
			}
		}
	}
	dropReason := ""
	if res.DroppedSeries > 0 {
		dropReason = "series cap or out-of-order sample"
	}
	h.recordIngestStats(ingestCtx, "otlp_metrics", int64(res.Accepted), int64(res.DroppedSeries), dropReason)
	if auth.IsIngestKey {
		h.touchIngestKey(ingestCtx, auth.ID)
	}
	c.JSON(http.StatusOK, gin.H{"partialSuccess": gin.H{"rejectedDataPoints": res.DroppedSeries}})
}

func (h *handlers) metricsCardinality(c *gin.Context) {
	if h.metrics == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics store is not configured on this process.")
		return
	}
	report, err := h.metrics.Cardinality(c.Request.Context(), projectOf(c), 12)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compute metrics cardinality.")
		return
	}
	c.JSON(http.StatusOK, report)
}

func validScrapeURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (h *handlers) listScrapeTargets(c *gin.Context) {
	items, err := h.store.ListScrapeTargets(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list scrape targets.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"targets": items})
}

type scrapeTargetInput struct {
	Name            string            `json:"name"`
	Job             string            `json:"job"`
	URL             string            `json:"url"`
	IntervalSeconds int               `json:"intervalSeconds"`
	TimeoutSeconds  int               `json:"timeoutSeconds"`
	Labels          map[string]string `json:"labels"`
	BearerToken     string            `json:"bearerToken"`
	Enabled         *bool             `json:"enabled"`
}

func (h *handlers) createScrapeTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req scrapeTargetInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name, job and url.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Job = strings.TrimSpace(req.Job)
	req.URL = strings.TrimSpace(req.URL)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a target name up to 120 characters.")
		return
	}
	if req.Job == "" || utf8.RuneCountInString(req.Job) > 80 {
		fail(c, http.StatusBadRequest, "invalid_job", "Enter a job name up to 80 characters.")
		return
	}
	if !validScrapeURL(req.URL) {
		fail(c, http.StatusBadRequest, "invalid_url", "Use an http or https scrape URL.")
		return
	}
	if req.IntervalSeconds == 0 {
		req.IntervalSeconds = 30
	}
	if req.IntervalSeconds < 5 || req.IntervalSeconds > 3600 {
		fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 and 3600 seconds.")
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 10
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 120 {
		fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	target, err := h.store.CreateScrapeTarget(c.Request.Context(), store.ScrapeTarget{
		Name:            req.Name,
		Job:             req.Job,
		URL:             req.URL,
		IntervalSeconds: req.IntervalSeconds,
		TimeoutSeconds:  req.TimeoutSeconds,
		Labels:          req.Labels,
		BearerToken:     req.BearerToken,
		Enabled:         enabled,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the scrape target.")
		return
	}
	c.JSON(http.StatusCreated, target)
}

func (h *handlers) updateScrapeTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req struct {
		Name            *string            `json:"name"`
		Job             *string            `json:"job"`
		URL             *string            `json:"url"`
		IntervalSeconds *int               `json:"intervalSeconds"`
		TimeoutSeconds  *int               `json:"timeoutSeconds"`
		Labels          *map[string]string `json:"labels"`
		BearerToken     *string            `json:"bearerToken"`
		Enabled         *bool              `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send valid scrape target fields.")
		return
	}
	if req.URL != nil && !validScrapeURL(*req.URL) {
		fail(c, http.StatusBadRequest, "invalid_url", "Use an http or https scrape URL.")
		return
	}
	if req.IntervalSeconds != nil && (*req.IntervalSeconds < 5 || *req.IntervalSeconds > 3600) {
		fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 and 3600 seconds.")
		return
	}
	if req.TimeoutSeconds != nil && (*req.TimeoutSeconds < 1 || *req.TimeoutSeconds > 120) {
		fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
		return
	}
	patch := store.ScrapeTargetPatch{
		Name:            req.Name,
		Job:             req.Job,
		URL:             req.URL,
		IntervalSeconds: req.IntervalSeconds,
		TimeoutSeconds:  req.TimeoutSeconds,
		BearerToken:     req.BearerToken,
		Enabled:         req.Enabled,
	}
	if req.Labels != nil {
		patch.Labels = *req.Labels
		patch.HasLabels = true
	}
	target, err := h.store.UpdateScrapeTarget(c.Request.Context(), c.Param("id"), patch)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape target does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the scrape target.")
		return
	}
	c.JSON(http.StatusOK, target)
}

func (h *handlers) deleteScrapeTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteScrapeTarget(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape target does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the scrape target.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) runScrapeTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if h.metrics == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics store is not configured on this process.")
		return
	}
	target, err := h.store.ScrapeTargetByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape target does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the scrape target.")
		return
	}
	timeout := time.Duration(target.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	res := metrics.ScrapeOnce(c.Request.Context(), safenet.HTTPClient(h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate), timeout), metrics.ScrapeSpec{
		Job: target.Job, URL: target.URL, Labels: target.Labels, BearerToken: target.BearerToken,
	})
	wr, _ := h.metrics.WriteSamples(c.Request.Context(), target.ProjectID, res.Samples, res.Metadata)
	status := "down"
	if res.Up {
		status = "up"
	}
	_ = h.store.RecordScrapeOutcome(c.Request.Context(), target.ID, status, res.Error, res.DurationMS, wr.Accepted, time.Now().UTC())
	_ = h.store.RecordIngestSourceStats(c.Request.Context(), "scrape", int64(wr.Accepted), int64(wr.DroppedSeries), res.Error)
	updated, err := h.store.ScrapeTargetByID(c.Request.Context(), target.ID)
	if err != nil {
		updated = target
	}
	c.JSON(http.StatusOK, updated)
}

func (h *handlers) listMetricAlertRules(c *gin.Context) {
	items, err := h.store.ListMetricAlertRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list metric alert rules.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rules": items})
}

type metricAlertRuleInput struct {
	Name        string            `json:"name"`
	Expr        string            `json:"expr"`
	ForSeconds  int               `json:"forSeconds"`
	Severity    string            `json:"severity"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	ChannelID   *string           `json:"channelId"`
	Enabled     *bool             `json:"enabled"`
}

func validSeverity(s string) bool {
	return s == "info" || s == "warning" || s == "critical"
}

func (h *handlers) createMetricAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req metricAlertRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name and expr.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Expr = strings.TrimSpace(req.Expr)
	req.Severity = strings.ToLower(strings.TrimSpace(req.Severity))
	if req.Severity == "" {
		req.Severity = "warning"
	}
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a rule name up to 120 characters.")
		return
	}
	if req.Expr == "" {
		fail(c, http.StatusBadRequest, "invalid_expr", "Enter a PromQL expression.")
		return
	}
	if _, err := metrics.ParseExpr(req.Expr); err != nil {
		fail(c, http.StatusBadRequest, "invalid_expr", "Invalid PromQL expression: "+err.Error())
		return
	}
	if req.ForSeconds < 0 || req.ForSeconds > 86400 {
		fail(c, http.StatusBadRequest, "invalid_for", "Use a for duration between 0 and 86400 seconds.")
		return
	}
	if !validSeverity(req.Severity) {
		fail(c, http.StatusBadRequest, "invalid_severity", "Use info, warning or critical.")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	rule, err := h.store.CreateMetricAlertRule(c.Request.Context(), store.MetricAlertRule{
		Name:        req.Name,
		Expr:        req.Expr,
		ForSeconds:  req.ForSeconds,
		Severity:    req.Severity,
		Labels:      req.Labels,
		Annotations: req.Annotations,
		ChannelID:   req.ChannelID,
		Enabled:     enabled,
	})
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "unknown_channel", "Choose an existing notification channel in this workspace.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the metric alert rule.")
		return
	}
	c.JSON(http.StatusCreated, rule)
}

func (h *handlers) updateMetricAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req struct {
		Name        *string            `json:"name"`
		Expr        *string            `json:"expr"`
		ForSeconds  *int               `json:"forSeconds"`
		Severity    *string            `json:"severity"`
		Labels      *map[string]string `json:"labels"`
		Annotations *map[string]string `json:"annotations"`
		ChannelID   *string            `json:"channelId"`
		HasChannel  bool               `json:"clearChannel"`
		Enabled     *bool              `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send valid metric alert rule fields.")
		return
	}
	if req.Expr != nil {
		expr := strings.TrimSpace(*req.Expr)
		if _, err := metrics.ParseExpr(expr); err != nil {
			fail(c, http.StatusBadRequest, "invalid_expr", "Invalid PromQL expression: "+err.Error())
			return
		}
		req.Expr = &expr
	}
	if req.ForSeconds != nil && (*req.ForSeconds < 0 || *req.ForSeconds > 86400) {
		fail(c, http.StatusBadRequest, "invalid_for", "Use a for duration between 0 and 86400 seconds.")
		return
	}
	if req.Severity != nil {
		sev := strings.ToLower(strings.TrimSpace(*req.Severity))
		if !validSeverity(sev) {
			fail(c, http.StatusBadRequest, "invalid_severity", "Use info, warning or critical.")
			return
		}
		req.Severity = &sev
	}
	patch := store.MetricAlertRulePatch{
		Name:       req.Name,
		Expr:       req.Expr,
		ForSeconds: req.ForSeconds,
		Severity:   req.Severity,
		Enabled:    req.Enabled,
	}
	if req.Labels != nil {
		patch.Labels = *req.Labels
		patch.HasLabels = true
	}
	if req.Annotations != nil {
		patch.Annotations = *req.Annotations
		patch.HasAnnotations = true
	}
	if req.ChannelID != nil || req.HasChannel {
		patch.HasChannelID = true
		patch.ChannelID = req.ChannelID
	}
	rule, err := h.store.UpdateMetricAlertRule(c.Request.Context(), c.Param("id"), patch)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That metric alert rule or notification channel does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the metric alert rule.")
		return
	}
	c.JSON(http.StatusOK, rule)
}

func (h *handlers) deleteMetricAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteMetricAlertRule(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That metric alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the metric alert rule.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) evaluateMetricAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if h.metrics == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics store is not configured on this process.")
		return
	}
	rule, err := h.store.MetricAlertRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That metric alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the metric alert rule.")
		return
	}
	rule.WorkspaceID = workspaceOf(c)
	updated, err := work.EvaluateMetricRule(c.Request.Context(), h.store, h.queue, h.metrics, h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), rule, time.Now().UTC())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not evaluate the metric alert rule.")
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *handlers) importPrometheusYAML(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req struct {
		Kind   string `json:"kind"`
		YAML   string `json:"yaml"`
		DryRun bool   `json:"dryRun"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send kind (rules, scrape, alertmanager) and yaml.")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	raw := []byte(req.YAML)
	if len(raw) == 0 || len(raw) > 2<<20 {
		fail(c, http.StatusBadRequest, "invalid_yaml", "Provide YAML up to 2 MiB.")
		return
	}
	switch kind {
	case "rules":
		rules, warns, err := metrics.ParsePrometheusRulesYAML(raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_yaml", err.Error())
			return
		}
		if !req.DryRun {
			for _, r := range rules {
				_, _ = h.store.CreateMetricAlertRule(c.Request.Context(), store.MetricAlertRule{
					Name: r.Name, Expr: r.Expr, ForSeconds: r.ForSeconds, Severity: r.Severity,
					Labels: r.Labels, Annotations: r.Annotations, Enabled: true,
				})
			}
		}
		c.JSON(http.StatusOK, gin.H{"kind": kind, "imported": len(rules), "warnings": warns, "dryRun": req.DryRun})
	case "scrape":
		targets, warns, err := metrics.ParsePrometheusScrapeYAML(raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_yaml", err.Error())
			return
		}
		if !req.DryRun {
			for _, t := range targets {
				_, _ = h.store.CreateScrapeTarget(c.Request.Context(), store.ScrapeTarget{
					Name: t.Name, Job: t.Job, URL: t.URL,
					IntervalSeconds: t.IntervalSeconds, TimeoutSeconds: t.TimeoutSeconds,
					Labels: t.Labels, Enabled: true,
				})
			}
		}
		c.JSON(http.StatusOK, gin.H{"kind": kind, "imported": len(targets), "warnings": warns, "dryRun": req.DryRun})
	case "alertmanager":
		result, err := ImportAlertmanagerYAML(c.Request.Context(), h.store, raw, req.DryRun)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_yaml", err.Error())
			return
		}
		created := result.ReceiversCreated + result.RulesCreated
		existing := result.ReceiversExisting + result.RulesExisting
		c.JSON(http.StatusOK, gin.H{
			"kind": kind, "imported": created, "existing": existing,
			"receiversCreated": result.ReceiversCreated, "receiversExisting": result.ReceiversExisting,
			"rulesCreated": result.RulesCreated, "rulesExisting": result.RulesExisting,
			"failed": result.Failed, "failures": result.Failures, "warnings": result.Warnings, "dryRun": req.DryRun,
		})
	default:
		fail(c, http.StatusBadRequest, "invalid_kind", "Use rules, scrape or alertmanager.")
	}
}
