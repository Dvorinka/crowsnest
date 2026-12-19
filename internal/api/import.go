package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

// Uptime Kuma import. Accepts a Kuma backup export ({"monitorList": [...]})
// or a bare array / {"monitors": [...]}. Only monitor types crowsnest can
// run are imported; everything else is reported, never silently dropped.

type kumaSource struct {
	Name    string
	Monitor store.Monitor
	Reason  string // skip reason when non-empty
	Notes   []string
}

func kumaString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func kumaInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
	}
	return 0
}

func kumaBool(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

func clamp(v, lo, hi, fallback int) int {
	if v <= 0 {
		return fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func kumaHeaders(m map[string]any) map[string]string {
	raw := kumaString(m, "headers")
	if raw == "" {
		return nil
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func kumaAccepted(m map[string]any) []string {
	raw, ok := m["accepted_statuscodes"].([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, v := range raw {
		out = append(out, fmt.Sprint(v))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func kumaKeyword(m map[string]any) string {
	if kw := kumaString(m, "keyword"); kw != "" {
		return kw
	}
	// Newer Kuma stores keywords as a JSON string: [{"value":"...","invert":false}]
	var list []struct {
		Value string `json:"value"`
	}
	if raw := kumaString(m, "keywords"); raw != "" && json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
		return list[0].Value
	}
	return kumaString(m, "expectedValue")
}

func hostOf(target string) string {
	if u, err := url.Parse(target); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return strings.Split(target, "/")[0]
}

func mapKumaMonitor(raw map[string]any) kumaSource {
	name := kumaString(raw, "name")
	src := kumaSource{Name: name}
	if name == "" {
		src.Reason = "monitor has no name"
		return src
	}
	if kumaBool(raw, "upsideDown") {
		src.Reason = "upsideDown (inverted) monitors are not supported"
		return src
	}
	cfg := map[string]any{}
	rawURL := kumaString(raw, "url", "hostname")
	typ := strings.ToLower(kumaString(raw, "type"))
	var target string
	switch typ {
	case "http", "https":
		src.Monitor.Type = "http"
		target = rawURL
	case "keyword":
		src.Monitor.Type = "keyword"
		target = rawURL
		if kw := kumaKeyword(raw); kw != "" {
			cfg["keyword"] = kw
		}
	case "json-query":
		src.Monitor.Type = "json"
		target = rawURL
		if p := kumaString(raw, "jsonPath", "json_path"); p != "" {
			cfg["jsonPath"] = p
		}
		if v := kumaString(raw, "expectedValue"); v != "" {
			cfg["expectedValue"] = v
		}
	case "ping":
		src.Monitor.Type = "ping"
		target = hostOf(rawURL)
	case "port":
		src.Monitor.Type = "tcp"
		target = hostOf(rawURL)
		if port := kumaInt(raw, "port"); port > 0 {
			cfg["port"] = port
		}
	case "dns":
		src.Monitor.Type = "dns"
		target = hostOf(rawURL)
		cfg["recordType"] = strings.ToUpper(kumaStringOr(raw, "A", "dns_resolve_type"))
		if v := kumaString(raw, "dns_expected", "expectedValue"); v != "" {
			cfg["expected"] = v
		}
	case "tls":
		src.Monitor.Type = "tls"
		target = hostOf(rawURL)
	case "push":
		src.Monitor.Type = "push"
		target = ""
		src.Notes = append(src.Notes, "push monitor gets a new crowsnest token; point the client at the crowsnest push URL")
	default:
		src.Reason = fmt.Sprintf("monitor type %q is not supported by crowsnest yet", typ)
		return src
	}
	if src.Monitor.Type != "push" && (target == "" || !validate.MonitorTarget(src.Monitor.Type, target)) {
		src.Reason = "monitor target is missing or invalid: " + target
		return src
	}
	if headers := kumaHeaders(raw); len(headers) > 0 {
		cfg["headers"] = headers
	}
	if codes := kumaAccepted(raw); codes != nil {
		cfg["acceptedStatuses"] = codes
	}
	if method := strings.ToUpper(kumaString(raw, "method")); method != "" && method != "GET" {
		cfg["method"] = method
	}
	if body := kumaString(raw, "body"); body != "" {
		cfg["body"] = body
	}
	if kumaString(raw, "authMethod") == "basic" {
		user, pass := kumaString(raw, "username"), kumaString(raw, "password")
		if user != "" {
			headers, _ := cfg["headers"].(map[string]string)
			if headers == nil {
				headers = map[string]string{}
			}
			headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
			cfg["headers"] = headers
		}
	} else if m := kumaString(raw, "authMethod"); m != "" && m != "none" {
		src.Notes = append(src.Notes, fmt.Sprintf("auth method %q was not imported", m))
	}
	config, _ := json.Marshal(cfg)
	src.Monitor = store.Monitor{
		Name:            name,
		Type:            src.Monitor.Type,
		Target:          target,
		IntervalSeconds: clamp(kumaInt(raw, "interval"), 5, 86400, 60),
		TimeoutSeconds:  clamp(kumaInt(raw, "timeout"), 1, 120, 10),
		Retries:         clamp(kumaInt(raw, "maxretries", "retries"), 0, 10, 0),
		Config:          config,
	}
	return src
}

func kumaStringOr(raw map[string]any, fallback string, keys ...string) string {
	if v := kumaString(raw, keys...); v != "" {
		return v
	}
	return fallback
}

func extractKumaMonitors(body []byte) ([]map[string]any, error) {
	var raw any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	collect := func(v any) ([]map[string]any, bool) {
		list, ok := v.([]any)
		if !ok {
			return nil, false
		}
		out := []map[string]any{}
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, true
	}
	switch v := raw.(type) {
	case []any:
		if out, ok := collect(v); ok {
			return out, nil
		}
	case map[string]any:
		for _, key := range []string{"monitorList", "monitors"} {
			if out, ok := collect(v[key]); ok {
				return out, nil
			}
		}
	}
	return nil, fmt.Errorf("expected a Kuma backup with a monitorList array")
}

func (h *handlers) importKuma(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	body, err := c.GetRawData()
	if err != nil || len(body) == 0 {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the Uptime Kuma backup JSON as the request body.")
		return
	}
	list, err := extractKumaMonitors(body)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_import", err.Error()+".")
		return
	}
	if len(list) > 500 {
		fail(c, http.StatusBadRequest, "too_many_monitors", "Import at most 500 monitors at once.")
		return
	}
	existing, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load existing monitors.")
		return
	}
	seen := map[string]bool{}
	for _, m := range existing {
		seen[strings.ToLower(m.Name)+"\x00"+m.Target] = true
	}
	imported := []gin.H{}
	skipped := []gin.H{}
	for _, raw := range list {
		src := mapKumaMonitor(raw)
		if src.Reason != "" {
			skipped = append(skipped, gin.H{"name": src.Name, "reason": src.Reason})
			continue
		}
		m := src.Monitor
		if seen[strings.ToLower(m.Name)+"\x00"+m.Target] {
			skipped = append(skipped, gin.H{"name": m.Name, "reason": "a monitor with this name and target already exists"})
			continue
		}
		// Link to a tracked domain when the target host matches one.
		if m.Type != "push" {
			if normalized, err := intel.NormalizeDomain(hostOf(m.Target)); err == nil {
				for _, candidate := range []string{normalized.Name, normalized.Registrable} {
					if d, err := h.store.DomainByName(c.Request.Context(), candidate); err == nil {
						m.DomainID = &d.ID
						break
					}
				}
			}
		}
		if m.Type == "push" {
			token, err := randomToken()
			if err != nil {
				skipped = append(skipped, gin.H{"name": m.Name, "reason": "could not generate a push token"})
				continue
			}
			var obj map[string]any
			_ = json.Unmarshal(m.Config, &obj)
			if obj == nil {
				obj = map[string]any{}
			}
			obj["pushToken"] = token
			m.Config, _ = json.Marshal(obj)
		}
		created, err := h.store.CreateMonitor(c.Request.Context(), m)
		if err != nil {
			skipped = append(skipped, gin.H{"name": m.Name, "reason": "database error"})
			continue
		}
		if !kumaBool(raw, "active") && raw["active"] != nil {
			_ = h.store.SetMonitorPaused(c.Request.Context(), created.ID, true)
			if refreshed, err := h.store.MonitorByID(c.Request.Context(), created.ID); err == nil {
				created = refreshed
			}
		}
		if h.queue != nil && created.Status != "paused" {
			_ = h.queue.Enqueue(c.Request.Context(), "monitor.check", map[string]string{"monitor_id": created.ID}, time.Now(), 3)
		}
		seen[strings.ToLower(m.Name)+"\x00"+m.Target] = true
		item, err := h.monitorJSON(c.Request.Context(), created)
		if err != nil {
			continue
		}
		if len(src.Notes) > 0 {
			item["importNotes"] = src.Notes
		}
		imported = append(imported, item)
	}
	c.JSON(http.StatusCreated, gin.H{"imported": imported, "skipped": skipped})
}
