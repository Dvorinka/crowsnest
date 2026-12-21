package api

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// Custom events. Apps send them with the PostHog or Segment SDKs they already
// use, or with plain HTTP; any property is kept. Ingest routes live outside
// /api/v1 because their paths and bodies are defined by those vendors' SDKs.
// The write key travels in the payload (browser and desktop SDKs embed it), so
// it should be a token with only the events:write scope.

const (
	ingestKeyTTL     = time.Minute // a revoked key stops working within this
	maxEventsPerMin  = 120_000     // per key; SDKs back off on 429
	maxMeasureBucket = 500
	maxMeasureRange  = 90 * 24 * time.Hour
)

type cachedKey struct {
	key   store.APIKey
	err   error
	until time.Time
}

type rateWindow struct {
	start time.Time
	count int
}

// ingestGate caches key lookups and counts events per key, so a busy app costs
// one database lookup a minute instead of one per batch.
type ingestGate struct {
	mu   sync.Mutex
	keys map[string]cachedKey
	rate map[string]*rateWindow
}

func newIngestGate() *ingestGate {
	return &ingestGate{keys: map[string]cachedKey{}, rate: map[string]*rateWindow{}}
}

func (g *ingestGate) allow(keyID string, n int, now time.Time) (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.rate[keyID]
	if w == nil || now.Sub(w.start) >= time.Minute {
		w = &rateWindow{start: now}
		g.rate[keyID] = w
	}
	if w.count+n > maxEventsPerMin {
		return false, int(time.Minute-now.Sub(w.start))/int(time.Second) + 1
	}
	w.count += n
	return true, 0
}

func (h *handlers) ingestKey(c *gin.Context, token string) (store.APIKey, bool) {
	if !strings.HasPrefix(token, "cn_") || len(token) < 20 {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send an API key with the events:write scope as api_key, writeKey or a Bearer token.")
		return store.APIKey{}, false
	}
	sum := tokenHash(token)
	cacheKey := hex.EncodeToString(sum)
	now := time.Now()
	h.ingest.mu.Lock()
	hit, ok := h.ingest.keys[cacheKey]
	h.ingest.mu.Unlock()
	if !ok || now.After(hit.until) {
		key, err := h.store.AuthenticateAPIKey(c.Request.Context(), sum)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the API key. Retry shortly.")
			return store.APIKey{}, false
		}
		hit = cachedKey{key: key, err: err, until: now.Add(ingestKeyTTL)}
		h.ingest.mu.Lock()
		if len(h.ingest.keys) > 10_000 {
			h.ingest.keys = map[string]cachedKey{}
		}
		h.ingest.keys[cacheKey] = hit
		h.ingest.mu.Unlock()
	}
	if hit.err != nil {
		fail(c, http.StatusUnauthorized, "unauthorized", "That API key is unknown or revoked.")
		return store.APIKey{}, false
	}
	if !scopeAllowed(hit.key.Scopes, "events:write") {
		fail(c, http.StatusForbidden, "missing_scope", "This API key lacks the events:write scope.")
		return store.APIKey{}, false
	}
	return hit.key, true
}

// tokenFromHeaders finds a key outside the payload: Bearer, or HTTP Basic with
// the key as user name (Segment's writeKey convention).
func tokenFromHeaders(c *gin.Context) string {
	auth := c.GetHeader("Authorization")
	if t, ok := strings.CutPrefix(auth, "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	if b, ok := strings.CutPrefix(auth, "Basic "); ok {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b))
		if err == nil {
			user, _, _ := strings.Cut(string(raw), ":")
			return user
		}
	}
	return ""
}

func ingestCORS(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	c.Header("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, Authorization")
	c.Header("Access-Control-Max-Age", "86400")
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

type ingestOutcome struct {
	Accepted, Duplicates, Dropped int
	Reason                        string
}

// receive decodes, authorises, rate-limits and stores one request. It writes the
// error response itself and returns false on failure.
func (h *handlers) receive(c *gin.Context, source string, parse func([]byte, time.Time) (events.Result, error)) (ingestOutcome, bool) {
	body := http.MaxBytesReader(c.Writer, c.Request.Body, events.MaxBody)
	raw, err := events.Decode(body, c.ContentType(), c.GetHeader("Content-Encoding"), c.Request.URL.Query())
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) || errors.Is(err, events.ErrTooLarge) {
			fail(c, http.StatusRequestEntityTooLarge, "too_large", events.ErrTooLarge.Error())
		} else {
			fail(c, http.StatusBadRequest, "invalid_body", err.Error())
		}
		return ingestOutcome{}, false
	}
	res, err := parse(raw, time.Now().UTC())
	switch {
	case errors.Is(err, events.ErrTooMany):
		fail(c, http.StatusRequestEntityTooLarge, "too_many_events", err.Error())
		return ingestOutcome{}, false
	case err != nil:
		fail(c, http.StatusBadRequest, "invalid_events", err.Error())
		return ingestOutcome{}, false
	}

	keyID := ""
	if key, ok := apiKeyOf(c); ok { // native route: already authenticated by the API middleware
		keyID = key.ID
	} else if source != "http" {
		key, ok := h.ingestKey(c, firstNonEmpty(res.Key, tokenFromHeaders(c)))
		if !ok {
			return ingestOutcome{}, false
		}
		keyID = key.ID
	}
	if len(res.Events) == 0 {
		fail(c, http.StatusBadRequest, "invalid_events", "No event in the batch was valid: "+res.Reason+".")
		return ingestOutcome{}, false
	}
	limiter := keyID
	if limiter == "" {
		limiter = "session:" + userOf(c).ID
	}
	if ok, retry := h.ingest.allow(limiter, len(res.Events), time.Now()); !ok {
		c.Header("Retry-After", strconv.Itoa(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "This key sent more than 120,000 events in a minute. Retry after the Retry-After seconds.")
		return ingestOutcome{}, false
	}
	dedupeScope := keyID
	if dedupeScope == "" {
		if userID := userOf(c).ID; userID != "" {
			dedupeScope = "user:" + userID
		} else {
			dedupeScope = source
		}
	}
	stored, err := h.store.InsertEvents(c.Request.Context(), source, keyID, dedupeScope, res.Events)
	if err != nil {
		h.log.Error("store events", "err", err, "source", source)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the events. Retry with the same ids; duplicates are ignored.")
		return ingestOutcome{}, false
	}
	return ingestOutcome{Accepted: stored, Duplicates: len(res.Events) - stored, Dropped: res.Dropped, Reason: res.Reason}, true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (h *handlers) ingestPostHog(c *gin.Context) {
	out, ok := h.receive(c, "posthog", events.PostHog)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": 1, "accepted": out.Accepted, "duplicates": out.Duplicates, "dropped": out.Dropped, "reason": out.Reason})
}

// posthogDecide answers the SDK's startup call so posthog-js runs quietly:
// no flags, no recording, gzip supported.
func posthogDecide(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"featureFlags": gin.H{}, "featureFlagPayloads": gin.H{}, "flags": gin.H{},
		"errorsWhileComputingFlags": false, "sessionRecording": false,
		"supportedCompression": []string{"gzip", "gzip-js"}, "autocapture_opt_out": true,
	})
}

func (h *handlers) ingestSegment(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		out, ok := h.receive(c, "segment", func(raw []byte, now time.Time) (events.Result, error) {
			return events.Segment(raw, kind, now)
		})
		if !ok {
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "accepted": out.Accepted, "duplicates": out.Duplicates, "dropped": out.Dropped, "reason": out.Reason})
	}
}

func (h *handlers) ingestNative(c *gin.Context) {
	if _, isKey := apiKeyOf(c); !isKey && !requireWrite(c) {
		return
	}
	out, ok := h.receive(c, "http", events.Native)
	if !ok {
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"accepted": out.Accepted, "duplicates": out.Duplicates, "dropped": out.Dropped, "reason": out.Reason})
}

func registerIngest(r *gin.Engine, h *handlers) {
	ph := r.Group("/ingest/posthog", ingestCORS)
	for _, p := range []string{"/batch", "/capture", "/e", "/i/v0/e", "/track", "/engage"} {
		ph.POST(p, h.ingestPostHog)
		ph.POST(p+"/", h.ingestPostHog)
	}
	for _, p := range []string{"/decide", "/flags"} {
		ph.Match([]string{http.MethodGet, http.MethodPost}, p, posthogDecide)
		ph.Match([]string{http.MethodGet, http.MethodPost}, p+"/", posthogDecide)
	}
	ph.OPTIONS("/*any", ingestCORS)

	seg := r.Group("/ingest/segment", ingestCORS)
	seg.POST("/v1/batch", h.ingestSegment(""))
	seg.POST("/v1/import", h.ingestSegment(""))
	for _, kind := range []string{"track", "page", "screen", "identify", "group", "alias"} {
		seg.POST("/v1/"+kind, h.ingestSegment(kind))
	}
	seg.OPTIONS("/*any", ingestCORS)
}

// --- reading ---

// Keys whose values look personal or secret: stored, never shown as examples. "token" only at the end,
// so credentials (token, authToken) match and counts (inputTokens, token_count) do not.
var sensitiveKey = regexp.MustCompile(`(?i)(e-?mail|phone|password|passwd|secret|token$|api[_-]?key|authorization|cookie|session[_-]?id|ssn|card[_-]?(number|num|no)|credit[_-]?card|^card$|iban|address|^\$?ip$|_ip$|first_?name|last_?name|full_?name)`)

// hideSensitive masks top-level values under personal-looking keys. They stay stored, so filters
// and unique counts still work; reading them back is what is withheld.
func hideSensitive(raw json.RawMessage) any {
	var props map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep large integers exact on the way back out
	if dec.Decode(&props) != nil {
		return raw
	}
	for k, v := range props {
		if v != nil && sensitiveKey.MatchString(k) {
			props[k] = "(hidden)"
		}
	}
	return props
}

func (h *handlers) listEvents(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if limit < 1 || limit > 200 {
		fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 200.")
		return
	}
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	rows, err := h.store.RecentEvents(c.Request.Context(), c.Query("name"), before, limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list events.")
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, e := range rows {
		out = append(out, gin.H{"id": strconv.FormatInt(e.ID, 10), "name": e.Name, "time": e.Time, "source": e.Source, "distinctId": e.DistinctID, "app": e.App, "properties": hideSensitive(e.Props)})
	}
	c.JSON(http.StatusOK, gin.H{"events": out})
}

func (h *handlers) eventSchema(c *gin.Context) {
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if hours < 1 || hours > 720 {
		fail(c, http.StatusBadRequest, "invalid_hours", "Use between 1 and 720 hours.")
		return
	}
	since := time.Now().Add(-time.Duration(hours) * time.Hour)
	names, fields, sampled, err := h.store.EventSchema(c.Request.Context(), since)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the event schema.")
		return
	}
	outNames := make([]gin.H, 0, len(names))
	for _, n := range names {
		outNames = append(outNames, gin.H{"name": n.Name, "count": n.Count, "lastSeen": n.LastSeen, "apps": n.Apps})
	}
	outFields := make([]gin.H, 0, len(fields))
	for _, f := range fields {
		sensitive := sensitiveKey.MatchString(f.Key)
		examples := f.Examples
		if sensitive || examples == nil {
			examples = []string{}
		}
		outFields = append(outFields, gin.H{"key": f.Key, "type": f.Type, "seen": f.Seen, "distinct": f.Distinct, "events": f.Events, "examples": examples, "min": f.Min, "max": f.Max, "sensitive": sensitive})
	}
	c.JSON(http.StatusOK, gin.H{"since": since, "sampled": sampled, "sampleLimit": store.SchemaSample, "events": outNames, "fields": outFields})
}

type measureInput struct {
	Event   string `json:"event"`
	Measure string `json:"measure"`
	Field   string `json:"field"`
	GroupBy string `json:"groupBy"`
	Where   []struct {
		Field string `json:"field"`
		Op    string `json:"op"`
		Value string `json:"value"`
	} `json:"where"`
	From        *time.Time `json:"from"`
	To          *time.Time `json:"to"`
	StepSeconds int        `json:"stepSeconds"`
}

var niceSteps = []int{60, 300, 900, 1800, 3600, 3 * 3600, 6 * 3600, 12 * 3600, 86400}

func validPath(p string) bool {
	if p == "" || utf8.RuneCountInString(p) > 200 {
		return false
	}
	parts := strings.Split(p, ".")
	if len(parts) > 5 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	return true
}

func (h *handlers) queryEvents(c *gin.Context) {
	var in measureInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send event, measure and optionally field, groupBy, where, from, to, stepSeconds.")
		return
	}
	in.Event = strings.TrimSpace(in.Event)
	switch {
	case in.Event == "" || utf8.RuneCountInString(in.Event) > events.MaxNameLen:
		fail(c, http.StatusBadRequest, "invalid_event", "Name the event to measure.")
		return
	case !store.ValidMeasure(in.Measure):
		fail(c, http.StatusBadRequest, "invalid_measure", "Use count, unique, sum, avg, min, max, p50, p95 or p99.")
		return
	case store.MeasureNeedsField(in.Measure) && !validPath(in.Field):
		fail(c, http.StatusBadRequest, "invalid_field", "This measure needs a numeric property, as a dotted path such as usage.input_tokens.")
		return
	case in.GroupBy != "" && !validPath(in.GroupBy):
		fail(c, http.StatusBadRequest, "invalid_group", "Group by a property path such as provider.")
		return
	case len(in.Where) > 5:
		fail(c, http.StatusBadRequest, "invalid_where", "Use at most 5 filters.")
		return
	}
	q := store.MeasureQuery{Event: in.Event, Measure: in.Measure, Field: in.Field, GroupBy: in.GroupBy}
	for _, w := range in.Where {
		if !validPath(w.Field) || (w.Op != "eq" && w.Op != "neq") || len(w.Value) > 500 {
			fail(c, http.StatusBadRequest, "invalid_where", "Each filter needs a property path, op eq or neq, and a value up to 500 characters.")
			return
		}
		q.Where = append(q.Where, store.EventFilter{Field: w.Field, Op: w.Op, Value: w.Value})
	}
	q.To = time.Now().UTC()
	if in.To != nil {
		q.To = in.To.UTC()
	}
	q.From = q.To.Add(-24 * time.Hour)
	if in.From != nil {
		q.From = in.From.UTC()
	}
	span := q.To.Sub(q.From)
	if span <= 0 || span > maxMeasureRange {
		fail(c, http.StatusBadRequest, "invalid_range", "Use a range where from is before to, up to 90 days.")
		return
	}
	step := in.StepSeconds
	if step == 0 {
		step = niceSteps[len(niceSteps)-1]
		for _, s := range niceSteps {
			if span/(time.Duration(s)*time.Second) <= 120 {
				step = s
				break
			}
		}
	}
	q.Step = time.Duration(step) * time.Second
	if step < 60 || span/q.Step > maxMeasureBucket {
		fail(c, http.StatusBadRequest, "invalid_step", "Use a step of at least 60 seconds and at most 500 buckets in the range.")
		return
	}
	series, truncated, err := h.store.QueryMeasure(c.Request.Context(), q)
	if err != nil {
		h.log.Error("measure query", "err", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not run the measure.")
		return
	}
	out := make([]gin.H, 0, len(series))
	for _, s := range series {
		out = append(out, gin.H{"key": s.Key, "values": s.Values, "value": s.Value})
	}
	c.JSON(http.StatusOK, gin.H{"from": q.From, "to": q.To, "stepSeconds": step, "measure": q.Measure, "series": out, "truncated": truncated})
}
