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

const ianaBootstrapURL = "https://data.iana.org/rdap/dns.json"

type bootstrapCache struct {
	mu        sync.Mutex
	services  map[string]string
	fetchedAt time.Time
}

var rdapBootstrap bootstrapCache

func loadRDAPServices(ctx context.Context, client *http.Client) (map[string]string, error) {
	rdapBootstrap.mu.Lock()
	if len(rdapBootstrap.services) > 0 && time.Since(rdapBootstrap.fetchedAt) < 7*24*time.Hour {
		services := rdapBootstrap.services
		rdapBootstrap.mu.Unlock()
		return services, nil
	}
	rdapBootstrap.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ianaBootstrapURL, nil)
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
	var document struct {
		Services [][][]string `json:"services"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&document); err != nil {
		return nil, err
	}
	services := map[string]string{}
	for _, entry := range document.Services {
		if len(entry) != 2 || len(entry[0]) == 0 || len(entry[1]) == 0 {
			continue
		}
		base := strings.TrimRight(entry[1][0], "/")
		for _, tld := range entry[0] {
			services[strings.ToLower(tld)] = base
		}
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("RDAP bootstrap contained no services")
	}
	rdapBootstrap.mu.Lock()
	rdapBootstrap.services = services
	rdapBootstrap.fetchedAt = time.Now()
	rdapBootstrap.mu.Unlock()
	return services, nil
}

func findRDAPBase(ctx context.Context, client *http.Client, domain string) (string, error) {
	services, err := loadRDAPServices(ctx, client)
	if err != nil {
		return "", err
	}
	labels := strings.Split(strings.ToLower(domain), ".")
	for i := len(labels); i > 0; i-- {
		suffix := strings.Join(labels[len(labels)-i:], ".")
		if base, ok := services[suffix]; ok {
			return base, nil
		}
	}
	return "", fmt.Errorf("no RDAP service for %s", domain)
}

type rdapDocument struct {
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

func vcardFormattedName(vcard []any) string {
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
		if value, ok := fields[3].(string); ok {
			return value
		}
	}
	return ""
}

func parseRDAP(domain string, raw []byte) (Registration, error) {
	var parsed rdapDocument
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Registration{}, err
	}
	out := Registration{
		Source: "rdap",
		Status: parsed.Status,
		DNSSEC: parsed.SecureDNS.DelegationSigned || parsed.SecureDNS.ZoneSigned,
	}
	if out.Status == nil {
		out.Status = []string{}
	}
	for _, event := range parsed.Events {
		at, err := time.Parse(time.RFC3339, event.Date)
		if err != nil {
			continue
		}
		switch strings.ToLower(event.Action) {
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
			out.Registrar = vcardFormattedName(entity.VCardArray)
			if out.Registrar == "" {
				for _, publicID := range entity.PublicIDs {
					if strings.Contains(strings.ToLower(publicID.Type), "iana") {
						out.Registrar = "IANA registrar " + publicID.Identifier
					}
				}
			}
		}
	}
	seenNS := map[string]bool{}
	for _, nameserver := range parsed.Nameservers {
		name := strings.TrimSuffix(strings.ToLower(nameserver.LDHName), ".")
		if name != "" && !seenNS[name] {
			seenNS[name] = true
			out.Nameservers = append(out.Nameservers, name)
		}
	}
	sort.Strings(out.Nameservers)
	for _, status := range out.Status {
		lower := strings.ToLower(status)
		if strings.Contains(lower, "auto renew") || strings.Contains(lower, "autorenew") {
			value := true
			out.AutoRenew = &value
		}
	}
	var rawObject map[string]any
	if err := json.Unmarshal(raw, &rawObject); err == nil {
		out.Raw = rawObject
	}
	if out.ExpiresAt == nil && out.Registrar == "" && len(out.Nameservers) == 0 {
		return out, fmt.Errorf("RDAP response for %s had no usable registration data", domain)
	}
	return out, nil
}

// LookupRDAP fetches registration data from the public RDAP endpoint selected
// by the IANA bootstrap file.
func LookupRDAP(ctx context.Context, client *http.Client, domain string) (Registration, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	base, err := findRDAPBase(ctx, client, domain)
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

func queryWHOIS(ctx context.Context, dialer *safenet.Dialer, server, query string) (string, error) {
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

func whoisField(line string) (key, value string, ok bool) {
	colon := strings.Index(line, ":")
	if colon <= 0 {
		return "", "", false
	}
	key = strings.ToLower(strings.TrimSpace(line[:colon]))
	value = strings.TrimSpace(line[colon+1:])
	return key, value, value != ""
}

func firstWHOISValue(raw string, keys ...string) string {
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		key, value, ok := whoisField(scanner.Text())
		if !ok {
			continue
		}
		key = strings.ReplaceAll(key, " ", "")
		for _, wanted := range keys {
			if key == wanted {
				return value
			}
		}
	}
	return ""
}

func whoisValues(raw string, keys ...string) []string {
	seen := map[string]bool{}
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		key, value, ok := whoisField(scanner.Text())
		if !ok {
			continue
		}
		key = strings.ReplaceAll(key, " ", "")
		for _, wanted := range keys {
			if key == wanted {
				normalized := strings.ToLower(strings.TrimSuffix(value, "."))
				if !seen[normalized] {
					seen[normalized] = true
					out = append(out, normalized)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func parseWHOISTime(text string) *time.Time {
	text = strings.TrimSpace(strings.TrimSuffix(text, "."))
	if text == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05",
		"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05", "2006-01-02",
		"02-Jan-2006", "2006.01.02 15:04:05", "2006/01/02", "January 2 2006",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			return &parsed
		}
	}
	return nil
}

func parseWHOIS(raw string) Registration {
	out := Registration{
		Source:       "whois",
		Registrar:    firstWHOISValue(raw, "registrar", "sponsoringregistrar"),
		Status:       whoisValues(raw, "domainstatus", "status"),
		Nameservers:  whoisValues(raw, "nameserver", "nserver"),
		DNSSEC:       strings.Contains(strings.ToLower(firstWHOISValue(raw, "dnssec")), "signed"),
		RegisteredAt: parseWHOISTime(firstWHOISValue(raw, "creationdate", "created", "registeredon", "registrationdate")),
		ExpiresAt:    parseWHOISTime(firstWHOISValue(raw, "registryexpirydate", "expirydate", "expireddate", "paid-till", "expirationdate", "renewaldate")),
		UpdatedAt:    parseWHOISTime(firstWHOISValue(raw, "updateddate", "lastmodified", "changed")),
		Raw:          map[string]any{"whois": raw},
	}
	if out.Status == nil {
		out.Status = []string{}
	}
	for _, status := range out.Status {
		lower := strings.ToLower(status)
		if strings.Contains(lower, "auto renew") || strings.Contains(lower, "autorenew") {
			value := true
			out.AutoRenew = &value
		}
	}
	return out
}

// LookupWHOIS queries IANA and follows one registrar referral.
func LookupWHOIS(ctx context.Context, dialer *safenet.Dialer, domain string) (Registration, error) {
	iana, err := queryWHOIS(ctx, dialer, "whois.iana.org", domain)
	if err != nil {
		return Registration{}, fmt.Errorf("IANA WHOIS lookup: %w", err)
	}
	server := firstWHOISValue(iana, "whois")
	if server == "" {
		return Registration{}, fmt.Errorf("IANA has no WHOIS server for %s", domain)
	}
	raw, err := queryWHOIS(ctx, dialer, server, domain)
	if err != nil {
		return Registration{}, fmt.Errorf("WHOIS lookup at %s: %w", server, err)
	}
	if referral := firstWHOISValue(raw, "registrarwhoisserver", "whoisserver"); referral != "" && !strings.EqualFold(referral, server) {
		if referred, err := queryWHOIS(ctx, dialer, referral, domain); err == nil && len(referred) > len(raw)/2 {
			raw = referred + "\n\n--- registry response from " + server + " ---\n" + raw
		}
	}
	out := parseWHOIS(raw)
	if out.ExpiresAt == nil && out.Registrar == "" && len(out.Nameservers) == 0 {
		return out, fmt.Errorf("WHOIS response for %s had no usable registration data", domain)
	}
	return out, nil
}

// LookupRegistration tries RDAP first and falls back to WHOIS, returning both
// causes when neither source yields usable data.
func LookupRegistration(ctx context.Context, client *http.Client, dialer *safenet.Dialer, domain string) (Registration, error) {
	return LookupRegistrationWithOptions(ctx, client, dialer, domain, false)
}

// LookupRegistrationWithOptions is LookupRegistration with an explicit switch
// for the RDAP source. Disabled or unavailable RDAP falls back to WHOIS; when
// both fail the error names both sources as unavailable.
func LookupRegistrationWithOptions(ctx context.Context, client *http.Client, dialer *safenet.Dialer, domain string, disableRDAP bool) (Registration, error) {
	var rdapErr error
	if disableRDAP {
		rdapErr = fmt.Errorf("source unavailable: RDAP disabled by CROWSNEST_RDAP_ENABLED")
	} else {
		var registration Registration
		registration, rdapErr = LookupRDAP(ctx, client, domain)
		if rdapErr == nil {
			return registration, nil
		}
	}
	registration, whoisErr := LookupWHOIS(ctx, dialer, domain)
	if whoisErr == nil {
		return registration, nil
	}
	return Registration{}, fmt.Errorf("registration source unavailable: RDAP: %v; WHOIS: %v", rdapErr, whoisErr)
}
