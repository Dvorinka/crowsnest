package telemetry

import (
	"net/url"
	"strings"
)

// Dependency is a normalized outbound call target derived from OTel span
// attributes. It never contains full URLs, credentials, paths or query text.
type Dependency struct {
	Type   string
	System string
	Target string
}

// Key is the stable low-cardinality entity key for this dependency.
func (d Dependency) Key() string {
	if d.System == "" {
		return d.Target
	}
	return d.System + ":" + d.Target
}

func depAttr(attrs map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(attrs[k]); v != "" {
			return v
		}
	}
	return ""
}

func cleanHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil {
			raw = u.Hostname()
		} else {
			return ""
		}
	} else {
		if i := strings.IndexAny(raw, "/?#"); i >= 0 {
			raw = raw[:i]
		}
		if i := strings.Index(raw, "@"); i >= 0 {
			raw = raw[i+1:]
		}
		if host, _, ok := strings.Cut(raw, ":"); ok && !strings.Contains(host, ".") && !strings.Contains(host, "//") {
			raw = host
		} else if h, p, err := splitHostPort(raw); err == nil {
			_ = p
			raw = h
		}
	}
	raw = strings.ToLower(strings.TrimSuffix(raw, "."))
	if raw == "" || len(raw) > 200 || strings.ContainsAny(raw, " \t\r\n'\"\\") {
		return ""
	}
	return raw
}

func splitHostPort(raw string) (string, string, error) {
	// Avoid net.SplitHostPort rejecting IPv6 without brackets; a conservative
	// host:port split is enough for lowercased telemetry targets.
	if i := strings.LastIndex(raw, ":"); i > 0 && !strings.Contains(raw, "]") {
		port := raw[i+1:]
		allDigits := port != ""
		for _, r := range port {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return raw[:i], port, nil
		}
	}
	return raw, "", nil
}

func cleanTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		raw = cleanHost(raw)
	}
	raw = strings.ToLower(raw)
	if len(raw) > 200 {
		raw = raw[:200]
	}
	return raw
}

// DeriveDependency classifies one span's outbound dependency from OTel
// semantic convention attributes, accepting stable and legacy names.
func DeriveDependency(attrs map[string]string) (Dependency, bool) {
	if len(attrs) == 0 {
		return Dependency{}, false
	}
	host := cleanHost(depAttr(attrs, "server.address", "net.peer.name", "http.host", "url.host", "url.full", "peer.service"))
	// More specific database / queue / RPC first.
	if system := strings.ToLower(depAttr(attrs, "db.system", "db.system.name")); system != "" {
		target := cleanTarget(depAttr(attrs, "db.namespace", "db.name"))
		if target == "" {
			target = host
		}
		if target == "" {
			target = system
		}
		return Dependency{Type: "database", System: system, Target: target}, true
	}
	if system := strings.ToLower(depAttr(attrs, "messaging.system")); system != "" || depAttr(attrs, "messaging.destination.name", "messaging.destination") != "" {
		if system == "" {
			system = "messaging"
		}
		target := cleanTarget(depAttr(attrs, "messaging.destination.name", "messaging.destination"))
		if target == "" {
			target = host
		}
		if target == "" {
			target = system
		}
		return Dependency{Type: "queue", System: system, Target: target}, true
	}
	if system := strings.ToLower(depAttr(attrs, "rpc.system")); system != "" || depAttr(attrs, "rpc.service") != "" {
		if system == "" {
			system = "rpc"
		}
		target := cleanTarget(depAttr(attrs, "rpc.service"))
		if target == "" {
			target = host
		}
		if target == "" {
			target = system
		}
		return Dependency{Type: "rpc", System: system, Target: target}, true
	}
	genAI := false
	for k := range attrs {
		if strings.HasPrefix(k, "gen_ai.") {
			genAI = true
			break
		}
	}
	if genAI {
		// GenAI without a more specific system is classified as an HTTP
		// dependency; target precedence is host then provider.
		provider := strings.ToLower(depAttr(attrs, "gen_ai.provider.name", "gen_ai.system"))
		target := host
		if target == "" {
			target = cleanTarget(provider)
		}
		if target == "" {
			target = cleanTarget(depAttr(attrs, "gen_ai.request.model"))
		}
		if target == "" {
			return Dependency{}, false
		}
		system := provider
		if system == "" {
			system = "genai"
		}
		return Dependency{Type: "http", System: system, Target: target}, true
	}
	if _, ok := attrs["http.request.method"]; ok || depAttr(attrs, "url.full", "http.route") != "" || host != "" {
		// Only treat server spans as dependencies when the role is client-like
		// or they carry url/peer evidence; the caller passes the effective kind
		// check separately, so derive here for client/http spans.
		if _, ok := attrs["http.route"]; ok {
			return Dependency{}, false
		}
		target := host
		if target == "" {
			target = cleanTarget(depAttr(attrs, "peer.service"))
		}
		if target == "" {
			return Dependency{}, false
		}
		return Dependency{Type: "http", System: "http", Target: target}, true
	}
	return Dependency{}, false
}
