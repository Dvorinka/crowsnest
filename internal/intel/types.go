package intel

import "time"

// Registration is the normalized RDAP/WHOIS view stored in snapshots. Raw is
// deliberately included: the report page exposes it in the raw-data dialog.
type Registration struct {
	Registrar    string         `json:"registrar"`
	RegisteredAt *time.Time     `json:"registeredAt,omitempty"`
	ExpiresAt    *time.Time     `json:"expiresAt,omitempty"`
	UpdatedAt    *time.Time     `json:"updatedAt,omitempty"`
	AutoRenew    *bool          `json:"autoRenew,omitempty"`
	DNSSEC       bool           `json:"dnssec"`
	Status       []string       `json:"status"`
	Nameservers  []string       `json:"nameservers"`
	Raw          map[string]any `json:"raw,omitempty"`
	Source       string         `json:"source"`
}

type DNSRecord struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Value    string `json:"value"`
	TTL      uint32 `json:"ttl"`
	Priority int    `json:"priority,omitempty"`
}

type DNSData struct {
	Records     []DNSRecord `json:"records"`
	Nameservers []string    `json:"nameservers"`
	DNSSEC      bool        `json:"dnssec"`
	Resolver    string      `json:"resolver"`
}

type Certificate struct {
	Subject    string    `json:"subject"`
	Issuer     string    `json:"issuer"`
	CommonName string    `json:"commonName"`
	SANs       []string  `json:"sans"`
	NotBefore  time.Time `json:"notBefore"`
	NotAfter   time.Time `json:"notAfter"`
	Serial     string    `json:"serial"`
}

type TLSData struct {
	Chain           []Certificate `json:"chain"`
	Issuer          string        `json:"issuer"`
	SANs            []string      `json:"sans"`
	NotBefore       *time.Time    `json:"notBefore,omitempty"`
	NotAfter        *time.Time    `json:"notAfter,omitempty"`
	Verified        bool          `json:"verified"`
	VerificationErr string        `json:"verificationError,omitempty"`
}

type HostIP struct {
	IP      string   `json:"ip"`
	ASN     string   `json:"asn,omitempty"`
	ASOrg   string   `json:"asOrg,omitempty"`
	Country string   `json:"country,omitempty"`
	City    string   `json:"city,omitempty"`
	Lat     *float64 `json:"lat,omitempty"`
	Lon     *float64 `json:"lon,omitempty"`
}

type HostingData struct {
	IPs       []HostIP `json:"ips"`
	ASN       string   `json:"asn,omitempty"`
	ASOrg     string   `json:"asOrg,omitempty"`
	Location  string   `json:"location,omitempty"`
	Provider  string   `json:"provider,omitempty"`
	Locations []HostIP `json:"locations,omitempty"`
}

type Redirect struct {
	URL        string `json:"url"`
	StatusCode int    `json:"statusCode"`
}

type HeadersData struct {
	URL             string            `json:"url"`
	FinalURL        string            `json:"finalUrl"`
	StatusCode      int               `json:"statusCode"`
	Server          string            `json:"server"`
	Headers         map[string]string `json:"headers"`
	SecurityHeaders map[string]bool   `json:"securityHeaders"`
	Grade           string            `json:"grade"`
	Redirects       []Redirect        `json:"redirects"`
}

// SEOData is the homepage metadata snapshot: title/meta/canonical/social
// tags plus robots.txt and sitemap presence. Empty strings mean "absent".
type SEOData struct {
	URL            string `json:"url"`
	FinalURL       string `json:"finalUrl"`
	StatusCode     int    `json:"statusCode"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Canonical      string `json:"canonical"`
	RobotsMeta     string `json:"robotsMeta"`
	OGTitle        string `json:"ogTitle"`
	OGDescription  string `json:"ogDescription"`
	OGImage        string `json:"ogImage"`
	TwitterCard    string `json:"twitterCard"`
	Lang           string `json:"lang"`
	H1Count        int    `json:"h1Count"`
	RobotsStatus   int    `json:"robotsStatus"`
	RobotsSnippet  string `json:"robotsSnippet"`
	SitemapStatus  int    `json:"sitemapStatus"`
	SitemapURL     string `json:"sitemapUrl,omitempty"`
	SitemapValid   *bool  `json:"sitemapValid,omitempty"`
	SitemapURLs    int    `json:"sitemapUrls"`
	SitemapIsIndex bool   `json:"sitemapIsIndex"`
}

type Providers struct {
	Registrar string `json:"registrar,omitempty"`
	DNS       string `json:"dns,omitempty"`
	Hosting   string `json:"hosting,omitempty"`
	Email     string `json:"email,omitempty"`
	CA        string `json:"ca,omitempty"`
}
