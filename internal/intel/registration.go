// Rewritten from beszel internal/hub/domains/whois/lookup.go (MIT, henrygd);
// RDAP bootstrap, parsing and WHOIS fallback retained, hosted fallbacks removed.
package intel

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

const rdapBootstrapURL = "https://data.iana.org/rdap/dns.json"

type rdapCacheEntry struct {
	services map[string]string
	fetched  time.Time
}

var rdapCache struct {
	sync.Mutex
	entry rdapCacheEntry
}

func rdapServices(ctx context.Context, client *http.Client) (map[string]string, error) {
	rdapCache.Lock()
	cached := rdapCache.entry
	rdapCache.Unlock()
	if len(cached.services) > 0 && time.Since(cached.fetched) < 7*24*time.Hour {
		return cached.services, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rdapBootstrapURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch RDAP bootstrap: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("RDAP bootstrap returned HTTP %d", resp.StatusCode)
	}
	var body struct {
		Services [][][]string `json:"services"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return nil, err
	}
	services := map[string]string{}
	for _, service := range body.Services {
		if len(service) != 2 || len(service[0]) == 0 || len(service[1]) == 0 {
			continue
		}
		base := strings.TrimRight(service[1][0], "/")
		for _, tld := range service[0] {
			services[strings.ToLower(tld)] = base
		}
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("RDAP bootstrap contained no services")
	}
	rdapCache.Lock()
	rdapCache.entry = rdapCacheEntry{services: services, fetched: time.Now()}
	rdapCache.Unlock()
	return services, nil
}

func rdapBase(ctx context.Context, client *http.Client, domain string) (string, error) {
	services, err := rdapServices(ctx, client)
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.ToLower(domain), ".")
	for i := len(parts); i > 0; i-- {
		suffix := strings.Join(parts[len(parts)-i:], ".")
		if base, ok := services[suffix]; ok {
			return base, nil
		}
	}
	return "", fmt.Errorf("no RDAP service for %s", domain)
}

type rdapResponse struct {
	LDHName string   `json:"ldhName"`
	Status  []string `json:"status"`
	Events  []struct {
		Action string `json:"eventAction"`
		Date   string `json:"eventDate"`
	} `json:"events"`
	Entities []struct {
		Roles      []string `json:"roles"`
		VCardArray []any    `json:"vcardArray"`
		PublicIDs  []struct {
			Type       string `json:"type"`
			Identifier string `json:"identifier"`
		} `json:"publicIds"`
	} `json:"entities"`
	Nameservers []struct {
		LDHName string `json:"ldhName"`
	} `json:"nameservers"`
	SecureDNS struct {
		DelegationSigned bool `json:"delegationSigned"`
		ZoneSigned       bool `json:"zoneSigned"`
	} `json:"secureDNS"`
}

func vcardFN(vcard []any) string {
	if len(vcard) < 2 {
		return ""
	}
	entries, ok := vcard[1].([]any)
	if !ok {
		return ""
	}
	for _, entry := range entries {
		fields, ok := entry.([]any)
		if !ok || len(fields) < 4 || fields[0] != "fn" {
			continue
		}
		if s, ok := fields[3].(string); ok {
			return s
		}
	}
	return ""
}

func parseRDAP(domain string, raw []byte) (Registration, error) {
	var parsed rdapResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Registration{}, err
	}
	out := Registration{Source: "rdap", Status: parsed.Status, DNSSEC: parsed.SecureDNS.DelegationSigned || parsed.SecureDNS.ZoneSigned}
	if out.Status == nil {
		out.Status = []string{}
	}
	for _, ev := range parsed.Events {
		at, err := time.Parse(time.RFC3339, ev.Date)
		if err != nil {
			continue
		}
		switch strings.ToLower(ev.Action) {
		case "registration":
			out.RegisteredAt = &at
		case "expiration":
			out.ExpiresAt = &at
		case "last changed", "last update", "last updated":
			out.UpdatedAt = &at
		}
	}
	for _, entity := range parsed.Entities {
		for _, role := range entity.Roles {
			if role != "registrar" {
				continue
			}
			out.Registrar = vcardFN(entity.VCardArray)
			if out.Registrar == "" {
				for _, id := range entity.PublicIDs {
					if strings.Contains(strings.ToLower(id.Type), "iana") {
						out.Registrar = "IANA registrar " + id.Identifier
					}
				}
			}
		}
	}
	seenNS := map[string]bool{}
	for _, ns := range parsed.Nameservers {
		name := strings.TrimSuffix(strings.ToLower(ns.LDHName), ".")
		if name != "" && !seenNS[name] {
			seenNS[name] = true
			out.Nameservers = append(out.Nameservers, name)
		}
	}
	sort.Strings(out.Nameservers)
	for _, status := range out.Status {
		if strings.Contains(strings.ToLower(status), "auto renew") || strings.Contains(strings.ToLower(status), "autorenew") {
			v := true
			out.AutoRenew = &v
		}
	}
	var rawMap map[string]any
	if err := json.Unmarshal(raw, &rawMap); err == nil {
		out.Raw = rawMap
	}
	if out.ExpiresAt == nil && out.Registrar == "" && len(out.Nameservers) == 0 {
		return out, fmt.Errorf("RDAP response for %s had no usable registration data", domain)
	}
	return out, nil
}

// LookupRDAP fetches registration data through the IANA bootstrap. It is
// deliberately public-endpoint-only and needs no account or hosted adapter.
func LookupRDAP(ctx context.Context, client *http.Client, domain string) (Registration, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	base, err := rdapBase(ctx, client, domain)
	if err != nil {
		return Registration{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/domain/"+domain, nil)
	if err != nil {
		return Registration{}, err
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Registration{}, fmt.Errorf("RDAP lookup: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Registration{}, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return Registration{}, fmt.Errorf("%s is not registered according to RDAP", domain)
	}
	if resp.StatusCode != http.StatusOK {
		return Registration{}, fmt.Errorf("RDAP returned HTTP %d", resp.StatusCode)
	}
	return parseRDAP(domain, raw)
}

func whoisQuery(ctx context.Context, dialer *safenet.Dialer, server, query string) (string, error) {
	if dialer == nil {
		dialer = &safenet.Dialer{Timeout: 10 * time.Second}
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(server, "43"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(conn, "%s\r\n", query); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(conn, 1<<20))
	return string(raw), err
}

func whoisValue(line string) (key, value string, ok bool) {
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return "", "", false
	}
	key = strings.ToLower(strings.TrimSpace(line[:idx]))
	value = strings.TrimSpace(line[idx+1:])
	return key, value, value != ""
}

func firstValue(raw string, keys ...string) string {
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		key, value, ok := whoisValue(scanner.Text())
		if !ok {
			continue
		}
		key = strings.ReplaceAll(key, " ", "")
		for _, want := range keys {
			if key == want {
				return value
			}
		}
	}
	return ""
}

func values(raw string, keys ...string) []string {
	seen := map[string]bool{}
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		key, value, ok := whoisValue(scanner.Text())
		if !ok {
			continue
		}
		key = strings.ReplaceAll(key, " ", "")
		for _, want := range keys {
			if key == want {
				value = strings.ToLower(strings.TrimSuffix(value, "."))
				if !seen[value] {
					seen[value] = true
					out = append(out, value)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func parseWhoisTime(s string) *time.Time {
	s = strings.TrimSpace(strings.TrimSuffix(s, "."))
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05",
		"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05", "2006-01-02",
		"02-Jan-2006", "2006.01.02 15:04:05", "2006/01/02", "January 2 2006",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func parseWHOIS(domain, raw string) Registration {
	out := Registration{
		Source:       "whois",
		Registrar:    firstValue(raw, "registrar", "sponsoringregistrar"),
		Status:       values(raw, "domainstatus", "status"),
		Nameservers:  values(raw, "nameserver", "nserver"),
		DNSSEC:       strings.Contains(strings.ToLower(firstValue(raw, "dnssec")), "signed"),
		RegisteredAt: parseWhoisTime(firstValue(raw, "creationdate", "created", "registeredon", "registrationdate")),
		ExpiresAt:    parseWhoisTime(firstValue(raw, "registryexpirydate", "expirydate", "expireddate", "paid-till", "expirationdate", "renewaldate")),
		UpdatedAt:    parseWhoisTime(firstValue(raw, "updateddate", "lastmodified", "changed")),
		Raw:          map[string]any{"whois": raw},
	}
	if out.Status == nil {
		out.Status = []string{}
	}
	for _, status := range out.Status {
		if strings.Contains(strings.ToLower(status), "auto renew") || strings.Contains(strings.ToLower(status), "autorenew") {
			v := true
			out.AutoRenew = &v
		}
	}
	return out
}

// LookupWHOIS follows the IANA referral and then one registrar referral.
// Port 43 data is unstructured; RDAP remains the primary source.
func LookupWHOIS(ctx context.Context, dialer *safenet.Dialer, domain string) (Registration, error) {
	iana, err := whoisQuery(ctx, dialer, "whois.iana.org", domain)
	if err != nil {
		return Registration{}, fmt.Errorf("IANA WHOIS lookup: %w", err)
	}
	server := firstValue(iana, "whois")
	if server == "" {
		return Registration{}, fmt.Errorf("IANA has no WHOIS server for %s", domain)
	}
	raw, err := whoisQuery(ctx, dialer, server, domain)
	if err != nil {
		return Registration{}, fmt.Errorf("WHOIS lookup at %s: %w", server, err)
	}
	if referral := firstValue(raw, "registrarwhoisserver", "whoisserver"); referral != "" && !strings.EqualFold(referral, server) {
		if referred, err := whoisQuery(ctx, dialer, referral, domain); err == nil && len(referred) > len(raw)/2 {
			raw = referred + "\n\n--- registry response from " + server + " ---\n" + raw
		}
	}
	out := parseWHOIS(domain, raw)
	if out.ExpiresAt == nil && out.Registrar == "" && len(out.Nameservers) == 0 {
		return out, fmt.Errorf("WHOIS response for %s had no usable registration data", domain)
	}
	return out, nil
}

// LookupRegistration is RDAP first, WHOIS second. Errors carry both causes so
// the snapshot error is useful instead of a bare fallback failure.
func LookupRegistration(ctx context.Context, client *http.Client, dialer *safenet.Dialer, domain string) (Registration, error) {
	reg, rdapErr := LookupRDAP(ctx, client, domain)
	if rdapErr == nil {
		return reg, nil
	}
	reg, whoisErr := LookupWHOIS(ctx, dialer, domain)
	if whoisErr == nil {
		return reg, nil
	}
	return Registration{}, fmt.Errorf("registration lookup failed: RDAP: %v; WHOIS: %v", rdapErr, whoisErr)
}
