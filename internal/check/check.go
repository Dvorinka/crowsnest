// Package check executes monitor probes and reports compact, structured
// up/down/degraded outcomes for the scheduler, workers and remote probes.
//
// Every outbound request goes through internal/safenet so a monitor cannot
// reach private or metadata addresses unless the operator permits them.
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

// Config is the decoded monitor configuration JSON.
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
	Community        string            `json:"community"`
	OID              string            `json:"oid"`
}

// Deps carries the shared HTTP client, safe dialer and DNS resolver for a run.
type Deps struct {
	HTTPClient   *http.Client
	Dialer       *safenet.Dialer
	Resolver     string
	ChromiumPath string
}

// Outcome is the result of one probe attempt.
type Outcome struct {
	Status    string         `json:"status"`
	LatencyMS *int           `json:"latencyMs,omitempty"`
	Error     string         `json:"error,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}

func decodeConfig(raw json.RawMessage) Config {
	cfg := Config{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	if cfg.KeywordType == "" {
		cfg.KeywordType = "present"
	}
	if cfg.Method == "" {
		cfg.Method = http.MethodGet
	}
	return cfg
}

func elapsedMillis(since time.Time) *int {
	ms := max(int(time.Since(since).Milliseconds()), 0)
	return &ms
}

// up builds a successful outcome with the elapsed probe time.
func up(details map[string]any, since time.Time) Outcome {
	return Outcome{Status: "up", LatencyMS: elapsedMillis(since), Details: details}
}

// down builds a failed outcome, keeping any collected details for diagnosis.
func down(err error, details map[string]any, since time.Time) Outcome {
	if details == nil {
		details = map[string]any{}
	}
	return Outcome{Status: "down", LatencyMS: elapsedMillis(since), Error: err.Error(), Details: details}
}

func statusMatches(code int, allowed []string) bool {
	if len(allowed) == 0 {
		return code >= http.StatusOK && code < http.StatusBadRequest
	}
	for _, entry := range allowed {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if rangeStart, rangeEnd, isRange := strings.Cut(entry, "-"); isRange {
			lo, loErr := strconv.Atoi(rangeStart)
			hi, hiErr := strconv.Atoi(rangeEnd)
			if loErr == nil && hiErr == nil && code >= lo && code <= hi {
				return true
			}
			continue
		}
		if exact, err := strconv.Atoi(entry); err == nil && code == exact {
			return true
		}
	}
	return false
}

func bodyWithinLimit(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func probeHTTP(ctx context.Context, m store.Monitor, cfg Config, client *http.Client, keywordCheck bool) Outcome {
	started := time.Now()
	target, err := url.Parse(m.Target)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Hostname() == "" {
		return down(fmt.Errorf("target must be an absolute http(s) URL"), nil, started)
	}
	method := strings.ToUpper(cfg.Method)
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, m.Target, bytes.NewBufferString(cfg.Body))
	if err != nil {
		return down(err, nil, started)
	}
	for name, value := range cfg.Headers {
		req.Header.Set(name, value)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "crowsnest-monitor/0.1")
	}
	resp, err := client.Do(req)
	if err != nil {
		return down(err, nil, started)
	}
	details := map[string]any{
		"statusCode": resp.StatusCode,
		"finalUrl":   resp.Request.URL.String(),
	}
	if keywordCheck || cfg.JSONPath != "" {
		body, readErr := bodyWithinLimit(resp)
		_ = resp.Body.Close()
		if readErr != nil {
			return down(readErr, details, started)
		}
		if keywordCheck {
			found := bytes.Contains(body, []byte(cfg.Keyword))
			details["keywordPresent"] = found
			if cfg.KeywordType == "absent" {
				if found {
					return down(fmt.Errorf("forbidden keyword is present"), details, started)
				}
			} else if !found {
				return down(fmt.Errorf("keyword is missing"), details, started)
			}
		}
		if cfg.JSONPath != "" {
			value, queryErr := lookupJSONPath(body, cfg.JSONPath)
			if queryErr != nil {
				return down(queryErr, details, started)
			}
			details["jsonValue"] = value
			if cfg.ExpectedValue != "" && fmt.Sprint(value) != cfg.ExpectedValue {
				return down(fmt.Errorf("JSON value %q does not equal expected %q", fmt.Sprint(value), cfg.ExpectedValue), details, started)
			}
		}
	} else {
		_ = resp.Body.Close()
	}
	if !statusMatches(resp.StatusCode, cfg.AcceptedStatuses) {
		return down(fmt.Errorf("HTTP status %d is outside the accepted list", resp.StatusCode), details, started)
	}
	result := up(details, started)
	if cfg.LatencyWarningMS > 0 && result.LatencyMS != nil && *result.LatencyMS > cfg.LatencyWarningMS {
		result.Status = "degraded"
	}
	return result
}

func lookupJSONPath(content []byte, path string) (any, error) {
	var decoded any
	if err := json.Unmarshal(content, &decoded); err != nil {
		return nil, fmt.Errorf("response is not JSON: %w", err)
	}
	for _, segment := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		if segment == "" {
			continue
		}
		switch node := decoded.(type) {
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return nil, fmt.Errorf("JSON path %q missing at array index %q", path, segment)
			}
			decoded = node[index]
		case map[string]any:
			next, present := node[segment]
			if !present {
				return nil, fmt.Errorf("JSON path %q missing at %q", path, segment)
			}
			decoded = next
		default:
			return nil, fmt.Errorf("JSON path %q missing at %q", path, segment)
		}
	}
	return decoded, nil
}

func hostAndPort(target string, fallbackPort int) (string, int, error) {
	if strings.Contains(target, "://") {
		parsed, err := url.Parse(target)
		if err != nil {
			return "", 0, err
		}
		target = parsed.Host
	}
	if host, portText, err := net.SplitHostPort(target); err == nil {
		port, convErr := strconv.Atoi(portText)
		return host, port, convErr
	}
	return strings.Trim(target, "[]"), fallbackPort, nil
}

func probeTCP(ctx context.Context, m store.Monitor, cfg Config, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	port := cfg.Port
	if port == 0 {
		port = 80
	}
	host, resolvedPort, err := hostAndPort(m.Target, port)
	if err != nil {
		return down(err, nil, started)
	}
	details := map[string]any{"host": host, "port": resolvedPort}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(resolvedPort)))
	if err != nil {
		return down(err, details, started)
	}
	_ = conn.Close()
	return up(details, started)
}

func probePing(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	host := strings.TrimPrefix(m.Target, "icmp://")
	host = strings.TrimPrefix(host, "ping://")
	addrs, err := dialer.CheckHost(ctx, host)
	if err != nil {
		return down(err, nil, started)
	}
	if len(addrs) == 0 {
		return down(fmt.Errorf("no usable IP address"), nil, started)
	}
	ip := addrs[0].String()
	pinger, err := probing.NewPinger(ip)
	if err != nil {
		return down(err, nil, started)
	}
	pinger.Count = 3
	pinger.Timeout = 5 * time.Second
	pinger.SetPrivileged(false)
	if runErr := pinger.RunWithContext(ctx); runErr != nil {
		privileged := probing.New(ip)
		if privileged != nil {
			privileged.Count = 3
			privileged.Timeout = 5 * time.Second
			privileged.SetPrivileged(true)
			runErr = privileged.RunWithContext(ctx)
			pinger = privileged
		}
		if runErr != nil {
			return down(runErr, map[string]any{"ip": ip}, started)
		}
	}
	stats := pinger.Statistics()
	details := map[string]any{
		"ip":          ip,
		"packetsSent": stats.PacketsSent,
		"packetsRecv": stats.PacketsRecv,
		"packetLoss":  stats.PacketLoss,
	}
	if stats.PacketsRecv == 0 {
		return down(fmt.Errorf("100%% packet loss"), details, started)
	}
	ms := int(stats.AvgRtt.Milliseconds())
	outcome := Outcome{Status: "up", LatencyMS: &ms, Details: details}
	if stats.PacketLoss > 0 {
		outcome.Status = "degraded"
	}
	return outcome
}

func probeTLS(ctx context.Context, m store.Monitor, cfg Config, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	host, _, err := hostAndPort(m.Target, 443)
	if err != nil {
		return down(err, nil, started)
	}
	cert, lookupErr := intel.LookupTLS(ctx, dialer, host)
	details := map[string]any{
		"issuer":   cert.Issuer,
		"verified": cert.Verified,
		"sans":     cert.SANs,
	}
	if cert.NotAfter != nil {
		details["notAfter"] = cert.NotAfter
		details["daysRemaining"] = int(time.Until(*cert.NotAfter).Hours() / 24)
	}
	if lookupErr != nil {
		return down(lookupErr, details, started)
	}
	if !cert.Verified {
		return down(fmt.Errorf("certificate verification failed: %s", cert.VerificationErr), details, started)
	}
	days := cfg.CertExpiryDays
	if days <= 0 {
		days = 14
	}
	if cert.NotAfter != nil && time.Until(*cert.NotAfter) < time.Duration(days)*24*time.Hour {
		outcome := up(details, started)
		outcome.Status = "degraded"
		outcome.Error = fmt.Sprintf("certificate expires in less than %d days", days)
		return outcome
	}
	return up(details, started)
}

func probeDNS(ctx context.Context, m store.Monitor, cfg Config, resolver string) Outcome {
	started := time.Now()
	name := m.Target
	recordType := cfg.RecordType
	if fields := strings.Fields(m.Target); len(fields) == 2 {
		recordType, name = strings.ToUpper(fields[0]), fields[1]
	}
	if recordType == "" {
		recordType = "A"
	}
	data, err := intel.LookupDNS(ctx, resolver, name)
	if err != nil {
		return down(err, nil, started)
	}
	wantedType := strings.ToUpper(recordType)
	answers := []string{}
	for _, record := range data.Records {
		if record.Type == wantedType {
			answers = append(answers, record.Value)
		}
	}
	details := map[string]any{"name": name, "type": wantedType, "answers": answers}
	if len(answers) == 0 {
		return down(fmt.Errorf("no %s answer for %s", recordType, name), details, started)
	}
	expected := cfg.Expected
	if expected == "" {
		expected = cfg.ExpectedValue
	}
	if expected != "" {
		normalized := strings.TrimSuffix(strings.ToLower(expected), ".")
		matched := false
		for _, answer := range answers {
			if answer == normalized || answer == expected {
				matched = true
			}
		}
		if !matched {
			return down(fmt.Errorf("expected DNS answer %q was absent", expected), details, started)
		}
	}
	return up(details, started)
}

func probeWebSocket(ctx context.Context, m store.Monitor, safeDialer *safenet.Dialer, client *http.Client) Outcome {
	started := time.Now()
	target, err := url.Parse(m.Target)
	if err != nil || (target.Scheme != "ws" && target.Scheme != "wss") || target.Hostname() == "" || target.User != nil {
		return down(fmt.Errorf("target must be an absolute ws(s) URL without user info"), nil, started)
	}
	dialer := &websocket.Dialer{
		NetDialContext:   safeDialer.DialContext,
		HandshakeTimeout: time.Duration(m.TimeoutSeconds) * time.Second,
	}
	if client != nil {
		if client.Jar != nil {
			dialer.Jar = client.Jar
		}
		if transport, ok := client.Transport.(*http.Transport); ok && transport.TLSClientConfig != nil {
			dialer.TLSClientConfig = transport.TLSClientConfig
		}
	}
	conn, response, err := dialer.DialContext(ctx, m.Target, nil)
	if response != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		return down(err, map[string]any{"target": m.Target}, started)
	}
	_ = conn.Close()
	return up(map[string]any{"target": m.Target, "scheme": target.Scheme, "host": target.Host}, started)
}

func probeSMTP(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	host, port, err := hostAndPort(m.Target, 25)
	if err != nil {
		return down(err, nil, started)
	}
	details := map[string]any{"host": host, "port": port}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return down(err, details, started)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stopWatch := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopWatch()

	reader := textproto.NewReader(bufio.NewReader(io.LimitReader(conn, 8192)))
	if _, _, err := reader.ReadResponse(220); err != nil {
		return down(fmt.Errorf("SMTP greeting: %w", err), details, started)
	}
	if _, err := io.WriteString(conn, "EHLO crowsnest.local\r\n"); err != nil {
		return down(fmt.Errorf("SMTP EHLO: %w", err), details, started)
	}
	if _, _, err := reader.ReadResponse(250); err != nil {
		return down(fmt.Errorf("SMTP EHLO reply: %w", err), details, started)
	}
	_, _ = io.WriteString(conn, "QUIT\r\n")
	return up(details, started)
}

func probePush(m store.Monitor) Outcome {
	started := time.Now()
	if m.LastCheckAt == nil {
		return down(fmt.Errorf("no heartbeat received yet"), nil, started)
	}
	interval := time.Duration(m.IntervalSeconds) * time.Second
	lateBy := time.Since(*m.LastCheckAt) - interval
	details := map[string]any{
		"lastHeartbeat": m.LastCheckAt,
		"lateBySeconds": int(lateBy.Seconds()),
	}
	if lateBy > time.Duration(max(1, m.IntervalSeconds/2))*time.Second {
		return down(fmt.Errorf("heartbeat is late"), details, started)
	}
	zero := 0
	return Outcome{Status: "up", LatencyMS: &zero, Details: details}
}

// Run performs one probe attempt for the monitor type. Retry policy and
// incident transitions stay in internal/work so all monitor types share them.
func Run(ctx context.Context, m store.Monitor, deps Deps) Outcome {
	cfg := decodeConfig(m.Config)
	intervalTimeout := time.Duration(m.TimeoutSeconds) * time.Second
	if deps.HTTPClient == nil {
		deps.HTTPClient = safenet.HTTPClient(false, intervalTimeout)
	}
	if deps.Dialer == nil {
		deps.Dialer = &safenet.Dialer{Timeout: intervalTimeout}
	}
	timeout := intervalTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch m.Type {
	case "http":
		return probeHTTP(ctx, m, cfg, deps.HTTPClient, false)
	case "keyword":
		return probeHTTP(ctx, m, cfg, deps.HTTPClient, true)
	case "json":
		return probeHTTP(ctx, m, cfg, deps.HTTPClient, false)
	case "tcp":
		return probeTCP(ctx, m, cfg, deps.Dialer)
	case "ping":
		return probePing(ctx, m, deps.Dialer)
	case "dns":
		return probeDNS(ctx, m, cfg, deps.Resolver)
	case "tls":
		return probeTLS(ctx, m, cfg, deps.Dialer)
	case "push":
		return probePush(m)
	case "websocket":
		return probeWebSocket(ctx, m, deps.Dialer, deps.HTTPClient)
	case "smtp":
		return probeSMTP(ctx, m, deps.Dialer)
	case "postgres", "mysql", "redis":
		return runDatabase(ctx, m, deps.Dialer)
	case "grpc":
		return runGRPC(ctx, m, deps.Dialer)
	case "mqtt":
		return runMQTT(ctx, m, deps.Dialer)
	case "ntp":
		return probeNTP(ctx, m, deps.Dialer)
	case "snmp":
		return probeSNMP(ctx, m, cfg, deps.Dialer)
	case "browser":
		return probeBrowser(ctx, m, cfg, deps)
	default:
		started := time.Now()
		return down(fmt.Errorf("unsupported monitor type %q", m.Type), nil, started)
	}
}

// RunWithRetries repeats a failed probe up to the monitor's retry budget and
// records the attempt count on the outcome. It is shared by workers and probes.
func RunWithRetries(ctx context.Context, m store.Monitor, deps Deps) (Outcome, error) {
	total := 1 + m.Retries
	for attempt := 1; ; attempt++ {
		outcome := Run(ctx, m, deps)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Outcome{}, ctxErr
		}
		if outcome.Status != "down" || attempt >= total {
			if outcome.Details == nil {
				outcome.Details = map[string]any{}
			}
			outcome.Details["attempt"] = attempt
			outcome.Details["attempts"] = total
			return outcome, nil
		}
		wait := time.NewTimer(time.Duration(attempt) * time.Second)
		select {
		case <-ctx.Done():
			wait.Stop()
			return Outcome{}, ctx.Err()
		case <-wait.C:
		}
	}
}
