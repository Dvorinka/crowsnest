package intel

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

var domainChars = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$`)

// NormalizedName is the canonical ASCII host plus the registrable domain used
// for RDAP/WHOIS. Subdomains are legitimate monitoring targets; registration
// still belongs to the registrable parent.
type NormalizedName struct {
	Name        string
	UnicodeName string
	Registrable string
}

// NormalizeDomain accepts bare domains, URLs, email-like input and pasted
// text fragments. It rejects IPs and hosts without a public suffix.
func NormalizeDomain(raw string) (NormalizedName, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.Trim(s, " \t\r\n,;'\")]}>")
	if s == "" {
		return NormalizedName{}, fmt.Errorf("empty domain")
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		s = s[at+1:]
	}
	s = strings.TrimPrefix(s, "//")
	if slash := strings.IndexAny(s, "/?#"); slash >= 0 {
		s = s[:slash]
	}
	if colon := strings.LastIndex(s, ":"); colon >= 0 && strings.Count(s, ":") == 1 {
		s = s[:colon]
	}
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	if s == "" || len(s) > 253 || strings.ContainsAny(s, "_ ") {
		return NormalizedName{}, fmt.Errorf("%q is not a domain name", raw)
	}
	ascii, err := idna.Lookup.ToASCII(s)
	if err != nil || !domainChars.MatchString(ascii) || strings.Contains(ascii, "..") {
		return NormalizedName{}, fmt.Errorf("%q is not a valid domain name", raw)
	}
	unicodeName, err := idna.Lookup.ToUnicode(ascii)
	if err != nil {
		unicodeName = ascii
	}
	registrable, err := publicsuffix.EffectiveTLDPlusOne(ascii)
	if err != nil {
		return NormalizedName{}, fmt.Errorf("%q has no registrable public suffix", raw)
	}
	return NormalizedName{Name: ascii, UnicodeName: unicodeName, Registrable: registrable}, nil
}

// SplitPastedDomains extracts candidates from whitespace, comma and semicolon
// separated input without silently changing their order.
func SplitPastedDomains(input string) []string {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[strings.ToLower(f)] {
			continue
		}
		seen[strings.ToLower(f)] = true
		out = append(out, f)
	}
	return out
}
