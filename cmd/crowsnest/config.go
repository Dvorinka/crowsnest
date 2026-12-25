package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultSpoolMaxBytes       int64 = 2 << 30  // 2 GiB
	defaultMetricsMaxBytes     int64 = 10 << 30 // 10 GiB
	defaultMetricsRetention          = 30 * 24 * time.Hour
	defaultMetricsMaxSeriesPer int   = 50_000
)

// config is everything crowsnest reads from the environment. Secrets come
// only from here and are never logged.
type config struct {
	addr                  string
	databaseURL           string
	publicURL             string
	secretKey             string
	dataDir               string
	blobURL               string
	roles                 map[string]bool
	spoolDir              string
	spoolMaxBytes         int64
	metricsDir            string
	metricsRetention      time.Duration
	metricsMaxBytes       int64
	metricsMaxSeriesPer   int
	metricsRemoteWriteURL string
	metricsRemoteQueryURL string
	scrapeFileSDRoots     []string
	scrapeDockerSockets   []string
	chromiumPath          string
	probeToken            string
	dnsResolver           string
	allowPrivateTarget    bool
	smtpURL               string
	inboxIMAPURL          string
	clickhouseURL         string
	clickhouseReadURL     string
	syslogUDPAddr         string
	syslogTCPAddr         string
	syslogAllowlist       []string
	syslogProject         string
	syslogTLSCert         string
	syslogTLSKey          string
	syslogTLSCA           string
	logLevel              slog.Level
	secureCookies         bool
	mmdbASNPath           string
	mmdbCityPath          string
	crtshEnabled          bool
	rdapEnabled           bool
	oidcIssuer            string
	oidcClientID          string
	oidcClientSecret      string
}

func loadConfig(getenv func(string) string) (config, error) {
	c := config{
		addr:              strings.TrimSpace(getenv("CROWSNEST_ADDR")),
		databaseURL:       strings.TrimSpace(getenv("DATABASE_URL")),
		publicURL:         strings.TrimRight(strings.TrimSpace(getenv("CROWSNEST_PUBLIC_URL")), "/"),
		secretKey:         strings.TrimSpace(getenv("CROWSNEST_SECRET_KEY")),
		dataDir:           strings.TrimSpace(getenv("CROWSNEST_DATA_DIR")),
		blobURL:           strings.TrimSpace(getenv("CROWSNEST_BLOB_URL")),
		chromiumPath:      strings.TrimSpace(getenv("CROWSNEST_CHROMIUM_PATH")),
		probeToken:        strings.TrimSpace(getenv("CROWSNEST_PROBE_TOKEN")),
		dnsResolver:       strings.TrimSpace(getenv("CROWSNEST_DNS_RESOLVER")),
		smtpURL:           strings.TrimSpace(getenv("SMTP_URL")),
		inboxIMAPURL:      strings.TrimSpace(getenv("CROWSNEST_INBOX_IMAP_URL")),
		clickhouseURL:     strings.TrimSpace(getenv("CROWSNEST_CLICKHOUSE_URL")),
		clickhouseReadURL: strings.TrimSpace(getenv("CROWSNEST_CLICKHOUSE_READ_URL")),
		syslogUDPAddr:     strings.TrimSpace(getenv("CROWSNEST_SYSLOG_UDP_ADDR")),
		syslogTCPAddr:     strings.TrimSpace(getenv("CROWSNEST_SYSLOG_TCP_ADDR")),
		syslogProject:     strings.TrimSpace(getenv("CROWSNEST_SYSLOG_PROJECT")),
		syslogTLSCert:     strings.TrimSpace(getenv("CROWSNEST_SYSLOG_TLS_CERT")),
		syslogTLSKey:      strings.TrimSpace(getenv("CROWSNEST_SYSLOG_TLS_KEY")),
		syslogTLSCA:       strings.TrimSpace(getenv("CROWSNEST_SYSLOG_TLS_CA")),
		mmdbASNPath:       strings.TrimSpace(getenv("CROWSNEST_MMDB_ASN")),
		mmdbCityPath:      strings.TrimSpace(getenv("CROWSNEST_MMDB_CITY")),
		oidcIssuer:        strings.TrimSpace(getenv("OIDC_ISSUER")),
		oidcClientID:      strings.TrimSpace(getenv("OIDC_CLIENT_ID")),
		oidcClientSecret:  strings.TrimSpace(getenv("OIDC_CLIENT_SECRET")),
		logLevel:          slog.LevelInfo,
		crtshEnabled:      true,
		rdapEnabled:       true,
	}
	if c.addr == "" {
		c.addr = ":8080"
	}
	if c.dataDir == "" {
		c.dataDir = "./data"
	}
	roles, err := parseRoles(getenv("CROWSNEST_ROLES"))
	if err != nil {
		return c, err
	}
	c.roles = roles
	c.spoolDir = strings.TrimSpace(getenv("CROWSNEST_SPOOL_DIR"))
	if c.spoolDir == "" {
		c.spoolDir = filepath.Join(c.dataDir, "spool")
	}
	c.spoolMaxBytes = defaultSpoolMaxBytes
	if raw := strings.TrimSpace(getenv("CROWSNEST_SPOOL_MAX_BYTES")); raw != "" {
		sz, err := parseByteSize(raw)
		if err != nil {
			return c, fmt.Errorf("CROWSNEST_SPOOL_MAX_BYTES %q: %w", raw, err)
		}
		c.spoolMaxBytes = sz
	}
	c.metricsDir = strings.TrimSpace(getenv("CROWSNEST_METRICS_DIR"))
	if c.metricsDir == "" {
		c.metricsDir = filepath.Join(c.dataDir, "metrics")
	}
	c.metricsRetention = defaultMetricsRetention
	if raw := strings.TrimSpace(getenv("CROWSNEST_METRICS_RETENTION")); raw != "" {
		d, err := parseRetentionDuration(raw)
		if err != nil {
			return c, fmt.Errorf("CROWSNEST_METRICS_RETENTION %q: %w", raw, err)
		}
		c.metricsRetention = d
	}
	c.metricsMaxBytes = defaultMetricsMaxBytes
	if raw := strings.TrimSpace(getenv("CROWSNEST_METRICS_MAX_BYTES")); raw != "" {
		sz, err := parseByteSize(raw)
		if err != nil {
			return c, fmt.Errorf("CROWSNEST_METRICS_MAX_BYTES %q: %w", raw, err)
		}
		c.metricsMaxBytes = sz
	}
	c.metricsMaxSeriesPer = defaultMetricsMaxSeriesPer
	if raw := strings.TrimSpace(getenv("CROWSNEST_METRICS_MAX_SERIES_PER_METRIC")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return c, errors.New("CROWSNEST_METRICS_MAX_SERIES_PER_METRIC must be a positive integer")
		}
		c.metricsMaxSeriesPer = n
	}
	c.metricsRemoteWriteURL = strings.TrimSpace(getenv("CROWSNEST_METRICS_REMOTE_WRITE_URL"))
	c.metricsRemoteQueryURL = strings.TrimSpace(getenv("CROWSNEST_METRICS_REMOTE_QUERY_URL"))
	if (c.metricsRemoteWriteURL == "") != (c.metricsRemoteQueryURL == "") {
		return c, errors.New("CROWSNEST_METRICS_REMOTE_WRITE_URL and CROWSNEST_METRICS_REMOTE_QUERY_URL must both be set")
	}
	for _, item := range []struct {
		env string
		dst *[]string
	}{
		{"CROWSNEST_SCRAPE_FILE_SD_ROOTS", &c.scrapeFileSDRoots},
		{"CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS", &c.scrapeDockerSockets},
	} {
		raw := strings.TrimSpace(getenv(item.env))
		if raw == "" {
			continue
		}
		for _, part := range filepath.SplitList(raw) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if !filepath.IsAbs(part) {
				return c, fmt.Errorf("%s paths must be absolute: %q", item.env, part)
			}
			*item.dst = append(*item.dst, filepath.Clean(part))
		}
	}
	if c.dnsResolver == "" {
		c.dnsResolver = "1.1.1.1:53"
	}
	if c.probeToken != "" && len(c.probeToken) < 32 {
		return c, errors.New("CROWSNEST_PROBE_TOKEN must be at least 32 characters")
	}
	if c.databaseURL == "" {
		return c, errors.New("DATABASE_URL is required")
	}
	if level := strings.ToLower(strings.TrimSpace(getenv("CROWSNEST_LOG_LEVEL"))); level != "" {
		switch level {
		case "debug":
			c.logLevel = slog.LevelDebug
		case "info":
			c.logLevel = slog.LevelInfo
		case "warn":
			c.logLevel = slog.LevelWarn
		case "error":
			c.logLevel = slog.LevelError
		default:
			return c, fmt.Errorf("CROWSNEST_LOG_LEVEL %q: use debug, info, warn or error", level)
		}
	}
	for _, item := range []struct {
		name string
		dst  *bool
	}{
		{"CROWSNEST_ALLOW_PRIVATE_TARGETS", &c.allowPrivateTarget},
		{"CROWSNEST_SECURE_COOKIES", &c.secureCookies},
		{"CROWSNEST_CRTSH_ENABLED", &c.crtshEnabled},
		{"CROWSNEST_RDAP_ENABLED", &c.rdapEnabled},
	} {
		v := strings.TrimSpace(getenv(item.name))
		if v == "" {
			continue
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("%s %q is not a boolean", item.name, v)
		}
		*item.dst = b
	}
	if c.publicURL != "" {
		u, err := url.Parse(c.publicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return c, errors.New("CROWSNEST_PUBLIC_URL must be an absolute http(s) URL")
		}
		if u.Scheme == "https" {
			c.secureCookies = true
		}
	}
	if raw := strings.TrimSpace(getenv("CROWSNEST_SYSLOG_ALLOWLIST")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				c.syslogAllowlist = append(c.syslogAllowlist, p)
			}
		}
	}
	if (c.syslogUDPAddr != "" || c.syslogTCPAddr != "") && len(c.syslogAllowlist) == 0 {
		return c, errors.New("CROWSNEST_SYSLOG_ALLOWLIST must list at least one CIDR or IP when syslog is enabled")
	}
	if c.syslogProject == "" {
		c.syslogProject = "proj_default"
	}
	oidcSet := c.oidcIssuer != "" || c.oidcClientID != "" || c.oidcClientSecret != ""
	if oidcSet && (c.oidcIssuer == "" || c.oidcClientID == "" || c.oidcClientSecret == "") {
		return c, errors.New("OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET must all be set")
	}
	return c, nil
}

func validateServeConfig(c config) error {
	if len(c.secretKey) < 32 {
		return errors.New("CROWSNEST_SECRET_KEY must be at least 32 characters")
	}
	if c.publicURL == "" {
		return errors.New("CROWSNEST_PUBLIC_URL is required for links in notifications, ICS feeds and status pages")
	}
	return nil
}

func parseRoles(raw string) (map[string]bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]bool{"serve": true, "ingest": true, "worker": true}, nil
	}
	out := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		role := strings.ToLower(strings.TrimSpace(part))
		switch role {
		case "serve", "ingest", "worker":
			out[role] = true
		case "":
			continue
		default:
			return nil, fmt.Errorf("CROWSNEST_ROLES contains unknown role %q (use serve, ingest, worker)", role)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("CROWSNEST_ROLES must include at least one of serve, ingest, worker")
	}
	return out, nil
}

func parseByteSize(raw string) (int64, error) {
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

func parseRetentionDuration(raw string) (time.Duration, error) {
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

func configCheck(getenv func(string) string, stdout io.Writer) error {
	c, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	if err := validateServeConfig(c); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "configuration valid")
	return err
}
