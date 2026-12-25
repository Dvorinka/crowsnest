// Command loadtest drives synthetic event batches against crowsnest ingest
// endpoints using only the Go standard library.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type config struct {
	baseURL     string
	key         string
	protocol    string
	slug        string
	concurrency int
	duration    time.Duration
	batchSize   int
	dsnProject  int64
	useGzip     bool
}

type report struct {
	Requests  int64         `json:"requests"`
	Events    int64         `json:"events"`
	Accepted  int64         `json:"accepted"`
	Errors    int64         `json:"errors"`
	Duration  time.Duration `json:"duration"`
	EventsSec float64       `json:"eventsPerSec"`
	P50       time.Duration `json:"p50"`
	P95       time.Duration `json:"p95"`
	P99       time.Duration `json:"p99"`
}

func endpointAndBody(cfg config, seq int64) (string, []byte, error) {
	base := strings.TrimRight(cfg.baseURL, "/")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	switch cfg.protocol {
	case "http":
		items := make([]map[string]any, cfg.batchSize)
		for i := range items {
			items[i] = map[string]any{
				"id":         fmt.Sprintf("lt_%d_%d", seq, i),
				"name":       "loadtest event",
				"time":       now,
				"distinctId": fmt.Sprintf("host_%d", i%64),
				"properties": map[string]any{"seq": seq, "idx": i, "durationMs": (i % 250) + 1},
			}
		}
		b, err := json.Marshal(map[string]any{"events": items})
		return base + "/api/v1/events", b, err
	case "posthog":
		items := make([]map[string]any, cfg.batchSize)
		for i := range items {
			items[i] = map[string]any{
				"uuid":        fmt.Sprintf("lt_ph_%d_%d", seq, i),
				"event":       "loadtest event",
				"timestamp":   now,
				"distinct_id": fmt.Sprintf("host_%d", i%64),
				"properties":  map[string]any{"seq": seq, "idx": i, "durationMs": (i % 250) + 1},
			}
		}
		b, err := json.Marshal(map[string]any{"api_key": cfg.key, "batch": items})
		return base + "/ingest/posthog/batch", b, err
	case "segment":
		items := make([]map[string]any, cfg.batchSize)
		for i := range items {
			items[i] = map[string]any{
				"type":       "track",
				"messageId":  fmt.Sprintf("lt_seg_%d_%d", seq, i),
				"event":      "loadtest event",
				"timestamp":  now,
				"userId":     fmt.Sprintf("user_%d", i%64),
				"properties": map[string]any{"seq": seq, "idx": i},
			}
		}
		b, err := json.Marshal(map[string]any{"writeKey": cfg.key, "batch": items})
		return base + "/ingest/segment/v1/batch", b, err
	case "webhook":
		if strings.TrimSpace(cfg.slug) == "" {
			return "", nil, fmt.Errorf("-slug is required for webhook protocol")
		}
		items := make([]map[string]any, cfg.batchSize)
		for i := range items {
			items[i] = map[string]any{
				"id":          fmt.Sprintf("lt_wh_%d_%d", seq, i),
				"event":       "loadtest webhook",
				"distinct_id": fmt.Sprintf("wh_%d", i%64),
				"timestamp":   now,
				"seq":         seq,
			}
		}
		b, err := json.Marshal(items)
		return base + "/ingest/webhook/" + cfg.slug, b, err
	case "errors":
		if cfg.dsnProject <= 0 {
			return "", nil, fmt.Errorf("-dsn-project is required for errors protocol")
		}
		if strings.TrimSpace(cfg.key) == "" {
			return "", nil, fmt.Errorf("-key must be the Sentry DSN public key for errors protocol")
		}
		var buf bytes.Buffer
		firstID := loadtestEventID(seq, 0)
		header, _ := json.Marshal(map[string]any{"event_id": firstID})
		buf.Write(header)
		buf.WriteByte('\n')
		for i := 0; i < cfg.batchSize; i++ {
			eventID := loadtestEventID(seq, i)
			payload, err := json.Marshal(map[string]any{
				"event_id":    eventID,
				"timestamp":   time.Now().UTC().Unix(),
				"level":       "error",
				"platform":    "go",
				"release":     "loadtest@0.1.0",
				"environment": "loadtest",
				"message":     "synthetic load test error",
				"tags":        map[string]any{"service": "loadtest"},
				"user":        map[string]any{"id": fmt.Sprintf("user_%d", i%64)},
				"exception": map[string]any{"values": []any{map[string]any{
					"type": "LoadTestError", "value": "synthetic load test error",
					"stacktrace": map[string]any{"frames": []any{map[string]any{
						"function": "loadTest", "filename": "loadtest.go", "lineno": 42, "in_app": true,
					}}},
				}}},
			})
			if err != nil {
				return "", nil, err
			}
			itemHeader, _ := json.Marshal(map[string]any{"type": "event", "length": len(payload)})
			buf.Write(itemHeader)
			buf.WriteByte('\n')
			buf.Write(payload)
			buf.WriteByte('\n')
		}
		endpoint := base + "/api/" + strconv.FormatInt(cfg.dsnProject, 10) + "/envelope/?sentry_key=" + url.QueryEscape(cfg.key)
		return endpoint, buf.Bytes(), nil
	case "traces":
		nowNS := time.Now().UTC().UnixNano()
		spans := make([]map[string]any, cfg.batchSize)
		for i := range spans {
			tid := fmt.Sprintf("%016x%016x", uint64(seq), uint64(i))
			sid := fmt.Sprintf("%016x", uint64(seq)*1000+uint64(i)+1)
			startNS := nowNS - int64((i%50+5)*1_000_000)
			spans[i] = map[string]any{
				"traceId":           tid,
				"spanId":            sid,
				"name":              "GET /api/orders",
				"kind":              2,
				"startTimeUnixNano": strconv.FormatInt(startNS, 10),
				"endTimeUnixNano":   strconv.FormatInt(nowNS, 10),
				"status":            map[string]any{"code": 1},
				"attributes": []map[string]any{
					{"key": "http.request.method", "value": map[string]any{"stringValue": "GET"}},
					{"key": "http.route", "value": map[string]any{"stringValue": "/api/orders"}},
					{"key": "http.response.status_code", "value": map[string]any{"intValue": "200"}},
				},
			}
		}
		b, err := json.Marshal(map[string]any{
			"resourceSpans": []map[string]any{{
				"resource": map[string]any{
					"attributes": []map[string]any{
						{"key": "service.name", "value": map[string]any{"stringValue": "loadtest-api"}},
						{"key": "deployment.environment.name", "value": map[string]any{"stringValue": "loadtest"}},
					},
				},
				"scopeSpans": []map[string]any{{
					"scope": map[string]any{"name": "loadtest"},
					"spans": spans,
				}},
			}},
		})
		return base + "/otlp/v1/traces", b, err
	case "logs":
		nowNS := strconv.FormatInt(time.Now().UTC().UnixNano(), 10)
		records := make([]map[string]any, cfg.batchSize)
		for i := range records {
			records[i] = map[string]any{
				"timeUnixNano":   nowNS,
				"severityNumber": 9,
				"severityText":   "INFO",
				"body":           map[string]any{"stringValue": fmt.Sprintf("loadtest log line seq=%d idx=%d", seq, i)},
				"traceId":        fmt.Sprintf("%016x%016x", uint64(seq), uint64(i%8)),
				"spanId":         fmt.Sprintf("%016x", uint64(i%8)+1),
				"attributes": []map[string]any{
					{"key": "seq", "value": map[string]any{"intValue": strconv.FormatInt(seq, 10)}},
				},
			}
		}
		b, err := json.Marshal(map[string]any{
			"resourceLogs": []map[string]any{{
				"resource": map[string]any{
					"attributes": []map[string]any{
						{"key": "service.name", "value": map[string]any{"stringValue": "loadtest-api"}},
						{"key": "deployment.environment.name", "value": map[string]any{"stringValue": "loadtest"}},
					},
				},
				"scopeLogs": []map[string]any{{
					"scope":      map[string]any{"name": "loadtest"},
					"logRecords": records,
				}},
			}},
		})
		return base + "/otlp/v1/logs", b, err
	case "loki":
		nowNS := time.Now().UTC().UnixNano()
		values := make([][2]string, cfg.batchSize)
		for i := range values {
			values[i] = [2]string{
				strconv.FormatInt(nowNS+int64(i), 10),
				fmt.Sprintf(`{"msg":"loadtest loki line","seq":%d,"idx":%d,"level":"info"}`, seq, i),
			}
		}
		b, err := json.Marshal(map[string]any{
			"streams": []map[string]any{{
				"stream": map[string]string{"service": "loadtest-api", "env": "loadtest", "level": "info"},
				"values": values,
			}},
		})
		return base + "/loki/api/v1/push", b, err
	default:
		return "", nil, fmt.Errorf("unknown protocol %q (use http, posthog, segment, webhook, errors, traces, logs, loki)", cfg.protocol)
	}
}

// loadtestEventID builds a deterministic 32-hex Sentry event ID per request
// and item index without allocating random IDs.
func loadtestEventID(seq int64, i int) string {
	return fmt.Sprintf("%016x%016x", uint64(seq), uint64(i))
}

func run(ctx context.Context, client *http.Client, cfg config) (report, error) {
	if cfg.concurrency < 1 {
		cfg.concurrency = 1
	}
	if cfg.batchSize < 1 {
		cfg.batchSize = 1
	}
	var seq, reqs, evts, accepted, errs atomic.Int64
	var mu sync.Mutex
	var latencies []time.Duration

	deadlineCtx, cancel := context.WithTimeout(ctx, cfg.duration)
	defer cancel()
	start := time.Now()
	var wg sync.WaitGroup
	for range cfg.concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for deadlineCtx.Err() == nil {
				id := seq.Add(1)
				url, body, err := endpointAndBody(cfg, id)
				if err != nil {
					errs.Add(1)
					continue
				}
				payload := body
				compressed := false
				if cfg.useGzip {
					var buf bytes.Buffer
					gw := gzip.NewWriter(&buf)
					_, _ = gw.Write(body)
					_ = gw.Close()
					payload = buf.Bytes()
					compressed = true
				}
				req, err := http.NewRequestWithContext(deadlineCtx, http.MethodPost, url, bytes.NewReader(payload))
				if err != nil {
					errs.Add(1)
					continue
				}
				if cfg.protocol == "errors" {
					req.Header.Set("Content-Type", "application/x-sentry-envelope")
				} else {
					req.Header.Set("Content-Type", "application/json")
				}
				if compressed {
					req.Header.Set("Content-Encoding", "gzip")
				}
				if cfg.key != "" && (cfg.protocol == "http" || cfg.protocol == "webhook" || cfg.protocol == "traces" || cfg.protocol == "logs" || cfg.protocol == "loki") {
					req.Header.Set("Authorization", "Bearer "+cfg.key)
				}
				t0 := time.Now()
				resp, err := client.Do(req)
				lat := time.Since(t0)
				if err != nil {
					if deadlineCtx.Err() == nil {
						errs.Add(1)
					}
					continue
				}
				rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				reqs.Add(1)
				evts.Add(int64(cfg.batchSize))
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					var out struct {
						Accepted int64 `json:"accepted"`
					}
					if cfg.protocol == "errors" && resp.StatusCode == http.StatusAccepted {
						// The Sentry receiver answers 202 when the issues module
						// is disabled and the items were intentionally dropped.
					} else if json.Unmarshal(rawResp, &out) == nil && out.Accepted > 0 {
						accepted.Add(out.Accepted)
					} else {
						accepted.Add(int64(cfg.batchSize))
					}
				} else {
					errs.Add(1)
				}
				mu.Lock()
				latencies = append(latencies, lat)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		idx := int(float64(len(latencies)-1) * p)
		return latencies[idx]
	}
	r := report{
		Requests: reqs.Load(),
		Events:   evts.Load(),
		Accepted: accepted.Load(),
		Errors:   errs.Load(),
		Duration: elapsed,
		P50:      pct(0.50),
		P95:      pct(0.95),
		P99:      pct(0.99),
	}
	if elapsed > 0 {
		r.EventsSec = float64(r.Accepted) / elapsed.Seconds()
	}
	return r, nil
}

func main() {
	var cfg config
	flag.StringVar(&cfg.baseURL, "url", "http://127.0.0.1:8080", "target crowsnest base URL")
	flag.StringVar(&cfg.key, "key", "", "cni_ or cn_ ingest key")
	flag.StringVar(&cfg.protocol, "protocol", "http", "protocol: http, posthog, segment, webhook, errors, traces, logs, loki")
	flag.StringVar(&cfg.slug, "slug", "", "webhook mapping slug (for -protocol webhook)")
	flag.Int64Var(&cfg.dsnProject, "dsn-project", 0, "Sentry DSN project id (for -protocol errors; -key is the DSN public key)")
	flag.IntVar(&cfg.concurrency, "concurrency", 4, "concurrent worker goroutines")
	flag.DurationVar(&cfg.duration, "duration", 5*time.Second, "load test duration")
	flag.IntVar(&cfg.batchSize, "batch", 25, "events per request")
	flag.BoolVar(&cfg.useGzip, "gzip", false, "gzip-compress request bodies")
	flag.Parse()

	if cfg.key == "" {
		fmt.Fprintln(os.Stderr, "loadtest: -key is required")
		os.Exit(2)
	}
	if cfg.protocol == "errors" && cfg.dsnProject <= 0 {
		fmt.Fprintln(os.Stderr, "loadtest: -dsn-project is required for -protocol errors")
		os.Exit(2)
	}
	rep, err := run(context.Background(), &http.Client{Timeout: 10 * time.Second}, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
	fmt.Printf("requests=%d events=%d accepted=%d errors=%d duration=%s events_per_sec=%.1f p50=%s p95=%s p99=%s\n",
		rep.Requests, rep.Events, rep.Accepted, rep.Errors, rep.Duration.Round(time.Millisecond),
		rep.EventsSec, rep.P50.Round(time.Microsecond), rep.P95.Round(time.Microsecond), rep.P99.Round(time.Microsecond))
}
