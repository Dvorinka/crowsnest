// Package intel provides external intelligence gathering for crowsnest.
package intel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

// Subdomain is a discovered name beneath a domain.
type Subdomain struct {
	Name   string `json:"name"`
	Source string `json:"source"` // "ct" or "dns"
	IP     string `json:"ip,omitempty"`
}

// commonSubdomains is a small, high-yield wordlist for DNS enumeration.
var commonSubdomains = []string{
	"www", "mail", "ftp", "api", "dev", "staging", "test", "admin",
	"blog", "shop", "app", "m", "mobile", "vpn", "ssh", "git",
	"db", "mysql", "postgres", "redis", "mx", "ns1", "ns2",
	"autodiscover", "cpanel", "webmail", "portal", "intranet",
	"status", "wiki", "jira", "confluence", "files", "download",
	"img", "static", "cdn", "assets", "media", "images",
	"beta", "alpha", "demo", "sandbox", "uat", "qa", "prod",
	"live", "secure", "login", "account", "dashboard",
	"web", "www2", "www3", "old", "new", "tmp", "temp",
}

// DiscoveryOptions switches optional sources for subdomain discovery.
type DiscoveryOptions struct {
	DisableCRTSH bool
}

// DiscoverSubdomains enumerates names beneath domain via Certificate
// Transparency logs (crt.sh) and DNS brute force, returning names and a list
// of unavailable sources so callers can report partial results honestly.
func DiscoverSubdomains(ctx context.Context, domain, resolver string) ([]Subdomain, error) {
	found, _, err := DiscoverSubdomainsWithOptions(ctx, domain, resolver, DiscoveryOptions{})
	return found, err
}

// DiscoverSubdomainsWithOptions is DiscoverSubdomains with explicit source
// switches. Unavailable sources are returned as human-readable reasons rather
// than silently producing an empty result.
func DiscoverSubdomainsWithOptions(ctx context.Context, domain, resolver string, opts DiscoveryOptions) ([]Subdomain, []string, error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if domain == "" {
		return nil, nil, fmt.Errorf("domain is empty")
	}
	found := map[string]Subdomain{}
	unavailable := []string{}
	if opts.DisableCRTSH {
		unavailable = append(unavailable, "crt.sh disabled")
	} else if ct, err := fetchCT(ctx, domain); err != nil {
		unavailable = append(unavailable, "crt.sh: "+err.Error())
	} else {
		for _, name := range ct {
			found[name] = Subdomain{Name: name, Source: "ct"}
		}
	}

	dnsFound, err := bruteForceDNS(ctx, domain, resolver)
	if err != nil {
		unavailable = append(unavailable, "dns: "+err.Error())
	} else {
		for _, name := range dnsFound {
			if _, ok := found[name]; !ok {
				found[name] = Subdomain{Name: name, Source: "dns"}
			}
		}
	}

	out := make([]Subdomain, 0, len(found))
	for _, s := range found {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, unavailable, nil
}

// fetchCT queries crt.sh for certificates mentioning the domain and extracts
// the matching names from the name_value field.
func fetchCT(ctx context.Context, domain string) ([]string, error) {
	u := "https://crt.sh/?q=%25." + domain + "&output=json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "crowsnest-monitor/0.1")
	resp, err := safenet.HTTPClient(false, 15*time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("crt.sh returned %d", resp.StatusCode)
	}
	var rows []struct {
		NameValue string `json:"name_value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		return nil, err
	}
	suffix := "." + domain
	out := map[string]struct{}{}
	for _, r := range rows {
		for _, line := range strings.Split(r.NameValue, "\n") {
			line = strings.TrimSpace(strings.ToLower(line))
			line = strings.TrimPrefix(line, "*.")
			if line == "" || line == domain {
				continue
			}
			if strings.HasSuffix(line, suffix) || line == domain {
				out[line] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(out))
	for name := range out {
		result = append(result, name)
	}
	return result, nil
}

// bruteForceDNS resolves common subdomain names beneath domain and returns
// the ones that answer.
func bruteForceDNS(ctx context.Context, domain, resolver string) ([]string, error) {
	out := []string{}
	for _, name := range commonSubdomains {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		default:
		}
		full := name + "." + domain
		ips, err := CheckHost(ctx, full, resolver)
		if err != nil || len(ips) == 0 {
			continue
		}
		out = append(out, full)
	}
	return out, nil
}

// CheckHost resolves a single name via the configured resolver.
func CheckHost(ctx context.Context, name, resolver string) ([]string, error) {
	if resolver == "" {
		resolver = "1.1.1.1:53"
	}
	data, err := LookupDNS(ctx, resolver, name)
	if err != nil {
		return nil, err
	}
	var ips []string
	for _, rec := range data.Records {
		if rec.Type == "A" || rec.Type == "AAAA" {
			ips = append(ips, rec.Value)
		}
	}
	return uniqueStrings(ips), nil
}
