package intel

import (
	_ "embed"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed providers.yaml
var providerCatalogYAML []byte

type providerRule struct {
	Name           string   `yaml:"name"`
	Contains       []string `yaml:"contains"`
	NSSuffixes     []string `yaml:"nsSuffixes"`
	MXSuffixes     []string `yaml:"mxSuffixes"`
	ASContains     []string `yaml:"asContains"`
	HeaderContains []string `yaml:"headerContains"`
}

type providerCatalog struct {
	Registrar []providerRule `yaml:"registrar"`
	DNS       []providerRule `yaml:"dns"`
	Hosting   []providerRule `yaml:"hosting"`
	Email     []providerRule `yaml:"email"`
	CA        []providerRule `yaml:"ca"`
}

func loadProviderCatalog() providerCatalog {
	var c providerCatalog
	if err := yaml.Unmarshal(providerCatalogYAML, &c); err != nil {
		return providerCatalog{}
	}
	return c
}

func containsFold(haystack string, needles []string) bool {
	h := strings.ToLower(haystack)
	for _, needle := range needles {
		if needle != "" && strings.Contains(h, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func suffixMatch(values, suffixes []string) bool {
	for _, value := range values {
		value = strings.TrimSuffix(strings.ToLower(value), ".")
		for _, suffix := range suffixes {
			suffix = strings.TrimSuffix(strings.ToLower(suffix), ".")
			if value == suffix || strings.HasSuffix(value, "."+suffix) || strings.Contains(value, suffix) {
				return true
			}
		}
	}
	return false
}

func chooseProvider(rules []providerRule, match func(providerRule) bool) string {
	for _, rule := range rules {
		if match(rule) {
			return rule.Name
		}
	}
	return ""
}

func mxHosts(dnsData DNSData) []string {
	out := []string{}
	for _, rec := range dnsData.Records {
		if rec.Type == "MX" {
			out = append(out, rec.Value)
		}
	}
	return out
}

// DetectProviders applies the embedded catalog to normalized snapshots. It is
// deterministic and intentionally explainable: suffix/match rules beat opaque
// score weights when operators audit a wrong detection.
func DetectProviders(reg Registration, dnsData DNSData, tlsData TLSData, hosting HostingData, headers HeadersData) Providers {
	catalog := loadProviderCatalog()
	server := headers.Server + " " + headers.Headers["X-Powered-By"] + " " + headers.Headers["X-Vercel-Id"] + " " + headers.Headers["X-Netlify-Id"]
	return Providers{
		Registrar: chooseProvider(catalog.Registrar, func(r providerRule) bool { return containsFold(reg.Registrar, r.Contains) }),
		DNS: chooseProvider(catalog.DNS, func(r providerRule) bool {
			return suffixMatch(append(dnsData.Nameservers, reg.Nameservers...), r.NSSuffixes)
		}),
		Hosting: chooseProvider(catalog.Hosting, func(r providerRule) bool {
			return containsFold(hosting.ASOrg+" "+hosting.Provider, r.ASContains) || containsFold(server, r.HeaderContains)
		}),
		Email: chooseProvider(catalog.Email, func(r providerRule) bool { return suffixMatch(mxHosts(dnsData), r.MXSuffixes) }),
		CA:    chooseProvider(catalog.CA, func(r providerRule) bool { return containsFold(tlsData.Issuer, r.Contains) }),
	}
}
