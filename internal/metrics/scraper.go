package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/textparse"
	"gopkg.in/yaml.v3"
)

const MaxScrapeBytes = 10 << 20 // 10 MiB per target response

type ScrapeSpec struct {
	Job         string
	URL         string
	Labels      map[string]string
	BearerToken string
	Relabel     []RelabelRule
}

type ScrapeResult struct {
	Samples    []Sample
	Metadata   []MetricMetadata
	Up         bool
	DurationMS int
	Error      string
}

type RelabelRule struct {
	Action       string   `yaml:"action" json:"action"`
	SourceLabels []string `yaml:"source_labels" json:"sourceLabels"`
	Separator    string   `yaml:"separator" json:"separator"`
	TargetLabel  string   `yaml:"target_label" json:"targetLabel"`
	Regex        string   `yaml:"regex" json:"regex"`
	Replacement  string   `yaml:"replacement" json:"replacement"`
}

// ApplyRelabel evaluates common Prometheus relabel actions against a label map.
// Returns (labels, true) to keep the series or (nil, false) to drop it.
func ApplyRelabel(in map[string]string, rules []RelabelRule) (map[string]string, bool) {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	for _, r := range rules {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if action == "" {
			action = "replace"
		}
		sep := r.Separator
		if sep == "" {
			sep = ";"
		}
		pat := r.Regex
		if pat == "" {
			pat = "(.*)"
		}
		re, err := regexp.Compile("^(?:" + pat + ")$")
		if err != nil {
			continue
		}
		repl := r.Replacement
		if repl == "" {
			repl = "$1"
		}
		joined := func() string {
			vals := make([]string, len(r.SourceLabels))
			for i, name := range r.SourceLabels {
				vals[i] = out[name]
			}
			return strings.Join(vals, sep)
		}
		switch action {
		case "replace":
			if r.TargetLabel == "" || r.TargetLabel == ProjectLabel {
				continue
			}
			src := joined()
			if m := re.FindStringSubmatchIndex(src); m != nil {
				val := string(re.ExpandString(nil, repl, src, m))
				if val == "" {
					delete(out, r.TargetLabel)
				} else {
					out[r.TargetLabel] = val
				}
			}
		case "keep":
			if !re.MatchString(joined()) {
				return nil, false
			}
		case "drop":
			if re.MatchString(joined()) {
				return nil, false
			}
		case "labeldrop":
			for k := range out {
				if re.MatchString(k) && k != "__name__" {
					delete(out, k)
				}
			}
		case "labelkeep":
			for k := range out {
				if k != "__name__" && !re.MatchString(k) {
					delete(out, k)
				}
			}
		}
	}
	return out, true
}

func instanceOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

// ScrapeOnce fetches and parses one Prometheus/OpenMetrics exposition endpoint
// using the caller's safenet-configured HTTP client.
func ScrapeOnce(ctx context.Context, client *http.Client, spec ScrapeSpec) ScrapeResult {
	start := time.Now()
	nowMS := start.UnixMilli()
	instance := instanceOfURL(spec.URL)
	baseLabels := map[string]string{
		"job":      spec.Job,
		"instance": instance,
	}
	for k, v := range spec.Labels {
		if k != "" && k != ProjectLabel && k != "__name__" && v != "" {
			baseLabels[k] = v
		}
	}
	finish := func(up bool, samples []Sample, metas []MetricMetadata, errMsg string) ScrapeResult {
		dur := time.Since(start)
		upVal := 0.0
		if up {
			upVal = 1.0
		}
		makeSynth := func(name string, val float64) Sample {
			lbls := make([]Label, 0, len(baseLabels)+1)
			lbls = append(lbls, Label{Name: "__name__", Value: name})
			for k, v := range baseLabels {
				lbls = append(lbls, Label{Name: k, Value: v})
			}
			return Sample{Labels: lbls, TimestampMS: nowMS, Value: val}
		}
		samples = append(samples,
			makeSynth("up", upVal),
			makeSynth("scrape_duration_seconds", dur.Seconds()),
		)
		return ScrapeResult{
			Samples:    samples,
			Metadata:   metas,
			Up:         up,
			DurationMS: int(dur.Milliseconds()),
			Error:      errMsg,
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return finish(false, nil, nil, err.Error())
	}
	req.Header.Set("Accept", "application/openmetrics-text;version=1.0.0;q=0.5,text/plain;version=0.0.4;q=0.4,*/*;q=0.1")
	if spec.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+spec.BearerToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return finish(false, nil, nil, err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return finish(false, nil, nil, fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxScrapeBytes+1))
	if err != nil {
		return finish(false, nil, nil, err.Error())
	}
	if len(body) > MaxScrapeBytes {
		return finish(false, nil, nil, "scrape body exceeded 10 MiB")
	}

	p, err := textparse.New(body, resp.Header.Get("Content-Type"), labels.NewSymbolTable(), textparse.ParserOptions{
		FallbackContentType: "text/plain; version=0.0.4",
	})
	if err != nil {
		return finish(false, nil, nil, err.Error())
	}
	var samples []Sample
	metaByFamily := map[string]*MetricMetadata{}
	var lset labels.Labels
	for {
		entry, err := p.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return finish(false, nil, nil, fmt.Sprintf("parse exposition: %v", err))
		}
		switch entry {
		case textparse.EntryHelp:
			mname, help := p.Help()
			name := string(mname)
			m := metaByFamily[name]
			if m == nil {
				m = &MetricMetadata{MetricFamilyName: name}
				metaByFamily[name] = m
			}
			m.Help = string(help)
		case textparse.EntryType:
			mname, typ := p.Type()
			name := string(mname)
			m := metaByFamily[name]
			if m == nil {
				m = &MetricMetadata{MetricFamilyName: name}
				metaByFamily[name] = m
			}
			m.Type = string(typ)
		case textparse.EntryUnit:
			mname, unit := p.Unit()
			name := string(mname)
			m := metaByFamily[name]
			if m == nil {
				m = &MetricMetadata{MetricFamilyName: name}
				metaByFamily[name] = m
			}
			m.Unit = string(unit)
		case textparse.EntrySeries:
			_, tsPtr, val := p.Series()
			p.Labels(&lset)
			lblMap := make(map[string]string, lset.Len()+len(baseLabels))
			for k, v := range baseLabels {
				lblMap[k] = v
			}
			lset.Range(func(l labels.Label) {
				if l.Name != ProjectLabel {
					lblMap[l.Name] = l.Value
				}
			})
			if len(spec.Relabel) > 0 {
				var keep bool
				lblMap, keep = ApplyRelabel(lblMap, spec.Relabel)
				if !keep {
					continue
				}
			}
			if lblMap["__name__"] == "" {
				continue
			}
			lbls := make([]Label, 0, len(lblMap))
			for k, v := range lblMap {
				lbls = append(lbls, Label{Name: k, Value: v})
			}
			ts := nowMS
			if tsPtr != nil {
				ts = *tsPtr
			}
			samples = append(samples, Sample{Labels: lbls, TimestampMS: ts, Value: val})
		}
	}
	metas := make([]MetricMetadata, 0, len(metaByFamily))
	for _, m := range metaByFamily {
		metas = append(metas, *m)
	}
	return finish(true, samples, metas, "")
}

type SDGroup struct {
	Targets []string          `yaml:"targets" json:"targets"`
	Labels  map[string]string `yaml:"labels" json:"labels"`
}

// ResolveFileSD reads a Prometheus file_sd_configs JSON or YAML file.
func ResolveFileSD(path string) ([]SDGroup, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var groups []SDGroup
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &groups); err != nil {
			return nil, fmt.Errorf("parse file SD JSON: %w", err)
		}
		return groups, nil
	}
	if err := yaml.Unmarshal(raw, &groups); err != nil {
		return nil, fmt.Errorf("parse file SD YAML: %w", err)
	}
	return groups, nil
}

// ResolveDNSSD resolves A/AAAA or SRV records into scrape host:port targets.
func ResolveDNSSD(ctx context.Context, resolver *net.Resolver, name, recordType string, port int) ([]string, error) {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	switch strings.ToUpper(strings.TrimSpace(recordType)) {
	case "SRV":
		_, addrs, err := resolver.LookupSRV(ctx, "", "", name)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(addrs))
		for _, a := range addrs {
			out = append(out, net.JoinHostPort(strings.TrimSuffix(a.Target, "."), fmt.Sprintf("%d", a.Port)))
		}
		return out, nil
	default:
		ips, err := resolver.LookupHost(ctx, name)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ips))
		for _, ip := range ips {
			out = append(out, net.JoinHostPort(ip, fmt.Sprintf("%d", port)))
		}
		return out, nil
	}
}

type dockerContainerSummary struct {
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Labels map[string]string `json:"Labels"`
	Ports  []struct {
		PrivatePort int `json:"PrivatePort"`
	} `json:"Ports"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

// ResolveDockerSD discovers Prometheus scrape targets from containers labeled
// `prometheus.io/scrape=true` over a local Docker or Podman Unix socket.
func ResolveDockerSD(ctx context.Context, socketPath string) ([]SDGroup, error) {
	if strings.TrimSpace(socketPath) == "" {
		socketPath = "/var/run/docker.sock"
	}
	transport := &http.Transport{
		DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(dctx, "unix", socketPath)
		},
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("docker socket returned HTTP %d", resp.StatusCode)
	}
	var containers []dockerContainerSummary
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&containers); err != nil {
		return nil, fmt.Errorf("decode docker containers: %w", err)
	}
	groups := make([]SDGroup, 0)
	for _, ctr := range containers {
		if !strings.EqualFold(strings.TrimSpace(ctr.Labels["prometheus.io/scrape"]), "true") {
			continue
		}
		if ctr.State != "" && !strings.EqualFold(ctr.State, "running") {
			continue
		}
		ip := ""
		for _, nw := range ctr.NetworkSettings.Networks {
			if nw.IPAddress != "" {
				ip = nw.IPAddress
				break
			}
		}
		if ip == "" {
			continue
		}
		port := strings.TrimSpace(ctr.Labels["prometheus.io/port"])
		if port == "" && len(ctr.Ports) > 0 && ctr.Ports[0].PrivatePort > 0 {
			port = fmt.Sprintf("%d", ctr.Ports[0].PrivatePort)
		}
		if port == "" {
			continue
		}
		path := strings.TrimSpace(ctr.Labels["prometheus.io/path"])
		if path == "" {
			path = "/metrics"
		}
		name := ""
		if len(ctr.Names) > 0 {
			name = strings.TrimPrefix(ctr.Names[0], "/")
		}
		groups = append(groups, SDGroup{
			Targets: []string{net.JoinHostPort(ip, port)},
			Labels: map[string]string{
				"__metrics_path__": path,
				"container_name":   name,
				"container_image":  ctr.Image,
			},
		})
	}
	return groups, nil
}
