package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var (
	validIngestProtocols = map[string]bool{
		"events": true, "webhook": true, "metrics": true, "logs": true, "traces": true, "errors": true, "reports": true,
	}
	validFieldRoles = map[string]bool{
		"default": true, "personal": true, "money": true, "duration": true,
	}
	webhookSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

func generateIngestSecret() (secret, prefix string, sum []byte, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", nil, err
	}
	secret = "cni_" + base64.RawURLEncoding.EncodeToString(buf)
	prefix = secret[:min(len(secret), 12)]
	return secret, prefix, tokenHash(secret), nil
}

func hasProtocol(protocols []string, want string) bool {
	for _, p := range protocols {
		if p == want {
			return true
		}
	}
	return false
}

func (h *handlers) listIngestKeys(c *gin.Context) {
	h.flushIngestStats(c.Request.Context())
	items, err := h.store.ListIngestKeys(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list ingest keys.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"keys": items})
}

type ingestKeyInput struct {
	Name            string   `json:"name"`
	Protocols       []string `json:"protocols"`
	RateLimitPerMin int      `json:"rateLimitPerMin"`
}

func (h *handlers) createIngestKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req ingestKeyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name and optional protocols and rateLimitPerMin.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a key name up to 120 characters.")
		return
	}
	if len(req.Protocols) == 0 {
		req.Protocols = []string{"events"}
	}
	seen := map[string]bool{}
	protocols := make([]string, 0, len(req.Protocols))
	for _, p := range req.Protocols {
		p = strings.ToLower(strings.TrimSpace(p))
		if !validIngestProtocols[p] || seen[p] {
			fail(c, http.StatusBadRequest, "invalid_protocols", "Use valid, unique protocols.")
			return
		}
		seen[p] = true
		protocols = append(protocols, p)
	}
	if req.RateLimitPerMin == 0 {
		req.RateLimitPerMin = maxEventsPerMin
	}
	if req.RateLimitPerMin < 1 || req.RateLimitPerMin > 10_000_000 {
		fail(c, http.StatusBadRequest, "invalid_rate_limit", "Use a rate limit between 1 and 10,000,000 events per minute.")
		return
	}
	secret, prefix, sum, err := generateIngestSecret()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not generate the ingest key.")
		return
	}
	k, err := h.store.CreateIngestKey(c.Request.Context(), req.Name, prefix, sum, protocols, req.RateLimitPerMin)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the ingest key.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"key": k, "secret": secret})
}

func (h *handlers) rotateIngestKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	keyID := c.Param("id")
	secret, prefix, sum, err := generateIngestSecret()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not generate a replacement ingest key.")
		return
	}
	k, err := h.store.RotateIngestKey(c.Request.Context(), keyID, prefix, sum)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That ingest key does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not rotate the ingest key.")
		return
	}
	h.ingest.evictIngestKey(keyID)
	c.JSON(http.StatusOK, gin.H{"key": k, "secret": secret})
}

func (h *handlers) revokeIngestKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	keyID := c.Param("id")
	err := h.store.RevokeIngestKey(c.Request.Context(), keyID)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That ingest key does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not revoke the ingest key.")
		return
	}
	h.ingest.evictIngestKey(keyID)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) listIngestSources(c *gin.Context) {
	h.flushIngestStats(c.Request.Context())
	sources, err := h.store.ListIngestSourceStats(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load ingest source counters.")
		return
	}
	resp := gin.H{"sources": sources}
	if st, ok := h.combinedSpoolStats(); ok {
		resp["spool"] = gin.H{
			"accepted":     st.Accepted,
			"dropped":      st.Dropped,
			"drained":      st.Drained,
			"pendingBytes": st.PendingBytes,
			"segments":     st.Segments,
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *handlers) listSavedMeasures(c *gin.Context) {
	items, err := h.store.ListSavedMeasures(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list saved measures.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"measures": items})
}

type savedMeasureInput struct {
	Name    string              `json:"name"`
	Event   string              `json:"event"`
	Measure string              `json:"measure"`
	Field   string              `json:"field"`
	GroupBy string              `json:"groupBy"`
	Where   []store.EventFilter `json:"where"`
}

func (h *handlers) createSavedMeasure(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req savedMeasureInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name, event, and measure.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Event = strings.TrimSpace(req.Event)
	req.Field = strings.TrimSpace(req.Field)
	req.GroupBy = strings.TrimSpace(req.GroupBy)
	switch {
	case req.Name == "" || utf8.RuneCountInString(req.Name) > 120:
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a measure name up to 120 characters.")
		return
	case req.Event == "" || utf8.RuneCountInString(req.Event) > events.MaxNameLen:
		fail(c, http.StatusBadRequest, "invalid_event", "Name the event to save.")
		return
	case !store.ValidMeasure(req.Measure):
		fail(c, http.StatusBadRequest, "invalid_measure", "Use count, unique, sum, avg, min, max, p50, p95 or p99.")
		return
	case store.MeasureNeedsField(req.Measure) && !validPath(req.Field):
		fail(c, http.StatusBadRequest, "invalid_field", "Provide a valid property path for this measure.")
		return
	case req.GroupBy != "" && !validPath(req.GroupBy):
		fail(c, http.StatusBadRequest, "invalid_group", "Provide a valid groupBy property path.")
		return
	case len(req.Where) > 5:
		fail(c, http.StatusBadRequest, "invalid_where", "Use at most 5 filters.")
		return
	}
	for _, w := range req.Where {
		if !validPath(w.Field) || (w.Op != "eq" && w.Op != "neq") || len(w.Value) > 500 {
			fail(c, http.StatusBadRequest, "invalid_where", "Each filter needs a valid field, op eq or neq, and value up to 500 characters.")
			return
		}
	}
	m, err := h.store.CreateSavedMeasure(c.Request.Context(), store.SavedMeasure{
		Name:    req.Name,
		Event:   req.Event,
		Measure: req.Measure,
		Field:   req.Field,
		GroupBy: req.GroupBy,
		Where:   req.Where,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the measure.")
		return
	}
	c.JSON(http.StatusCreated, m)
}

func (h *handlers) deleteSavedMeasure(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteSavedMeasure(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That saved measure does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the saved measure.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) listEventFieldRoles(c *gin.Context) {
	items, err := h.store.ListEventFieldRoles(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list event field roles.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"roles": items})
}

func (h *handlers) putEventFieldRole(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	key := strings.TrimSpace(c.Param("key"))
	if !validPath(key) {
		fail(c, http.StatusBadRequest, "invalid_field", "Provide a valid property path.")
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !validFieldRoles[req.Role] {
		fail(c, http.StatusBadRequest, "invalid_role", "Use default, personal, money or duration.")
		return
	}
	out, err := h.store.UpsertEventFieldRole(c.Request.Context(), key, req.Role)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the field role.")
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *handlers) listWebhookMappings(c *gin.Context) {
	items, err := h.store.ListWebhookMappings(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list webhook mappings.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"mappings": items})
}

type webhookMappingInput struct {
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	EventField    string `json:"eventField"`
	EventDefault  string `json:"eventDefault"`
	DistinctField string `json:"distinctField"`
	TimeField     string `json:"timeField"`
	Enabled       *bool  `json:"enabled"`
}

func (h *handlers) createWebhookMapping(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req webhookMappingInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name and slug.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Slug = strings.ToLower(strings.TrimSpace(req.Slug))
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a mapping name up to 120 characters.")
		return
	}
	if !webhookSlugRE.MatchString(req.Slug) {
		fail(c, http.StatusBadRequest, "invalid_slug", "Use lowercase letters, digits and dashes (1-63 chars).")
		return
	}
	if strings.TrimSpace(req.EventField) == "" {
		req.EventField = "event"
	}
	if strings.TrimSpace(req.EventDefault) == "" {
		req.EventDefault = "webhook event"
	}
	if strings.TrimSpace(req.DistinctField) == "" {
		req.DistinctField = "distinct_id"
	}
	if strings.TrimSpace(req.TimeField) == "" {
		req.TimeField = "timestamp"
	}
	for _, p := range []string{req.EventField, req.DistinctField, req.TimeField} {
		if !validPath(p) {
			fail(c, http.StatusBadRequest, "invalid_field", "Field mappings must be valid dotted paths.")
			return
		}
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	m, err := h.store.CreateWebhookMapping(c.Request.Context(), store.WebhookMapping{
		Name:          req.Name,
		Slug:          req.Slug,
		EventField:    strings.TrimSpace(req.EventField),
		EventDefault:  strings.TrimSpace(req.EventDefault),
		DistinctField: strings.TrimSpace(req.DistinctField),
		TimeField:     strings.TrimSpace(req.TimeField),
		Enabled:       enabled,
	})
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "slug_in_use", "That webhook slug is already taken.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the webhook mapping.")
		return
	}
	c.JSON(http.StatusCreated, m)
}

func (h *handlers) updateWebhookMapping(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req struct {
		Name          *string `json:"name"`
		EventField    *string `json:"eventField"`
		EventDefault  *string `json:"eventDefault"`
		DistinctField *string `json:"distinctField"`
		TimeField     *string `json:"timeField"`
		Enabled       *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send webhook mapping fields as JSON.")
		return
	}
	if req.Name != nil {
		v := strings.TrimSpace(*req.Name)
		if v == "" || utf8.RuneCountInString(v) > 120 {
			fail(c, http.StatusBadRequest, "invalid_name", "Enter a mapping name up to 120 characters.")
			return
		}
		req.Name = &v
	}
	for _, p := range []*string{req.EventField, req.DistinctField, req.TimeField} {
		if p != nil && !validPath(strings.TrimSpace(*p)) {
			fail(c, http.StatusBadRequest, "invalid_field", "Field mappings must be valid dotted paths.")
			return
		}
	}
	m, err := h.store.UpdateWebhookMapping(c.Request.Context(), c.Param("id"), req.Name, req.EventField, req.EventDefault, req.DistinctField, req.TimeField, req.Enabled)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That webhook mapping does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the webhook mapping.")
		return
	}
	c.JSON(http.StatusOK, m)
}

func (h *handlers) deleteWebhookMapping(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteWebhookMapping(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That webhook mapping does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the webhook mapping.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func lookupDotted(obj map[string]any, dotted string) (any, bool) {
	if dotted == "" {
		return nil, false
	}
	var cur any = obj
	for _, part := range strings.Split(dotted, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func parseWebhookTime(raw any, fallback time.Time) time.Time {
	switch v := raw.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, v); err == nil {
				if t.After(fallback.Add(time.Hour)) {
					return fallback
				}
				return t.UTC()
			}
		}
	case float64:
		if v > 1e12 {
			t := time.UnixMilli(int64(v)).UTC()
			if t.After(fallback.Add(time.Hour)) {
				return fallback
			}
			return t
		}
		if v > 1e9 {
			t := time.Unix(int64(v), 0).UTC()
			if t.After(fallback.Add(time.Hour)) {
				return fallback
			}
			return t
		}
	}
	return fallback
}

func (h *handlers) ingestWebhook(c *gin.Context) {
	slug := strings.ToLower(strings.TrimSpace(c.Param("slug")))
	mapping, err := h.store.WebhookMappingBySlug(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That webhook endpoint does not exist or is disabled.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the webhook mapping.")
		return
	}
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "webhook")
	if !ok {
		return
	}
	if auth.ProjectID != mapping.ProjectID {
		fail(c, http.StatusForbidden, "forbidden", "This key does not belong to the webhook mapping's project.")
		return
	}
	out, ok := h.receiveWithAuth(c, "webhook", &auth, func(raw []byte, now time.Time) (events.Result, error) {
		var items []map[string]any
		trimmed := strings.TrimSpace(string(raw))
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal(raw, &items); err != nil {
				return events.Result{}, fmt.Errorf("malformed JSON array")
			}
		} else {
			var single map[string]any
			if err := json.Unmarshal(raw, &single); err != nil {
				return events.Result{}, fmt.Errorf("malformed JSON object")
			}
			items = []map[string]any{single}
		}
		if len(items) > events.MaxBatch {
			return events.Result{}, events.ErrTooMany
		}
		res := events.Result{}
		for _, item := range items {
			if item == nil {
				res.Dropped++
				res.Reason = "null item"
				continue
			}
			rawSize, _ := json.Marshal(item)
			if len(rawSize) > 64*1024 || len(item) > 500 {
				res.Dropped++
				res.Reason = "event too large"
				continue
			}
			name := mapping.EventDefault
			if v, found := lookupDotted(item, mapping.EventField); found {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && v != nil {
					name = s
				}
			}
			if utf8.RuneCountInString(name) > events.MaxNameLen {
				res.Dropped++
				res.Reason = "event name too long"
				continue
			}
			distinctID := ""
			if v, found := lookupDotted(item, mapping.DistinctField); found && v != nil {
				distinctID = strings.TrimSpace(fmt.Sprint(v))
				if utf8.RuneCountInString(distinctID) > events.MaxNameLen {
					distinctID = distinctID[:events.MaxNameLen]
				}
			}
			ts := now
			if v, found := lookupDotted(item, mapping.TimeField); found && v != nil {
				ts = parseWebhookTime(v, now)
			}
			dedupeID := ""
			if v, found := lookupDotted(item, "id"); found && v != nil {
				s := strings.TrimSpace(fmt.Sprint(v))
				if s != "" && utf8.RuneCountInString(s) <= events.MaxNameLen {
					dedupeID = s
				}
			}
			res.Events = append(res.Events, events.Event{
				Name:       name,
				Time:       ts,
				DistinctID: distinctID,
				DedupeID:   dedupeID,
				Props:      item,
			})
		}
		return res, nil
	})
	if !ok {
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"accepted": out.Accepted, "duplicates": out.Duplicates, "dropped": out.Dropped, "reason": out.Reason})
}

func (g *ingestGate) evictIngestKey(keyID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, v := range g.ingestKeys {
		if v.key.ID == keyID {
			delete(g.ingestKeys, k)
		}
	}
}

func (h *handlers) fieldRoleMap(c *gin.Context) map[string]string {
	out := map[string]string{}
	roles, err := h.store.ListEventFieldRoles(c.Request.Context())
	if err != nil {
		return out
	}
	for _, r := range roles {
		out[r.Key] = r.Role
	}
	return out
}

func isSensitiveWithRoles(key string, roles map[string]string) bool {
	if role, ok := roles[key]; ok && role == "personal" {
		return true
	}
	return sensitiveKey.MatchString(key)
}

func formatRetryAfter(sec int) string {
	if sec < 1 {
		sec = 1
	}
	return strconv.Itoa(sec)
}
