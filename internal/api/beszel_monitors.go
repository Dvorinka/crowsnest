package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	neturl "net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

const maxBeszelMonitors = 500

type BeszelImportedMonitor struct {
	Monitor store.Monitor
	Action  string
	Notes   []string
}

type beszelMonitorMapping struct {
	monitor     store.Monitor
	active      bool
	activeKnown bool
	invertKnown bool
	warnings    []string
	skipReason  string
}

func importBeszelMonitors(ctx context.Context, st *store.Store, rows []map[string]any, dryRun bool, result *BeszelImportResult) error {
	existing, err := st.ListMonitors(ctx)
	if err != nil {
		return err
	}
	byName := map[string]store.Monitor{}
	bySource := map[string]store.Monitor{}
	for _, monitor := range existing {
		byName[kumaMonitorKey(monitor.Name, monitor.Target)] = monitor
		if monitor.Source != "" && monitor.SourceID != "" {
			bySource[beszelSourceKey(monitor.Source, monitor.SourceID)] = monitor
		}
	}
	seenSources := map[string]bool{}
	seenNames := map[string]bool{}
	for _, raw := range rows {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			beszelMonitorSkip(result, "", "monitor requires an id")
			continue
		}
		if seenSources[sourceID] {
			beszelMonitorSkip(result, sourceID, "duplicate Beszel monitor source id")
			continue
		}
		seenSources[sourceID] = true
		mapping := mapBeszelMonitor(raw)
		if mapping.skipReason != "" {
			beszelMonitorSkip(result, sourceID, mapping.skipReason)
			continue
		}
		for _, warning := range mapping.warnings {
			result.Warnings = append(result.Warnings, "Beszel monitor "+sourceID+": "+warning)
		}
		monitor := mapping.monitor
		monitor.Source = beszelImportSource
		monitor.SourceID = sourceID
		key := kumaMonitorKey(monitor.Name, monitor.Target)
		if seenNames[key] {
			beszelMonitorSkip(result, sourceID, "duplicate normalized monitor name and target")
			continue
		}
		seenNames[key] = true

		current, found := bySource[beszelSourceKey(monitor.Source, monitor.SourceID)]
		action := "created"
		if found {
			action = "updated"
		} else if candidate, ok := byName[key]; ok {
			if candidate.SourceID != "" || (candidate.Source != "" && candidate.Source != beszelImportSource) {
				beszelMonitorSkip(result, sourceID, "monitor name and target belong to another import source")
				continue
			}
			current, found, action = candidate, true, "adopted"
		}
		if found {
			if other, ok := byName[key]; ok && other.ID != current.ID {
				beszelMonitorSkip(result, sourceID, "monitor name and target conflict with another row")
				continue
			}
			monitor = mergeKumaMonitor(current, monitor)
			if monitor.Type == "keyword" && current.Type == "keyword" && !mapping.invertKnown {
				monitor.Config = beszelPreserveKeywordType(current.Config, monitor.Config)
			}
		}
		if monitor.DomainID == nil {
			domainID, err := beszelMonitorDomainID(ctx, st, monitor.Target)
			if err != nil {
				return err
			}
			monitor.DomainID = domainID
		}

		needsPause := false
		if !mapping.activeKnown {
			if found {
				result.Warnings = append(result.Warnings, "Beszel monitor "+sourceID+": invalid or missing active value; existing pause state was preserved")
			} else {
				result.Warnings = append(result.Warnings, "Beszel monitor "+sourceID+": invalid or missing active value; new monitor was created active")
				monitor.Status = "up"
			}
		} else if !mapping.active {
			if found {
				needsPause = current.Status != "paused"
			} else {
				monitor.Status = "paused"
			}
		} else if !found {
			monitor.Status = "up"
		}
		if found && kumaMonitorImportEqual(current, monitor) && !needsPause {
			continue
		}
		if dryRun {
			if needsPause {
				monitor.Status = "paused"
			}
			result.ImportedMonitors = append(result.ImportedMonitors, BeszelImportedMonitor{Monitor: monitor, Action: action, Notes: []string{}})
			result.Monitors++
			continue
		}

		if found {
			updated, err := st.UpdateMonitorImport(ctx, monitor)
			if err != nil {
				beszelMonitorSkip(result, sourceID, "database error")
				continue
			}
			monitor = updated
			if needsPause {
				if err := st.SetMonitorPaused(ctx, monitor.ID, true); err != nil {
					return fmt.Errorf("pause Beszel monitor %s: %w", sourceID, err)
				}
				if refreshed, err := st.MonitorByID(ctx, monitor.ID); err == nil {
					monitor = refreshed
				}
			}
		} else {
			created, err := st.CreateMonitor(ctx, monitor)
			if err != nil {
				beszelMonitorSkip(result, sourceID, "database error")
				continue
			}
			monitor = created
			if mapping.activeKnown && !mapping.active {
				if err := st.SetMonitorPaused(ctx, monitor.ID, true); err != nil {
					return fmt.Errorf("pause Beszel monitor %s: %w", sourceID, err)
				}
				if refreshed, err := st.MonitorByID(ctx, monitor.ID); err == nil {
					monitor = refreshed
				}
			}
		}
		if found {
			oldKey := kumaMonitorKey(current.Name, current.Target)
			if oldKey != key {
				if old, ok := byName[oldKey]; ok && old.ID == current.ID {
					delete(byName, oldKey)
				}
			}
		}
		byName[key] = monitor
		bySource[beszelSourceKey(monitor.Source, monitor.SourceID)] = monitor
		result.ImportedMonitors = append(result.ImportedMonitors, BeszelImportedMonitor{Monitor: monitor, Action: action, Notes: []string{}})
		result.Monitors++
	}
	return nil
}

func beszelMonitorSkip(result *BeszelImportResult, sourceID, reason string) {
	name := "monitor"
	if sourceID != "" {
		name += ":" + sourceID
	}
	result.SkippedMonitors = append(result.SkippedMonitors, BeszelImportSkipped{Name: name, Reason: reason})
	result.Warnings = append(result.Warnings, "Beszel "+name+": "+reason)
}

func mapBeszelMonitor(raw map[string]any) beszelMonitorMapping {
	out := beszelMonitorMapping{warnings: []string{}}
	out.active, out.activeKnown = beszelBoolField(raw, "active")
	name := kumaString(raw, "name")
	if name == "" || utf8.RuneCountInString(name) > 120 {
		out.skipReason = "monitor name is empty or too long"
		return out
	}
	typ := strings.ToLower(kumaString(raw, "type"))
	if typ == "" {
		out.skipReason = "monitor type is required"
		return out
	}
	cfg := map[string]any{}
	mapped := map[string]bool{
		"id": true, "name": true, "type": true, "active": true,
		"interval": true, "timeout": true, "retries": true,
	}
	target := ""
	switch typ {
	case "http", "https":
		if reason := beszelMonitorTLSOption(raw); reason != "" {
			out.skipReason = reason
			return out
		}
		if reason := beszelMonitorRedirectOption(raw); reason != "" {
			out.skipReason = reason
			return out
		}
		rawURL := kumaString(raw, "url")
		if rawURL == "" {
			out.skipReason = "HTTP monitor URL is required"
			return out
		}
		target = beszelMonitorURL(rawURL, typ)
		out.monitor.Type = "http"
		cfg["acceptedStatuses"] = []string{"200-299"}
		mapped["url"] = true
		mapped["method"] = true
		mapped["headers"] = true
		mapped["body"] = true
		mapped["max_redirects"] = true
		mapped["ignore_tls_error"] = true
	case "tcp":
		target = kumaString(raw, "hostname")
		if target == "" {
			target = kumaString(raw, "url")
		}
		out.monitor.Type = "tcp"
		mapped["hostname"] = true
		mapped["url"] = true
		mapped["port"] = true
		if port, ok := beszelInt(raw, "port"); ok && port > 0 {
			cfg["port"] = port
		} else if beszelFieldPresent(raw, "port") {
			out.warnings = append(out.warnings, "invalid port; crowsnest default was retained")
		}
	case "ping":
		target = kumaString(raw, "hostname")
		if target == "" {
			target = kumaString(raw, "url")
		}
		target = beszelMonitorHost(target)
		out.monitor.Type = "ping"
		mapped["hostname"] = true
		mapped["url"] = true
	case "dns":
		if kumaString(raw, "dns_resolve_server") != "" {
			out.skipReason = "custom DNS resolvers are not supported by the crowsnest monitor model"
			return out
		}
		target = kumaString(raw, "hostname")
		if target == "" {
			target = kumaString(raw, "url")
		}
		target = beszelMonitorHost(target)
		out.monitor.Type = "dns"
		recordType := strings.ToUpper(kumaStringOr(raw, "A", "dns_resolver_mode"))
		if !beszelDNSRecordType(recordType) {
			out.skipReason = "DNS record type is not supported by crowsnest"
			return out
		}
		cfg["recordType"] = recordType
		mapped["hostname"] = true
		mapped["url"] = true
		mapped["dns_resolver_mode"] = true
		mapped["dns_resolve_server"] = true
	case "keyword", "json-query":
		if method := strings.ToUpper(kumaString(raw, "method")); method != "" && method != "GET" {
			out.skipReason = "keyword and JSON body checks require GET in crowsnest"
			return out
		}
		if reason := beszelMonitorTLSOption(raw); reason != "" {
			out.skipReason = reason
			return out
		}
		if reason := beszelMonitorRedirectOption(raw); reason != "" {
			out.skipReason = reason
			return out
		}
		rawURL := kumaString(raw, "url")
		if rawURL == "" {
			out.skipReason = "HTTP monitor URL is required"
			return out
		}
		target = beszelMonitorURL(rawURL, "https")
		cfg["acceptedStatuses"] = []string{"200-299"}
		mapped["url"] = true
		mapped["method"] = true
		mapped["headers"] = true
		mapped["body"] = true
		mapped["max_redirects"] = true
		mapped["ignore_tls_error"] = true
		if typ == "keyword" {
			out.monitor.Type = "keyword"
			cfg["keyword"] = kumaString(raw, "keyword")
			value, exists := raw["invert_keyword"]
			if !exists || value == nil {
				out.warnings = append(out.warnings, "invalid or missing invert_keyword; new monitors use present-keyword behavior, while updates preserve the existing keyword match state")
			} else {
				invert, known := beszelBoolField(raw, "invert_keyword")
				out.invertKnown = known
				if !known {
					out.warnings = append(out.warnings, "invalid or missing invert_keyword; new monitors use present-keyword behavior, while updates preserve the existing keyword match state")
				} else if invert {
					cfg["keywordType"] = "absent"
				}
			}
			mapped["keyword"] = true
			mapped["invert_keyword"] = true
		} else {
			if kumaString(raw, "json_query") == "" {
				out.skipReason = "JSON query path is required"
				return out
			}
			out.monitor.Type = "json"
			cfg["jsonPath"] = kumaString(raw, "json_query")
			if expected := kumaString(raw, "expected_value"); expected != "" {
				cfg["expectedValue"] = expected
			}
			mapped["json_query"] = true
			mapped["expected_value"] = true
		}
	case "websocket-upgrade":
		target = kumaString(raw, "url")
		out.monitor.Type = "websocket"
		mapped["url"] = true
	default:
		switch typ {
		case "mysql", "postgresql", "postgres", "redis", "mongodb", "sqlserver", "oracledb":
			out.skipReason = "database connection profiles and credentials are not imported"
		case "smtp":
			out.skipReason = "SMTP protocol semantics differ; monitor was not imported"
		default:
			out.skipReason = fmt.Sprintf("monitor type %q is not supported by crowsnest yet", typ)
		}
		return out
	}
	if target == "" || !validate.MonitorTarget(out.monitor.Type, target) {
		out.skipReason = "monitor target is missing or invalid"
		return out
	}
	out.monitor.Name = name
	out.monitor.Target = target
	out.monitor.IntervalSeconds, out.warnings = beszelMonitorNumber(raw, "interval", 60, 5, 86400, out.warnings)
	out.monitor.TimeoutSeconds, out.warnings = beszelMonitorNumber(raw, "timeout", 10, 1, 120, out.warnings)
	out.monitor.Retries, out.warnings = beszelMonitorNumber(raw, "retries", 0, 0, 10, out.warnings)
	if mapped["method"] {
		if method := strings.ToUpper(kumaString(raw, "method")); method != "" && method != "GET" {
			cfg["method"] = method
		}
	}
	if mapped["body"] {
		if body := kumaString(raw, "body"); body != "" {
			cfg["body"] = body
		}
	}
	if mapped["headers"] && beszelFieldPresent(raw, "headers") {
		if headers := kumaHeaders(raw); len(headers) > 0 {
			cfg["headers"] = headers
		} else {
			out.warnings = append(out.warnings, "headers were not valid JSON and were not imported")
		}
	}
	out.monitor.Config, _ = json.Marshal(cfg)
	var unsupported []string
	for key := range raw {
		if !mapped[key] && beszelFieldPresent(raw, key) {
			unsupported = append(unsupported, key)
		}
	}
	sort.Strings(unsupported)
	if len(unsupported) > 0 {
		out.warnings = append(out.warnings, "unsupported fields were not imported: "+strings.Join(unsupported, ", "))
	}
	return out
}

// beszelPreserveKeywordType rewrites a keyword monitor config so the existing
// match mode survives when the source value is missing or invalid.
func beszelPreserveKeywordType(existing, incoming json.RawMessage) json.RawMessage {
	var existingConfig, incomingConfig map[string]any
	if json.Unmarshal(existing, &existingConfig) != nil || existingConfig == nil {
		return incoming
	}
	if json.Unmarshal(incoming, &incomingConfig) != nil || incomingConfig == nil {
		incomingConfig = map[string]any{}
	}
	if keywordType, ok := existingConfig["keywordType"]; ok {
		incomingConfig["keywordType"] = keywordType
	} else {
		delete(incomingConfig, "keywordType")
	}
	config, err := json.Marshal(incomingConfig)
	if err != nil {
		return incoming
	}
	return config
}

func beszelMonitorTLSOption(raw map[string]any) string {
	value, exists := raw["ignore_tls_error"]
	if !exists || value == nil {
		return ""
	}
	enabled, known := beszelBoolField(raw, "ignore_tls_error")
	if !known {
		return "ignore_tls_error has an invalid value; monitor was not imported"
	}
	if enabled {
		return "ignore_tls_error is not supported; monitor was not imported"
	}
	return ""
}

func beszelMonitorRedirectOption(raw map[string]any) string {
	value, exists := raw["max_redirects"]
	if !exists || value == nil {
		return ""
	}
	redirects, ok := beszelInt(raw, "max_redirects")
	if !ok {
		return "max_redirects has an invalid value; monitor was not imported"
	}
	if redirects != 0 && redirects != 10 {
		return "max_redirects differs from the crowsnest default; monitor was not imported"
	}
	return ""
}

func beszelMonitorNumber(raw map[string]any, key string, fallback, low, high int, warnings []string) (int, []string) {
	value, ok := beszelInt(raw, key)
	if !ok {
		if beszelFieldPresent(raw, key) {
			warnings = append(warnings, "invalid "+key+"; crowsnest default was retained")
		}
		return fallback, warnings
	}
	if value < low || value > high {
		warnings = append(warnings, key+" was clamped to crowsnest limits")
	}
	return clamp(value, low, high, fallback), warnings
}

func beszelMonitorURL(raw, scheme string) string {
	value := strings.TrimSpace(raw)
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		value = scheme + "://" + value
	}
	return value
}

func beszelMonitorHost(target string) string {
	target = strings.TrimSpace(target)
	if parsed, err := neturl.Parse(target); err == nil && parsed.Hostname() != "" {
		return parsed.Hostname()
	}
	if host, _, err := net.SplitHostPort(target); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(strings.Split(target, "/")[0], "[]")
}

func beszelDNSRecordType(value string) bool {
	switch value {
	case "A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV":
		return true
	default:
		return false
	}
}

func beszelMonitorDomainID(ctx context.Context, st *store.Store, target string) (*string, error) {
	normalized, err := intel.NormalizeDomain(beszelMonitorHost(target))
	if err != nil {
		return nil, nil
	}
	for _, candidate := range []string{normalized.Name, normalized.Registrable} {
		domain, err := st.DomainByName(ctx, candidate)
		if err == nil {
			return &domain.ID, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return nil, nil
}
