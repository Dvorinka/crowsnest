package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
)

// config is everything crowsnest reads from the environment. Secrets come
// only from here and are never logged.
type config struct {
	addr               string
	databaseURL        string
	publicURL          string
	secretKey          string
	dataDir            string
	chromiumPath       string
	probeToken         string
	dnsResolver        string
	allowPrivateTarget bool
	smtpURL            string
	logLevel           slog.Level
	secureCookies      bool
	mmdbASNPath        string
	mmdbCityPath       string
	oidcIssuer         string
	oidcClientID       string
	oidcClientSecret   string
}

func loadConfig(getenv func(string) string) (config, error) {
	c := config{
		addr:             strings.TrimSpace(getenv("CROWSNEST_ADDR")),
		databaseURL:      strings.TrimSpace(getenv("DATABASE_URL")),
		publicURL:        strings.TrimRight(strings.TrimSpace(getenv("CROWSNEST_PUBLIC_URL")), "/"),
		secretKey:        strings.TrimSpace(getenv("CROWSNEST_SECRET_KEY")),
		dataDir:          strings.TrimSpace(getenv("CROWSNEST_DATA_DIR")),
		chromiumPath:     strings.TrimSpace(getenv("CROWSNEST_CHROMIUM_PATH")),
		probeToken:       strings.TrimSpace(getenv("CROWSNEST_PROBE_TOKEN")),
		dnsResolver:      strings.TrimSpace(getenv("CROWSNEST_DNS_RESOLVER")),
		smtpURL:          strings.TrimSpace(getenv("SMTP_URL")),
		mmdbASNPath:      strings.TrimSpace(getenv("CROWSNEST_MMDB_ASN")),
		mmdbCityPath:     strings.TrimSpace(getenv("CROWSNEST_MMDB_CITY")),
		oidcIssuer:       strings.TrimSpace(getenv("OIDC_ISSUER")),
		oidcClientID:     strings.TrimSpace(getenv("OIDC_CLIENT_ID")),
		oidcClientSecret: strings.TrimSpace(getenv("OIDC_CLIENT_SECRET")),
		logLevel:         slog.LevelInfo,
	}
	if c.addr == "" {
		c.addr = ":8080"
	}
	if c.dataDir == "" {
		c.dataDir = "./data"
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
