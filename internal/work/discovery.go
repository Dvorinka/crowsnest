package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type discoveryConfig struct {
	Paths       []string `json:"paths"`
	Names       []string `json:"names"`
	Name        string   `json:"name"`
	RecordType  string   `json:"recordType"`
	Port        int      `json:"port"`
	Socket      string   `json:"socket"`
	Scheme      string   `json:"scheme"`
	MetricsPath string   `json:"metricsPath"`
}

func parseDiscoveryConfig(disc store.ScrapeDiscovery) (discoveryConfig, []metrics.RelabelRule, string, string, error) {
	var cfg discoveryConfig
	if len(disc.Config) > 0 {
		if err := json.Unmarshal(disc.Config, &cfg); err != nil {
			return cfg, nil, "", "", fmt.Errorf("decode discovery config: %w", err)
		}
	}
	var relabel []metrics.RelabelRule
	if len(disc.Relabel) > 0 {
		if err := json.Unmarshal(disc.Relabel, &relabel); err != nil {
			return cfg, nil, "", "", fmt.Errorf("decode discovery relabel rules: %w", err)
		}
	}
	scheme := strings.ToLower(strings.TrimSpace(cfg.Scheme))
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return cfg, nil, "", "", fmt.Errorf("discovery scheme %q must be http or https", scheme)
	}
	metricsPath := strings.TrimSpace(cfg.MetricsPath)
	if metricsPath == "" {
		metricsPath = "/metrics"
	}
	if !strings.HasPrefix(metricsPath, "/") {
		return cfg, nil, "", "", fmt.Errorf("discovery metricsPath %q must start with /", metricsPath)
	}
	return cfg, relabel, scheme, metricsPath, nil
}

// ResolveDiscovery resolves one project discovery config into concrete scrape
// targets. File and Docker discovery stay disabled unless the operator
// allow-listed local paths; DNS answers are checked through safenet.
func ResolveDiscovery(ctx context.Context, d Deps, disc store.ScrapeDiscovery) ([]store.DiscoveredScrapeTarget, error) {
	cfg, relabel, scheme, metricsPath, err := parseDiscoveryConfig(disc)
	if err != nil {
		return nil, err
	}
	var groups []metrics.SDGroup
	switch strings.ToLower(strings.TrimSpace(disc.Kind)) {
	case "file":
		groups, err = resolveFileDiscovery(cfg, d.FileSDAllowedRoots)
	case "dns":
		groups, err = resolveDNSDiscovery(ctx, cfg, d)
	case "docker":
		groups, err = resolveDockerDiscovery(ctx, cfg, d.DockerSDAllowedSockets)
	default:
		return nil, fmt.Errorf("unknown discovery kind %q", disc.Kind)
	}
	if err != nil {
		return nil, err
	}
	return buildDiscoveredTargets(disc, groups, relabel, scheme, metricsPath)
}

func hasGlobMeta(path string) bool {
	return strings.ContainsAny(path, "*?[")
}

func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func allowedLocalPath(path string, roots []string, allowPathItself bool) (string, error) {
	if len(roots) == 0 {
		return "", errors.New("discovery is disabled on this server; configure an operator allow-list")
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("discovery path %q must be absolute", path)
	}
	clean := filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		resolved = clean
	}
	for _, root := range roots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			realRoot = filepath.Clean(root)
		}
		if withinRoot(realRoot, resolved) && (allowPathItself || resolved != realRoot) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("discovery path %q is not allowed by the operator allow-list", path)
}

func resolveFileDiscovery(cfg discoveryConfig, roots []string) ([]metrics.SDGroup, error) {
	if len(roots) == 0 {
		return nil, errors.New("file discovery is disabled on this server; set CROWSNEST_SCRAPE_FILE_SD_ROOTS to allow-list directories")
	}
	if len(cfg.Paths) == 0 {
		return nil, errors.New("file discovery requires at least one absolute paths entry")
	}
	var out []metrics.SDGroup
	for _, raw := range cfg.Paths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !filepath.IsAbs(raw) {
			return nil, fmt.Errorf("file discovery path %q must be absolute", raw)
		}
		if hasGlobMeta(raw) {
			matches, err := filepath.Glob(raw)
			if err != nil {
				return nil, fmt.Errorf("file discovery glob %q: %w", raw, err)
			}
			for _, match := range matches {
				path, err := allowedLocalPath(match, roots, true)
				if err != nil {
					return nil, err
				}
				groups, err := metrics.ResolveFileSD(path)
				if err != nil {
					return nil, fmt.Errorf("resolve file discovery %q: %w", match, err)
				}
				out = append(out, groups...)
			}
			continue
		}
		path, err := allowedLocalPath(raw, roots, true)
		if err != nil {
			return nil, err
		}
		groups, err := metrics.ResolveFileSD(path)
		if err != nil {
			return nil, fmt.Errorf("resolve file discovery %q: %w", raw, err)
		}
		out = append(out, groups...)
	}
	return out, nil
}

func discoveryResolver(addr string) *net.Resolver {
	server := strings.TrimSpace(addr)
	if server == "" {
		server = "1.1.1.1:53"
	}
	if _, _, err := net.SplitHostPort(server); err != nil {
		server = net.JoinHostPort(server, "53")
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			if network != "tcp" {
				network = "udp"
			}
			d := &net.Dialer{Timeout: 5 * time.Second}
			return d.DialContext(ctx, network, server)
		},
	}
}

func resolveDNSDiscovery(ctx context.Context, cfg discoveryConfig, d Deps) ([]metrics.SDGroup, error) {
	names := make([]string, 0, len(cfg.Names)+1)
	for _, n := range cfg.Names {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	if n := strings.TrimSpace(cfg.Name); n != "" {
		names = append(names, n)
	}
	if len(names) == 0 {
		return nil, errors.New("DNS discovery requires at least one name")
	}
	recordType := strings.ToUpper(strings.TrimSpace(cfg.RecordType))
	if recordType == "" {
		recordType = "A"
	}
	if recordType != "A" && recordType != "AAAA" && recordType != "SRV" {
		return nil, fmt.Errorf("DNS discovery recordType %q must be A, AAAA or SRV", recordType)
	}
	port := cfg.Port
	if port == 0 {
		port = 80
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("DNS discovery port %d is out of range", port)
	}
	resolver := discoveryResolver(d.DNSResolver)
	safe := &safenet.Dialer{AllowPrivate: d.AllowPrivate, Resolver: resolver, Timeout: 5 * time.Second}
	var out []metrics.SDGroup
	for _, name := range names {
		targets, err := metrics.ResolveDNSSD(ctx, resolver, name, recordType, port)
		if err != nil {
			return nil, fmt.Errorf("DNS discovery %q: %w", name, err)
		}
		for _, target := range targets {
			host, _, err := net.SplitHostPort(target)
			if err != nil {
				return nil, fmt.Errorf("DNS discovery %q returned invalid target %q", name, target)
			}
			// Resolve/validate through safenet so a private or reserved answer is
			// rejected unless the operator explicitly allows private targets.
			if _, err := safe.CheckHost(ctx, host); err != nil {
				return nil, fmt.Errorf("DNS discovery %q blocked by safenet: %w", name, err)
			}
			out = append(out, metrics.SDGroup{
				Targets: []string{target},
				Labels:  map[string]string{"__meta_dns_name": name},
			})
		}
	}
	return out, nil
}

func resolveDockerDiscovery(ctx context.Context, cfg discoveryConfig, sockets []string) ([]metrics.SDGroup, error) {
	socket := strings.TrimSpace(cfg.Socket)
	if socket == "" {
		socket = "/var/run/docker.sock"
	}
	allowed, err := allowedLocalPath(socket, sockets, true)
	if err != nil {
		if len(sockets) == 0 {
			return nil, errors.New("docker discovery is disabled on this server; set CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS to allow-list sockets")
		}
		return nil, err
	}
	groups, err := metrics.ResolveDockerSD(ctx, allowed)
	if err != nil {
		return nil, fmt.Errorf("resolve docker discovery: %w", err)
	}
	return groups, nil
}

func buildScrapeURL(scheme, address, path string) (string, error) {
	address = strings.TrimSpace(address)
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "" {
		scheme = "http"
	}
	if path = strings.TrimSpace(path); path == "" {
		path = "/metrics"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("invalid scrape address %q", address)
		}
		scheme = strings.ToLower(u.Scheme)
		if u.Path != "" && u.Path != "/" {
			path = u.Path
		}
		address = u.Host
	}
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid scrape scheme %q", scheme)
	}
	if address == "" {
		return "", errors.New("empty scrape address")
	}
	u := &url.URL{Scheme: scheme, Host: address, Path: path}
	return u.String(), nil
}

func buildDiscoveredTargets(disc store.ScrapeDiscovery, groups []metrics.SDGroup, relabel []metrics.RelabelRule, defaultScheme, defaultPath string) ([]store.DiscoveredScrapeTarget, error) {
	seen := map[string]bool{}
	out := make([]store.DiscoveredScrapeTarget, 0)
	for _, group := range groups {
		base := map[string]string{}
		for k, v := range disc.Labels {
			base[k] = v
		}
		for k, v := range group.Labels {
			base[k] = v
		}
		if base["__scheme__"] == "" {
			base["__scheme__"] = defaultScheme
		}
		if base["__metrics_path__"] == "" {
			base["__metrics_path__"] = defaultPath
		}
		for _, target := range group.Targets {
			target = strings.TrimSpace(target)
			if target == "" {
				continue
			}
			labels := make(map[string]string, len(base)+1)
			for k, v := range base {
				labels[k] = v
			}
			labels["__address__"] = target
			if len(relabel) > 0 {
				var keep bool
				labels, keep = metrics.ApplyRelabel(labels, relabel)
				if !keep {
					continue
				}
			}
			rawURL, err := buildScrapeURL(labels["__scheme__"], labels["__address__"], labels["__metrics_path__"])
			if err != nil {
				return nil, fmt.Errorf("discovery %s: %w", disc.Name, err)
			}
			if seen[rawURL] {
				continue
			}
			seen[rawURL] = true
			userLabels := map[string]string{}
			for k, v := range labels {
				if strings.HasPrefix(k, "__") || k == "" || v == "" {
					continue
				}
				userLabels[k] = v
			}
			name := disc.Name + " " + target
			if len(name) > 120 {
				name = name[:120]
			}
			out = append(out, store.DiscoveredScrapeTarget{
				Key:             rawURL,
				Name:            name,
				Job:             disc.Job,
				URL:             rawURL,
				IntervalSeconds: disc.IntervalSeconds,
				TimeoutSeconds:  disc.TimeoutSeconds,
				Labels:          userLabels,
			})
		}
	}
	return out, nil
}

// RefreshScrapeDiscovery resolves one config and reconciles its generated
// scrape targets. Failures are stored on the config and returned so callers
// can log; existing targets are left as-is if resolution fails.
func RefreshScrapeDiscovery(ctx context.Context, d Deps, disc store.ScrapeDiscovery, now time.Time) (int, error) {
	if d.Store == nil {
		return 0, errors.New("discovery refresh: store unavailable")
	}
	workspaceID := disc.WorkspaceID
	if workspaceID == "" {
		project, err := d.Store.ProjectByID(ctx, disc.ProjectID)
		if err == nil {
			workspaceID = project.WorkspaceID
		}
	}
	scoped := d.Store.ForProject(disc.ProjectID).ForWorkspace(workspaceID)
	pCtx := store.WithProject(store.WithWorkspace(ctx, workspaceID), disc.ProjectID)
	targets, err := ResolveDiscovery(ctx, d, disc)
	if err == nil {
		var n int
		n, err = scoped.ReplaceDiscoveredScrapeTargets(pCtx, disc.ID, targets)
		if err == nil {
			_ = scoped.RecordScrapeDiscoveryOutcome(pCtx, disc.ID, "", n, now)
			return n, nil
		}
	}
	_ = scoped.RecordScrapeDiscoveryOutcome(pCtx, disc.ID, err.Error(), 0, now)
	return 0, err
}

func refreshDueScrapes(ctx context.Context, d Deps, now time.Time) {
	if d.Store == nil {
		return
	}
	discoveries, err := d.Store.ListDueScrapeDiscoveries(ctx, now)
	if err != nil {
		if d.Log != nil {
			d.Log.Warn("list due scrape discoveries", "error", err)
		}
		return
	}
	for _, disc := range discoveries {
		if ctx.Err() != nil {
			return
		}
		if _, err := RefreshScrapeDiscovery(ctx, d, disc, now); err != nil && d.Log != nil {
			d.Log.Warn("refresh scrape discovery", "discovery", disc.Name, "kind", disc.Kind, "error", err)
		}
	}
}
