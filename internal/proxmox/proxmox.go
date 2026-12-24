// Package proxmox is a read-only client for the Proxmox VE HTTP API. It
// discovers LXC guests and reads their current status for the discovery and
// metrics slice of the Hosts module (docs/platform/proxmox.md).
//
// Credentials are privilege-separated API tokens sent as
// Authorization: PVEAPIToken=<id>=<secret>. The secret never appears in
// errors or logs. Outbound dials go through safenet unless private targets
// are explicitly allowed, redirects are refused, address validation is
// bound to the dial, and response bodies are bounded.
package proxmox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

const (
	apiPrefix          = "/api2/json"
	defaultTimeout     = 10 * time.Second
	defaultMaxBodySize = 4 << 20 // 4 MiB
	userAgent          = "crowsnest-proxmox/0.1"
)

// Config configures a Client.
type Config struct {
	// Origin is the HTTPS API origin, e.g. https://pve.example.com:8006.
	// It must use https, include a host, and carry no user info, query,
	// fragment or path.
	Origin string
	// TokenID is the Proxmox API token identifier, e.g. monitor@pam!crowsnest.
	TokenID string
	// TokenSecret is the token secret. It is sent as the PVEAPIToken
	// credential and never appears in errors or logs.
	TokenSecret string
	// ClusterCAPEM optionally adds the cluster CA certificate (PEM) to the
	// system roots used to verify the server.
	ClusterCAPEM []byte
	// Timeout bounds each request. Defaults to 10 seconds.
	Timeout time.Duration
	// AllowPrivate permits private, loopback and otherwise reserved target
	// addresses through safenet. Leave false for operator-supplied origins
	// unless the outbound policy explicitly allows the destination.
	AllowPrivate bool
	// HTTPClient, when set, is used instead of the built-in transport (tests
	// and embedding). Redirect blocking is still enforced on a copy, and
	// ClusterCAPEM is ignored because the injected client owns TLS.
	HTTPClient *http.Client
	// MaxBodyBytes bounds response bodies. Defaults to 4 MiB.
	MaxBodyBytes int64
}

// Client is a read-only Proxmox VE API client.
type Client struct {
	origin       string
	tokenID      string
	tokenSecret  string
	timeout      time.Duration
	maxBodyBytes int64
	http         *http.Client
}

// NewClient validates cfg and returns a ready client.
func NewClient(cfg Config) (*Client, error) {
	origin, err := validateOrigin(cfg.Origin)
	if err != nil {
		return nil, err
	}
	tokenID := strings.TrimSpace(cfg.TokenID)
	if tokenID == "" {
		return nil, errors.New("proxmox: API token id is required")
	}
	if hasInvalidTokenRune(tokenID) {
		return nil, errors.New("proxmox: API token id contains invalid characters")
	}
	if cfg.TokenSecret == "" {
		return nil, errors.New("proxmox: API token secret is required")
	}
	if strings.IndexFunc(cfg.TokenSecret, unicode.IsControl) >= 0 {
		return nil, errors.New("proxmox: API token secret contains invalid characters")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxBody := cfg.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodySize
	}
	c := &Client{
		origin:       origin,
		tokenID:      tokenID,
		tokenSecret:  cfg.TokenSecret,
		timeout:      timeout,
		maxBodyBytes: maxBody,
	}
	if cfg.HTTPClient != nil {
		hc := *cfg.HTTPClient
		hc.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirectBlocked }
		if hc.Timeout <= 0 {
			hc.Timeout = timeout
		}
		c.http = &hc
		return c, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(cfg.ClusterCAPEM) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(cfg.ClusterCAPEM) {
			return nil, errors.New("proxmox: cluster CA PEM contains no valid certificates")
		}
		tlsConfig.RootCAs = pool
	}
	dialer := &safenet.Dialer{AllowPrivate: cfg.AllowPrivate, Timeout: timeout}
	c.http = &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSClientConfig:       tlsConfig,
			MaxIdleConns:          8,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			ForceAttemptHTTP2:     true,
		},
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errRedirectBlocked
		},
	}
	return c, nil
}

func hasInvalidTokenRune(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0
}

// ValidateOrigin validates and normalizes a Proxmox API origin. Callers
// configuring a connection can reject invalid origins before storing them.
func ValidateOrigin(raw string) (string, error) {
	return validateOrigin(raw)
}

// validateOrigin normalizes raw to an https scheme + host origin.
func validateOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("proxmox: API origin is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("proxmox: invalid API origin: %w", err)
	}
	switch {
	case u.Scheme != "https":
		return "", errors.New("proxmox: API origin must use https")
	case u.Host == "":
		return "", errors.New("proxmox: API origin must include a host")
	case u.User != nil:
		return "", errors.New("proxmox: API origin must not include user info")
	case u.RawQuery != "" || u.ForceQuery:
		return "", errors.New("proxmox: API origin must not include a query")
	case u.Fragment != "":
		return "", errors.New("proxmox: API origin must not include a fragment")
	case u.Path != "" && u.Path != "/":
		return "", errors.New("proxmox: API origin must not include a path")
	}
	return "https://" + u.Host, nil
}

// get performs one GET against the API and decodes the {"data": ...}
// envelope into out. Errors are classified and safe to display.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	op := "GET " + path
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	u := c.origin + apiPrefix + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return &Error{Kind: KindTransport, Op: op, Err: err}
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.tokenID+"="+c.tokenSecret)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return classifyError(op, ctx, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBodyBytes+1))
	if err != nil {
		return classifyError(op, ctx, err)
	}
	if int64(len(raw)) > c.maxBodyBytes {
		return &Error{
			Kind:   KindTooLarge,
			Op:     op,
			Status: resp.StatusCode,
			Err:    fmt.Errorf("response body exceeds %d bytes", c.maxBodyBytes),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Kind: statusKind(resp.StatusCode), Op: op, Status: resp.StatusCode}
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("decode response envelope: %w", err)}
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: errors.New("response carries no data")}
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("decode response data: %w", err)}
		}
	}
	return nil
}

func statusKind(code int) Kind {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return KindAuth
	case http.StatusNotFound:
		return KindNotFound
	default:
		return KindStatus
	}
}

// classifyError maps a transport-level failure onto a typed, display-safe
// error. The request URL never carries credentials and response bodies are
// never included, so wrapped causes are safe to show.
func classifyError(op string, ctx context.Context, err error) *Error {
	if cerr := ctx.Err(); cerr != nil {
		if errors.Is(cerr, context.Canceled) {
			return &Error{Kind: KindCanceled, Op: op, Err: cerr}
		}
		return &Error{Kind: KindTimeout, Op: op, Err: cerr}
	}
	if errors.Is(err, errRedirectBlocked) {
		return &Error{Kind: KindRedirect, Op: op, Err: errRedirectBlocked}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Op: op, Err: err}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Kind: KindCanceled, Op: op, Err: err}
	}
	var certVerification *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameError x509.HostnameError
	var certificateInvalid x509.CertificateInvalidError
	var recordHeader tls.RecordHeaderError
	if errors.As(err, &certVerification) ||
		errors.As(err, &unknownAuthority) ||
		errors.As(err, &hostnameError) ||
		errors.As(err, &certificateInvalid) ||
		errors.As(err, &recordHeader) {
		return &Error{Kind: KindTLS, Op: op, Err: err}
	}
	return &Error{Kind: KindTransport, Op: op, Err: err}
}
