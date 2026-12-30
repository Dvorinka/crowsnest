// Package settings defines the typed registry of runtime settings, persists
// explicit overrides sealed with CROWSNEST_SECRET_KEY, resolves the effective
// value with precedence override > environment > default, and reconciles the
// managed ENV file atomically.
package settings

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Types accepted by the registry.
const (
	TypeString   = "string"
	TypeURL      = "url"
	TypeBlobURL  = "bloburl"
	TypeHostPort = "hostport"
	TypeCIDRList = "cidrlist"
	TypeBool     = "bool"
	TypeInt      = "int"
	TypeDuration = "duration"
	TypeBytes    = "bytes"
	TypePathList = "pathlist"
	TypeEnum     = "enum"
)

// Definition is one runtime setting in the registry.
type Definition struct {
	Key            string   `json:"key"`
	Env            string   `json:"env"`
	Type           string   `json:"type"`
	Group          string   `json:"group"`
	Default        string   `json:"default"`
	DerivedDefault string   `json:"-"` // "spool" or "metrics": <dataDir>/<value>
	Secret         bool     `json:"secret"`
	Hot            bool     `json:"hotReload"`
	BootstrapOnly  bool     `json:"bootstrapOnly"`
	Description    string   `json:"description"`
	Enum           []string `json:"enum,omitempty"`
	Min            *int64   `json:"min,omitempty"`
	Max            *int64   `json:"max,omitempty"`
	Unit           string   `json:"unit,omitempty"`
	Schemes        []string `json:"-"`
}

// RestartRequired reports whether changing the setting needs a process restart.
func (d Definition) RestartRequired() bool { return !d.Hot && !d.BootstrapOnly }

// BootstrapException documents an ENV-only variable that is deliberately not
// managed by the settings registry.
type BootstrapException struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

var groups = []map[string]string{
	{"id": "general", "label": "General"},
	{"id": "network", "label": "Network and targets"},
	{"id": "domains", "label": "Domains"},
	{"id": "storage", "label": "Storage and spool"},
	{"id": "metrics", "label": "Metrics"},
	{"id": "telemetry", "label": "Telemetry and ClickHouse"},
	{"id": "ingest", "label": "Ingest and syslog"},
	{"id": "notifications", "label": "Email notifications"},
	{"id": "auth", "label": "Single sign-on"},
}

var registry = []Definition{
	{Key: "CROWSNEST_PUBLIC_URL", Type: TypeURL, Group: "general", Hot: true, Schemes: []string{"http", "https"},
		Description: "Public base URL used in notification links, ICS feeds and status pages."},
	{Key: "CROWSNEST_LOG_LEVEL", Type: TypeEnum, Group: "general", Default: "info", Enum: []string{"debug", "info", "warn", "error"},
		Description: "Process log level."},
	{Key: "CROWSNEST_SECURE_COOKIES", Type: TypeBool, Group: "general", Default: "false", Hot: true,
		Description: "Force Secure cookies even behind a TLS-terminating proxy. An https public URL also forces Secure cookies."},
	{Key: "CROWSNEST_CHROMIUM_PATH", Type: TypeString, Group: "general", Hot: true,
		Description: "Optional local Chromium binary for domain screenshots."},

	{Key: "CROWSNEST_DNS_RESOLVER", Type: TypeHostPort, Group: "network", Default: "1.1.1.1:53", Hot: true,
		Description: "DNS resolver address used for domain intelligence and verification."},
	{Key: "CROWSNEST_ALLOW_PRIVATE_TARGETS", Type: TypeBool, Group: "network", Default: "false", Hot: true,
		Description: "Allow probes, checks and outbound requests to reach private addresses. Leave off for public targets."},
	{Key: "CROWSNEST_MMDB_ASN", Type: TypeString, Group: "network",
		Description: "Path to an offline MaxMind ASN database."},
	{Key: "CROWSNEST_MMDB_CITY", Type: TypeString, Group: "network",
		Description: "Path to an offline MaxMind City database."},

	{Key: "CROWSNEST_CRTSH_ENABLED", Type: TypeBool, Group: "domains", Default: "true",
		Description: "Use the crt.sh certificate transparency source for subdomain discovery."},
	{Key: "CROWSNEST_RDAP_ENABLED", Type: TypeBool, Group: "domains", Default: "true",
		Description: "Use RDAP for domain registration lookups."},

	{Key: "CROWSNEST_BLOB_URL", Type: TypeBlobURL, Group: "storage",
		Description: "S3-compatible blob store URL for replays, source maps and attachments. Empty keeps local disk."},
	{Key: "CROWSNEST_SPOOL_DIR", Type: TypeString, Group: "storage", DerivedDefault: "spool",
		Description: "Directory for the durable ingest spool. Defaults to <dataDir>/spool."},
	{Key: "CROWSNEST_SPOOL_MAX_BYTES", Type: TypeBytes, Group: "storage", Default: "2GiB", Unit: "bytes",
		Description: "Maximum spool size before back-pressure; accepts KiB, MiB, GiB and KB, MB, GB suffixes."},
	{Key: "CROWSNEST_METRICS_DIR", Type: TypeString, Group: "storage", DerivedDefault: "metrics",
		Description: "Directory for the embedded metrics TSDB. Defaults to <dataDir>/metrics."},

	{Key: "CROWSNEST_METRICS_RETENTION", Type: TypeDuration, Group: "metrics", Default: "30d", Unit: "duration",
		Description: "Embedded TSDB retention window, for example 30d or 720h."},
	{Key: "CROWSNEST_METRICS_MAX_BYTES", Type: TypeBytes, Group: "metrics", Default: "10GiB", Unit: "bytes",
		Description: "Embedded TSDB size cap."},
	{Key: "CROWSNEST_METRICS_MAX_SERIES_PER_METRIC", Type: TypeInt, Group: "metrics", Default: "50000", Min: intPtr(1), Max: intPtr(10_000_000),
		Description: "Maximum active series per metric name in the embedded TSDB."},
	{Key: "CROWSNEST_METRICS_REMOTE_WRITE_URL", Type: TypeURL, Group: "metrics", Schemes: []string{"http", "https"},
		Description: "Remote metrics write URL; must be set together with the query URL."},
	{Key: "CROWSNEST_METRICS_REMOTE_QUERY_URL", Type: TypeURL, Group: "metrics", Schemes: []string{"http", "https"},
		Description: "Remote metrics query URL; must be set together with the write URL."},
	{Key: "CROWSNEST_SCRAPE_FILE_SD_ROOTS", Type: TypePathList, Group: "metrics",
		Description: "Colon-separated absolute directories for file service discovery."},
	{Key: "CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS", Type: TypePathList, Group: "metrics",
		Description: "Colon-separated absolute Docker socket paths for container service discovery."},

	{Key: "CROWSNEST_CLICKHOUSE_URL", Type: TypeURL, Group: "telemetry", Secret: true, Schemes: []string{"http", "https"},
		Description: "Optional ClickHouse write URL. PostgreSQL remains the default telemetry store when empty."},
	{Key: "CROWSNEST_CLICKHOUSE_READ_URL", Type: TypeURL, Group: "telemetry", Secret: true, Schemes: []string{"http", "https"},
		Description: "Optional read-only ClickHouse URL; defaults to the write URL."},
	{Key: "CROWSNEST_INBOX_IMAP_URL", Type: TypeURL, Group: "telemetry", Secret: true, Schemes: []string{"imap", "imaps", "imap+starttls"},
		Description: "Optional IMAP mailbox URL polled for inbound Inbox email."},

	{Key: "CROWSNEST_SYSLOG_UDP_ADDR", Type: TypeHostPort, Group: "ingest",
		Description: "Optional syslog UDP listen address, for example 0.0.0.0:5514. Off when empty."},
	{Key: "CROWSNEST_SYSLOG_TCP_ADDR", Type: TypeHostPort, Group: "ingest",
		Description: "Optional syslog TCP listen address. Off when empty."},
	{Key: "CROWSNEST_SYSLOG_ALLOWLIST", Type: TypeCIDRList, Group: "ingest",
		Description: "Comma-separated source IPs or CIDRs allowed to send syslog; required when syslog is enabled."},
	{Key: "CROWSNEST_SYSLOG_PROJECT", Type: TypeString, Group: "ingest", Default: "proj_default",
		Description: "Project id that receives ingested syslog events."},
	{Key: "CROWSNEST_SYSLOG_TLS_CERT", Type: TypeString, Group: "ingest",
		Description: "Optional TLS certificate file for the syslog TCP listener."},
	{Key: "CROWSNEST_SYSLOG_TLS_KEY", Type: TypeString, Group: "ingest",
		Description: "Optional TLS key file for the syslog TCP listener."},
	{Key: "CROWSNEST_SYSLOG_TLS_CA", Type: TypeString, Group: "ingest",
		Description: "Optional TLS CA file for client certificate verification on the syslog listener."},

	{Key: "SMTP_URL", Type: TypeURL, Group: "notifications", Secret: true, Hot: true, Schemes: []string{"smtp", "smtps"},
		Description: "Optional outbound email SMTP URL. Notifications and status page email are skipped when empty."},

	{Key: "OIDC_ISSUER", Type: TypeURL, Group: "auth", Hot: true, Schemes: []string{"http", "https"},
		Description: "Optional OIDC issuer URL. Local password login remains available."},
	{Key: "OIDC_CLIENT_ID", Type: TypeString, Group: "auth", Hot: true,
		Description: "OIDC client id; must be set with the issuer and client secret."},
	{Key: "OIDC_CLIENT_SECRET", Type: TypeString, Group: "auth", Secret: true, Hot: true,
		Description: "OIDC client secret; stored sealed and never returned."},
}

// bootstrapExceptions lists ENV variables that remain ENV-only.
var bootstrapExceptions = []BootstrapException{
	{Name: "DATABASE_URL", Reason: "Needed before the database or settings table exists."},
	{Name: "CROWSNEST_SECRET_KEY", Reason: "Decrypts sealed overrides and signs sessions; needed before settings load."},
	{Name: "CROWSNEST_ADDR", Reason: "HTTP listen address is needed before the API exists."},
	{Name: "CROWSNEST_DATA_DIR", Reason: "Root data directory feeds derived defaults and local stores."},
	{Name: "CROWSNEST_ROLES", Reason: "Selects which process roles this binary runs."},
	{Name: "CROWSNEST_ENV_FILE", Reason: "Selects the managed ENV file path itself."},
	{Name: "CROWSNEST_PROBE_TOKEN", Reason: "Per-probe process credential (bootstrap for `crowsnest probe`)."},
	{Name: "CROWSNEST_PROBE_SERVER", Reason: "Per-probe process server URL."},
	{Name: "CROWSNEST_PROBE_REGION", Reason: "Per-probe process region label."},
	{Name: "CROWSNEST_PROBE_NAME", Reason: "Per-probe process display name."},
	{Name: "CROWSNEST_AGENT_TOKEN", Reason: "Per-agent process credential."},
	{Name: "CROWSNEST_AGENT_NAME", Reason: "Per-agent process identity."},
	{Name: "CROWSNEST_AGENT_REGION", Reason: "Per-agent process region label."},
	{Name: "CROWSNEST_AGENT_INTERVAL", Reason: "Per-agent process reporting interval."},
	{Name: "CROWSNEST_AGENT_CHECKS_ONLY", Reason: "Per-agent process mode."},
	{Name: "CROWSNEST_AGENT_LOG_FILES", Reason: "Per-agent process log file list."},
	{Name: "CROWSNEST_AGENT_LOG_DOCKER", Reason: "Per-agent process Docker log toggle."},
	{Name: "CROWSNEST_AGENT_LOG_JOURNALD", Reason: "Per-agent process journald log toggle."},
	{Name: "CROWSNEST_AGENT_LOG_STATE", Reason: "Per-agent process log cursor state path."},
	{Name: "CROWSNEST_AGENT_SCRAPE_TARGETS", Reason: "Per-agent process scrape targets."},
	{Name: "CROWSNEST_SERVER", Reason: "Agent/probe server URL and CLI default server."},
	{Name: "CROWSNEST_DOCKER_SOCKET", Reason: "Per-agent Docker socket path."},
	{Name: "CROWSNEST_STATSD_ADDR", Reason: "Per-agent StatsD/DogStatsD listener address."},
	{Name: "CROWSNEST_CONFIG", Reason: "Client-only CLI profile file path."},
	{Name: "CROWSNEST_TOKEN", Reason: "Client-only CLI API token."},
	{Name: "CROWSNEST_PROFILE", Reason: "Client-only CLI profile selection."},
	{Name: "CROWSNEST_PROJECT", Reason: "Client-only CLI project selection."},
	{Name: "CROWSNEST_EMAIL", Reason: "Client-only CLI login email."},
}

var byKey = func() map[string]Definition {
	out := make(map[string]Definition, len(registry))
	for _, d := range registry {
		d.Env = d.Key
		out[d.Key] = d
	}
	return out
}()

// Registry returns a copy of every runtime setting definition.
func Registry() []Definition {
	out := make([]Definition, len(registry))
	for i, d := range registry {
		d.Env = d.Key
		out[i] = d
	}
	return out
}

// Lookup returns one definition by key (ENV variable name).
func Lookup(key string) (Definition, bool) {
	d, ok := byKey[strings.TrimSpace(key)]
	return d, ok
}

// BootstrapOnly returns the documented ENV-only exceptions.
func BootstrapOnly() []BootstrapException {
	return append([]BootstrapException(nil), bootstrapExceptions...)
}

// IsBootstrapOnly reports whether name is a documented ENV-only variable.
func IsBootstrapOnly(name string) bool {
	for _, e := range bootstrapExceptions {
		if e.Name == name {
			return true
		}
	}
	return false
}

// Groups returns the display groups in schema order.
func Groups() []map[string]string {
	out := make([]map[string]string, len(groups))
	for i, g := range groups {
		out[i] = map[string]string{"id": g["id"], "label": g["label"]}
	}
	return out
}

func intPtr(v int64) *int64 { return &v }

// DefaultValue returns the definition default, deriving data-directory paths.
func (d Definition) DefaultValue(dataDir string) string {
	if d.DerivedDefault == "" {
		return d.Default
	}
	base := strings.TrimSpace(dataDir)
	if base == "" {
		base = "./data"
	}
	return filepath.Join(base, d.DerivedDefault)
}

// Validate checks a raw value for one definition. Empty values are allowed for
// optional settings; Required constraints and cross-field rules are checked by
// ValidateEffective.
func Validate(d Definition, raw string) error {
	v := strings.TrimSpace(raw)
	if len(v) > 4096 {
		return errors.New("value is too long (maximum 4096 characters)")
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return errors.New("value must not contain newlines or NUL")
	}
	switch d.Type {
	case TypeString:
		return nil
	case TypeEnum:
		if v == "" {
			return fmt.Errorf("use one of %s", strings.Join(d.Enum, ", "))
		}
		for _, allowed := range d.Enum {
			if v == allowed {
				return nil
			}
		}
		return fmt.Errorf("use one of %s", strings.Join(d.Enum, ", "))
	case TypeBool:
		if v == "" {
			return nil
		}
		if _, err := strconv.ParseBool(v); err != nil {
			return errors.New("use true or false")
		}
		return nil
	case TypeInt:
		if v == "" {
			return nil
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return errors.New("use an integer")
		}
		if d.Min != nil && n < *d.Min {
			return fmt.Errorf("must be at least %d", *d.Min)
		}
		if d.Max != nil && n > *d.Max {
			return fmt.Errorf("must be at most %d", *d.Max)
		}
		return nil
	case TypeDuration:
		if v == "" {
			return nil
		}
		_, err := ParseRetention(v)
		if err != nil {
			return err
		}
		return nil
	case TypeBytes:
		if v == "" {
			return nil
		}
		_, err := ParseByteSize(v)
		if err != nil {
			return err
		}
		return nil
	case TypeURL:
		if v == "" {
			return nil
		}
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("use an absolute URL such as https://host")
		}
		schemes := d.Schemes
		if len(schemes) == 0 {
			schemes = []string{"http", "https"}
		}
		for _, s := range schemes {
			if strings.EqualFold(u.Scheme, s) {
				return nil
			}
		}
		return fmt.Errorf("use a %s URL", strings.Join(schemes, " or "))
	case TypeBlobURL:
		if v == "" {
			return nil
		}
		u, err := url.Parse(v)
		if err != nil || !strings.EqualFold(u.Scheme, "s3") || u.Host == "" || strings.Trim(u.Path, "/") == "" {
			return errors.New("use an s3://endpoint/bucket URL or leave empty for local disk")
		}
		return nil
	case TypeHostPort:
		if v == "" {
			return nil
		}
		host, port, err := net.SplitHostPort(v)
		if err != nil || host == "" || port == "" {
			return errors.New("use host:port, for example 1.1.1.1:53")
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return errors.New("port must be between 1 and 65535")
		}
		return nil
	case TypeCIDRList:
		if v == "" {
			return nil
		}
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if net.ParseIP(part) == nil {
				if _, _, err := net.ParseCIDR(part); err != nil {
					return fmt.Errorf("%q is not an IP address or CIDR", part)
				}
			}
		}
		return nil
	case TypePathList:
		if v == "" {
			return nil
		}
		for _, part := range filepath.SplitList(v) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if !filepath.IsAbs(part) {
				return fmt.Errorf("paths must be absolute: %q", part)
			}
		}
		return nil
	default:
		return errors.New("unsupported setting type")
	}
}

// ParseByteSize parses a positive byte size with optional KiB/MiB/GiB or KB/MB/GB suffix.
func ParseByteSize(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	mult := int64(1)
	for _, unit := range []struct {
		suffix string
		scale  int64
	}{
		{"GiB", 1 << 30}, {"GB", 1000 * 1000 * 1000},
		{"MiB", 1 << 20}, {"MB", 1000 * 1000},
		{"KiB", 1 << 10}, {"KB", 1000},
	} {
		if len(s) > len(unit.suffix) && strings.EqualFold(s[len(s)-len(unit.suffix):], unit.suffix) {
			mult = unit.scale
			s = strings.TrimSpace(s[:len(s)-len(unit.suffix)])
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New("use a positive integer optionally suffixed with KiB, MiB or GiB")
	}
	return n * mult, nil
}

// ParseRetention parses a positive duration such as 30d or 720h.
func ParseRetention(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days <= 0 {
			return 0, errors.New("use a positive duration such as 30d or 720h")
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errors.New("use a positive duration such as 30d or 720h")
	}
	return d, nil
}

// ParseBool parses a boolean registry value with a fallback.
func ParseBool(v string, fallback bool) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

// ValidateEffective checks cross-field rules across the complete effective map.
func ValidateEffective(eff map[string]string) error {
	if (strings.TrimSpace(eff["CROWSNEST_METRICS_REMOTE_WRITE_URL"]) == "") != (strings.TrimSpace(eff["CROWSNEST_METRICS_REMOTE_QUERY_URL"]) == "") {
		return errors.New("CROWSNEST_METRICS_REMOTE_WRITE_URL and CROWSNEST_METRICS_REMOTE_QUERY_URL must both be set")
	}
	syslogOn := strings.TrimSpace(eff["CROWSNEST_SYSLOG_UDP_ADDR"]) != "" || strings.TrimSpace(eff["CROWSNEST_SYSLOG_TCP_ADDR"]) != ""
	if syslogOn && strings.TrimSpace(eff["CROWSNEST_SYSLOG_ALLOWLIST"]) == "" {
		return errors.New("CROWSNEST_SYSLOG_ALLOWLIST must list at least one CIDR or IP when syslog is enabled")
	}
	oidcSet := []string{"OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET"}
	present := 0
	for _, k := range oidcSet {
		if strings.TrimSpace(eff[k]) != "" {
			present++
		}
	}
	if present != 0 && present != len(oidcSet) {
		return errors.New("OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET must all be set")
	}
	return nil
}
