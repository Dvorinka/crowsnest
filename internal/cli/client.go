package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ExitError carries a documented CLI exit code.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

func exitErr(code int, format string, args ...any) error {
	return &ExitError{Code: code, Err: fmt.Errorf(format, args...)}
}

// ExitCode maps any error to the documented process exit code.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.ExitCode()
	}
	return 1
}

// APIError is a structured crowsnest error response with an actionable hint.
type APIError struct {
	Method    string
	URL       string
	Status    int
	Code      string
	Message   string
	RequestID string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	hint := e.hint()
	if hint != "" {
		return fmt.Sprintf("%s %s: %s (%s) - %s", e.Method, e.URL, msg, e.Code, hint)
	}
	return fmt.Sprintf("%s %s: %s (%s)", e.Method, e.URL, msg, e.Code)
}

func (e *APIError) hint() string {
	switch {
	case e.Status == http.StatusUnauthorized:
		return "run `crowsnest login` or set CROWSNEST_TOKEN"
	case e.Status == http.StatusForbidden && e.Code == "missing_scope":
		return "create an API key with this scope in Settings > Connect or Settings > API"
	case e.Status == http.StatusForbidden:
		return "this account or token is not allowed to do that; check the workspace role and token scopes"
	case e.Status == http.StatusNotFound:
		return "check the id or name with the matching `list` command"
	case e.Status == http.StatusConflict:
		return "the resource changed or already exists; read it again and retry"
	case e.Status == http.StatusTooManyRequests:
		return "wait a minute and retry"
	case e.Status == http.StatusBadRequest || e.Status == http.StatusUnprocessableEntity:
		return "check the request fields with `crowsnest help`"
	}
	return ""
}

func (e *APIError) ExitCode() int {
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return 3
	case http.StatusNotFound:
		return 4
	case http.StatusConflict:
		return 5
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return 2
	}
	return 1
}

// Client talks to one crowsnest server using the same bearer/cookie and
// project header contract as every other API caller.
type Client struct {
	Profile    Profile
	HTTPClient *http.Client
}

func newClient(profile Profile) *Client {
	return &Client{Profile: profile, HTTPClient: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) newRequest(ctx context.Context, method, path string, query url.Values, body []byte, headers map[string]string) (*http.Request, error) {
	base := strings.TrimRight(c.Profile.Server, "/")
	u := base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "crowsnest-cli")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Profile.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Profile.Token)
	} else if c.Profile.Session != "" {
		req.Header.Set("Cookie", "crowsnest_session="+c.Profile.Session)
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions && c.Profile.CSRF != "" {
			req.Header.Set("X-Crowsnest-CSRF", c.Profile.CSRF)
		}
	}
	if c.Profile.Project != "" {
		req.Header.Set("X-Crowsnest-Project", c.Profile.Project)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body []byte, headers map[string]string) (*http.Response, []byte, error) {
	req, err := c.newRequest(ctx, method, path, query, body, headers)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, nil, &ExitError{Code: 130, Err: errors.New("interrupted")}
		}
		return nil, nil, exitErr(1, "cannot reach %s: %v - run `crowsnest doctor`", c.Profile.Server, err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if readErr != nil {
		return nil, nil, fmt.Errorf("read response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, parseAPIError(method, req.URL.RequestURI(), resp.StatusCode, raw)
	}
	return resp, raw, nil
}

func parseAPIError(method, requestURI string, status int, raw []byte) *APIError {
	apiErr := &APIError{Method: method, URL: requestURI, Status: status}
	var envelope struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Error.Message != "" {
		apiErr.Code = envelope.Error.Code
		apiErr.Message = envelope.Error.Message
		apiErr.RequestID = envelope.Error.RequestID
		return apiErr
	}
	if len(raw) > 0 && len(raw) < 300 {
		apiErr.Message = strings.TrimSpace(string(raw))
	}
	return apiErr
}

// APICall executes one contract operation against /api/v1.
func (c *Client) APICall(ctx context.Context, method, specPath string, query url.Values, body []byte, headers map[string]string) (*http.Response, []byte, error) {
	return c.do(ctx, method, "/api/v1"+specPath, query, body, headers)
}

// RootCall calls an unversioned route such as /healthz or /readyz.
func (c *Client) RootCall(ctx context.Context, method, path string) (*http.Response, []byte, error) {
	return c.do(ctx, method, path, nil, nil, nil)
}

// LoginPassword verifies credentials and returns the session cookies in a Profile.
func LoginPassword(ctx context.Context, server, email, password string) (Profile, error) {
	server = strings.TrimRight(server, "/")
	payload, _ := json.Marshal(map[string]string{"email": email, "password": password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/api/v1/auth/login", bytes.NewReader(payload))
	if err != nil {
		return Profile{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Profile{}, exitErr(1, "cannot reach %s: %v - run `crowsnest doctor`", server, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Profile{}, parseAPIError(http.MethodPost, "/api/v1/auth/login", resp.StatusCode, raw)
	}
	profile := Profile{Server: server}
	for _, cookie := range resp.Cookies() {
		switch cookie.Name {
		case "crowsnest_session":
			profile.Session = cookie.Value
		case "crowsnest_csrf":
			profile.CSRF = cookie.Value
		}
	}
	if profile.Session == "" {
		return Profile{}, exitErr(3, "login succeeded without a session cookie")
	}
	return profile, nil
}

// Stream executes an SSE request and returns the response body for line reading.
func (c *Client) Stream(ctx context.Context, method, specPath string, query url.Values) (*http.Response, error) {
	headers := map[string]string{"Accept": "text/event-stream"}
	req, err := c.newRequest(ctx, method, "/api/v1"+specPath, query, nil, headers)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, &ExitError{Code: 130, Err: errors.New("interrupted")}
		}
		return nil, exitErr(1, "cannot reach %s: %v - run `crowsnest doctor`", c.Profile.Server, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, parseAPIError(method, req.URL.RequestURI(), resp.StatusCode, raw)
	}
	return resp, nil
}
