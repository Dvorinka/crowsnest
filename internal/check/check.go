// Rewritten from uptime-kuma monitor semantics and beszel Go checkers (MIT);
// crowsnest uses safe dialing and stores compact structured details.
package check

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	probing "github.com/prometheus-community/pro-bing"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type Config struct {
	Method           string            `json:"method"`
	Headers          map[string]string `json:"headers"`
	Body             string            `json:"body"`
	AcceptedStatuses []string          `json:"acceptedStatuses"`
	Keyword          string            `json:"keyword"`
	KeywordType      string            `json:"keywordType"` // present | absent
	JSONPath         string            `json:"jsonPath"`
	ExpectedValue    string            `json:"expectedValue"`
	RecordType       string            `json:"recordType"`
	Expected         string            `json:"expected"`
	Port             int               `json:"port"`
	CertExpiryDays   int               `json:"certExpiryDays"`
	LatencyWarningMS int               `json:"latencyWarningMs"`
	PushToken        string            `json:"pushToken"`
}

type Deps struct {
	HTTPClient *http.Client
	Dialer     *safenet.Dialer
	Resolver   string
}

type Outcome struct {
	Status    string         `json:"status"`
	LatencyMS *int           `json:"latencyMs,omitempty"`
	Error     string         `json:"error,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

func parseConfig(raw json.RawMessage) Config {
	var c Config
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	if c.KeywordType == "" {
		c.KeywordType = "present"
	}
	if c.Method == "" {
		c.Method = http.MethodGet
	}
	return c
}

func latency(start time.Time) *int {
	ms := int(time.Since(start).Milliseconds())
	if ms < 0 {
		ms = 0
	}
	return &ms
}

func up(details map[string]any, start time.Time) Outcome {
	return Outcome{Status: "up", LatencyMS: latency(start), Details: details}
}

func down(err error, details map[string]any, start time.Time) Outcome {
	if details == nil {
		details = map[string]any{}
	}
	return Outcome{Status: "down", LatencyMS: latency(start), Error: err.Error(), Details: details}
}

func statusAccepted(code int, patterns []string) bool {
	if len(patterns) == 0 {
		return code >= 200 && code < 400
	}
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if strings.Contains(pattern, "-") {
			loS, hiS, _ := strings.Cut(pattern, "-")
			lo, loErr := strconv.Atoi(loS)
			hi, hiErr := strconv.Atoi(hiS)
			if loErr == nil && hiErr == nil && code >= lo && code <= hi {
				return true
			}
			continue
		}
		want, err := strconv.Atoi(pattern)
		if err == nil && code == want {
			return true
		}
	}
	return false
}

func readLimitedBody(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func runHTTP(ctx context.Context, m store.Monitor, cfg Config, client *http.Client, keyword bool) Outcome {
	start := time.Now()
	u, err := url.Parse(m.Target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return down(fmt.Errorf("target must be an absolute http(s) URL"), nil, start)
	}
	method := strings.ToUpper(cfg.Method)
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, m.Target, bytes.NewBufferString(cfg.Body))
	if err != nil {
		return down(err, nil, start)
	}
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "crowsnest-monitor/0.1")
	}
	resp, err := client.Do(req)
	if err != nil {
		return down(err, nil, start)
	}
	details := map[string]any{"statusCode": resp.StatusCode, "finalUrl": resp.Request.URL.String()}
	if keyword || cfg.JSONPath != "" {
		body, err := readLimitedBody(resp)
		_ = resp.Body.Close()
		if err != nil {
			return down(err, details, start)
		}
		if keyword {
			present := bytes.Contains(body, []byte(cfg.Keyword))
			details["keywordPresent"] = present
			if cfg.KeywordType == "absent" && present {
				return down(fmt.Errorf("forbidden keyword is present"), details, start)
			}
			if cfg.KeywordType != "absent" && !present {
				return down(fmt.Errorf("keyword is missing"), details, start)
			}
		}
		if cfg.JSONPath != "" {
			value, err := queryJSONPath(body, cfg.JSONPath)
			if err != nil {
				return down(err, details, start)
			}
			details["jsonValue"] = value
			if cfg.ExpectedValue != "" && fmt.Sprint(value) != cfg.ExpectedValue {
				return down(fmt.Errorf("JSON value %q does not equal expected %q", fmt.Sprint(value), cfg.ExpectedValue), details, start)
			}
		}
	} else {
		_ = resp.Body.Close()
	}
	if !statusAccepted(resp.StatusCode, cfg.AcceptedStatuses) {
		return down(fmt.Errorf("HTTP status %d is outside the accepted list", resp.StatusCode), details, start)
	}
	out := up(details, start)
	if cfg.LatencyWarningMS > 0 && out.LatencyMS != nil && *out.LatencyMS > cfg.LatencyWarningMS {
		out.Status = "degraded"
	}
	return out
}

func queryJSONPath(body []byte, path string) (any, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, fmt.Errorf("response is not JSON: %w", err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		if part == "" {
			continue
		}
		if arr, ok := value.([]any); ok {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 || n >= len(arr) {
				return nil, fmt.Errorf("JSON path %q missing at array index %q", path, part)
			}
			value = arr[n]
			continue
		}
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("JSON path %q missing at %q", path, part)
		}
		var exists bool
		value, exists = obj[part]
		if !exists {
			return nil, fmt.Errorf("JSON path %q missing at %q", path, part)
		}
	}
	return value, nil
}

func splitHostPortDefault(target string, defaultPort int) (string, int, error) {
	if strings.Contains(target, "://") {
		u, err := url.Parse(target)
		if err != nil {
			return "", 0, err
		}
		target = u.Host
	}
	host, portText, err := net.SplitHostPort(target)
	if err == nil {
		port, err := strconv.Atoi(portText)
		return host, port, err
	}
	return strings.Trim(target, "[]"), defaultPort, nil
}

func runTCP(ctx context.Context, m store.Monitor, cfg Config, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	port := cfg.Port
	if port == 0 {
		port = 80
	}
	host, parsedPort, err := splitHostPortDefault(m.Target, port)
	if err != nil {
		return down(err, nil, start)
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(parsedPort)))
	if err != nil {
		return down(err, map[string]any{"host": host, "port": parsedPort}, start)
	}
	_ = conn.Close()
	return up(map[string]any{"host": host, "port": parsedPort}, start)
}

func runPing(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	host := strings.TrimPrefix(strings.TrimPrefix(m.Target, "icmp://"), "ping://")
	ips, err := dialer.CheckHost(ctx, host)
	if err != nil {
		return down(err, nil, start)
	}
	if len(ips) == 0 {
		return down(fmt.Errorf("no usable IP address"), nil, start)
	}
	pinger, err := probing.NewPinger(ips[0].String())
	if err != nil {
		return down(err, nil, start)
	}
	pinger.Count = 3
	pinger.Timeout = 5 * time.Second
	pinger.SetPrivileged(false)
	if err := pinger.RunWithContext(ctx); err != nil {
		if priv := probing.New(ips[0].String()); priv != nil {
			priv.Count = 3
			priv.Timeout = 5 * time.Second
			priv.SetPrivileged(true)
			err = priv.RunWithContext(ctx)
			pinger = priv
		}
		if err != nil {
			return down(err, map[string]any{"ip": ips[0].String()}, start)
		}
	}
	stats := pinger.Statistics()
	details := map[string]any{"ip": ips[0].String(), "packetsSent": stats.PacketsSent, "packetsRecv": stats.PacketsRecv, "packetLoss": stats.PacketLoss}
	if stats.PacketsRecv == 0 {
		return down(fmt.Errorf("100%% packet loss"), details, start)
	}
	ms := int(stats.AvgRtt.Milliseconds())
	out := Outcome{Status: "up", LatencyMS: &ms, Details: details}
	if stats.PacketLoss > 0 {
		out.Status = "degraded"
	}
	return out
}

func runTLS(ctx context.Context, m store.Monitor, cfg Config, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	host, _, err := splitHostPortDefault(m.Target, 443)
	if err != nil {
		return down(err, nil, start)
	}
	data, err := intel.LookupTLS(ctx, dialer, host)
	details := map[string]any{"issuer": data.Issuer, "verified": data.Verified, "sans": data.SANs}
	if data.NotAfter != nil {
		details["notAfter"] = data.NotAfter
		details["daysRemaining"] = int(time.Until(*data.NotAfter).Hours() / 24)
	}
	if err != nil {
		return down(err, details, start)
	}
	if !data.Verified {
		return down(fmt.Errorf("certificate verification failed: %s", data.VerificationErr), details, start)
	}
	threshold := cfg.CertExpiryDays
	if threshold <= 0 {
		threshold = 14
	}
	if data.NotAfter != nil && time.Until(*data.NotAfter) < time.Duration(threshold)*24*time.Hour {
		out := up(details, start)
		out.Status = "degraded"
		out.Error = fmt.Sprintf("certificate expires in less than %d days", threshold)
		return out
	}
	return up(details, start)
}

func runDNS(ctx context.Context, m store.Monitor, cfg Config, resolver string) Outcome {
	start := time.Now()
	parts := strings.Fields(m.Target)
	name := m.Target
	typ := cfg.RecordType
	if len(parts) == 2 {
		typ, name = strings.ToUpper(parts[0]), parts[1]
	}
	if typ == "" {
		typ = "A"
	}
	data, err := intel.LookupDNS(ctx, resolver, name)
	if err != nil {
		return down(err, nil, start)
	}
	matches := []string{}
	for _, rec := range data.Records {
		if rec.Type == strings.ToUpper(typ) {
			matches = append(matches, rec.Value)
		}
	}
	details := map[string]any{"name": name, "type": strings.ToUpper(typ), "answers": matches}
	if len(matches) == 0 {
		return down(fmt.Errorf("no %s answer for %s", typ, name), details, start)
	}
	expected := cfg.Expected
	if expected == "" {
		expected = cfg.ExpectedValue
	}
	if expected != "" {
		found := false
		for _, answer := range matches {
			if answer == strings.TrimSuffix(strings.ToLower(expected), ".") || answer == expected {
				found = true
			}
		}
		if !found {
			return down(fmt.Errorf("expected DNS answer %q was absent", expected), details, start)
		}
	}
	return up(details, start)
}

func runWebSocket(ctx context.Context, m store.Monitor, safeDialer *safenet.Dialer, client *http.Client) Outcome {
	start := time.Now()
	u, err := url.Parse(m.Target)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Hostname() == "" || u.User != nil {
		return down(fmt.Errorf("target must be an absolute ws(s) URL without user info"), nil, start)
	}
	dialer := &websocket.Dialer{
		NetDialContext:   safeDialer.DialContext,
		HandshakeTimeout: time.Duration(m.TimeoutSeconds) * time.Second,
	}
	// Use the same cookie jar / root CAs as the shared HTTP client when available.
	if client != nil {
		if jar := client.Jar; jar != nil {
			dialer.Jar = jar
		}
		if tr, ok := client.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil {
			dialer.TLSClientConfig = tr.TLSClientConfig
		}
	}
	conn, response, err := dialer.DialContext(ctx, m.Target, nil)
	if response != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		return down(err, map[string]any{"target": m.Target}, start)
	}
	_ = conn.Close()
	return up(map[string]any{"target": m.Target, "scheme": u.Scheme, "host": u.Host}, start)
}

func runSMTP(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	host, port, err := splitHostPortDefault(m.Target, 25)
	if err != nil {
		return down(err, nil, start)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return down(err, map[string]any{"host": host, "port": port}, start)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	details := map[string]any{"host": host, "port": port}
	reader := textproto.NewReader(bufio.NewReader(io.LimitReader(conn, 8192)))
	if _, _, err := reader.ReadResponse(220); err != nil {
		return down(fmt.Errorf("SMTP greeting: %w", err), details, start)
	}
	if _, err := io.WriteString(conn, "EHLO crowsnest.local\r\n"); err != nil {
		return down(fmt.Errorf("SMTP EHLO: %w", err), details, start)
	}
	if _, _, err := reader.ReadResponse(250); err != nil {
		return down(fmt.Errorf("SMTP EHLO reply: %w", err), details, start)
	}
	_, _ = io.WriteString(conn, "QUIT\r\n")
	return up(details, start)
}

// Run executes one check attempt. Retry policy and incident transitions stay
// in internal/work so every monitor type behaves alike.
func Run(ctx context.Context, m store.Monitor, deps Deps) Outcome {
	cfg := parseConfig(m.Config)
	if deps.HTTPClient == nil {
		deps.HTTPClient = safenet.HTTPClient(false, time.Duration(m.TimeoutSeconds)*time.Second)
	}
	if deps.Dialer == nil {
		deps.Dialer = &safenet.Dialer{Timeout: time.Duration(m.TimeoutSeconds) * time.Second}
	}
	timeout := time.Duration(m.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch m.Type {
	case "http":
		return runHTTP(ctx, m, cfg, deps.HTTPClient, false)
	case "keyword":
		return runHTTP(ctx, m, cfg, deps.HTTPClient, true)
	case "json":
		return runHTTP(ctx, m, cfg, deps.HTTPClient, false)
	case "tcp":
		return runTCP(ctx, m, cfg, deps.Dialer)
	case "ping":
		return runPing(ctx, m, deps.Dialer)
	case "dns":
		return runDNS(ctx, m, cfg, deps.Resolver)
	case "tls":
		return runTLS(ctx, m, cfg, deps.Dialer)
	case "push":
		start := time.Now()
		if m.LastCheckAt == nil {
			return down(fmt.Errorf("no heartbeat received yet"), nil, start)
		}
		lateBy := time.Since(*m.LastCheckAt) - time.Duration(m.IntervalSeconds)*time.Second
		details := map[string]any{"lastHeartbeat": m.LastCheckAt, "lateBySeconds": int(lateBy.Seconds())}
		if lateBy > time.Duration(max(1, m.IntervalSeconds/2))*time.Second {
			return down(fmt.Errorf("heartbeat is late"), details, start)
		}
		ms := 0
		return Outcome{Status: "up", LatencyMS: &ms, Details: details}
	case "websocket":
		return runWebSocket(ctx, m, deps.Dialer, deps.HTTPClient)
	case "smtp":
		return runSMTP(ctx, m, deps.Dialer)
	case "postgres", "mysql", "redis":
		return runDatabase(ctx, m, deps.Dialer)
	case "grpc":
		return runGRPC(ctx, m, deps.Dialer)
	case "mqtt":
		return runMQTT(ctx, m, deps.Dialer)
	default:
		start := time.Now()
		return down(fmt.Errorf("unsupported monitor type %q", m.Type), nil, start)
	}
}

// RunWithRetries is shared by the local worker and remote probes.
func RunWithRetries(ctx context.Context, m store.Monitor, deps Deps) (Outcome, error) {
	attempts := 1 + m.Retries
	for attempt := 1; ; attempt++ {
		out := Run(ctx, m, deps)
		if err := ctx.Err(); err != nil {
			return Outcome{}, err
		}
		if out.Status != "down" || attempt >= attempts {
			if out.Details == nil {
				out.Details = map[string]any{}
			}
			out.Details["attempt"] = attempt
			out.Details["attempts"] = attempts
			return out, nil
		}
		timer := time.NewTimer(time.Duration(attempt) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Outcome{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
