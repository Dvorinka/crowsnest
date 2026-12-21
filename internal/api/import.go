package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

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
		case int:
			return v
		case int64:
			return int(v)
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
	switch v := m[key].(type) {
	case bool:
		return v
	case int:
		return v != 0
	case int64:
		return v != 0
	case float64:
		return v != 0
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	}
	return false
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
	var raw []any
	if values, ok := m["accepted_statuscodes"].([]any); ok {
		raw = values
	} else {
		text := kumaString(m, "accepted_statuscodes_json", "accepted_statuscodes")
		if text == "" || json.Unmarshal([]byte(text), &raw) != nil {
			return nil
		}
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

func kumaKeywordInverted(m map[string]any) bool {
	if kumaBool(m, "invertKeyword") || kumaBool(m, "invert_keyword") {
		return true
	}
	for _, key := range []string{"keyword", "keywords"} {
		raw := kumaString(m, key)
		var list []struct {
			Invert bool `json:"invert"`
		}
		if raw != "" && json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			return list[0].Invert
		}
	}
	return false
}

func kumaKeyword(m map[string]any) string {
	if kw := kumaString(m, "keyword"); kw != "" {
		// Newer Kuma stores keywords as a JSON string: [{"value":"...","invert":false}]
		var list []struct {
			Value string `json:"value"`
		}
		if strings.HasPrefix(kw, "[") && json.Unmarshal([]byte(kw), &list) == nil && len(list) > 0 {
			return list[0].Value
		}
		return kw
	}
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
			if kumaKeywordInverted(raw) {
				cfg["keywordType"] = "absent"
			}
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
		if kumaString(raw, "pushToken", "push_token") != "" {
			src.Notes = append(src.Notes, "push monitor keeps its Kuma token; point the client at the crowsnest push URL")
		} else {
			src.Notes = append(src.Notes, "push monitor gets a new crowsnest token; point the client at the crowsnest push URL")
		}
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
	if kumaInt(raw, "retry_interval", "resend_interval") > 0 {
		src.Notes = append(src.Notes, "Kuma retry/resend interval was not imported because crowsnest has no equivalent monitor setting")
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
	if !requireProjectWrite(c) {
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
	if len(list) > maxKumaImportMonitors {
		fail(c, http.StatusBadRequest, "too_many_monitors", "Import at most 500 monitors at once.")
		return
	}
	result, err := importKumaRows(c.Request.Context(), h.store, h.queue, list, false, "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load existing monitors.")
		return
	}
	imported := make([]gin.H, 0, len(result.Imported))
	for _, importedMonitor := range result.Imported {
		item, err := h.monitorJSON(c.Request.Context(), importedMonitor.Monitor)
		if err != nil {
			continue
		}
		if len(importedMonitor.Notes) > 0 {
			item["importNotes"] = importedMonitor.Notes
		}
		imported = append(imported, item)
	}
	skipped := make([]gin.H, 0, len(result.Skipped))
	for _, skip := range result.Skipped {
		skipped = append(skipped, gin.H{"name": skip.Name, "reason": skip.Reason})
	}
	c.JSON(http.StatusCreated, gin.H{"imported": imported, "skipped": skipped})
}
