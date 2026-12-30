package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
	writev2 "github.com/prometheus/prometheus/prompb/io/prometheus/write/v2"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
	"github.com/Dvorinka/crowsnest/migrations"
)

func soundingsTestServer(t *testing.T, allowPrivate bool) (testServer, *metrics.Store) {
	t.Helper()
	pool := testdb.New(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatalf("migration provider: %v", err)
	}
	defer provider.Close()
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	st := store.New(pool)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatalf("open metrics store: %v", err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	engine := New(Deps{
		DB:           pool,
		Store:        st,
		Queue:        jobs.NewQueue(pool),
		PublicURL:    "http://127.0.0.1:8080",
		SecretKey:    strings.Repeat("k", 40),
		Version:      "test",
		AllowPrivate: allowPrivate,
		Metrics:      ms,
	})
	return testServer{t: t, engine: engine, pool: pool}, ms
}

func (ts testServer) doRaw(method, path string, body []byte, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	ts.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	ts.engine.ServeHTTP(rec, req)
	return rec
}

func TestGrafanaPrometheusDataSourceContractAndIsolation(t *testing.T) {
	ts, ms := soundingsTestServer(t, true)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	// Enable metrics on proj_default.
	w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/metrics", `{"enabled":true}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("enable metrics: %d %s", w.Code, w.Body.String())
	}

	// Create a second project (with metrics enabled) for isolation testing.
	w, projResp := ts.do(http.MethodPost, "/api/v1/workspaces/ws_default/projects", `{"name":"Project B","slug":"proj-b"}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create project B: %d %s", w.Code, w.Body.String())
	}
	projB := projResp["id"].(string)
	w, _ = ts.do(http.MethodPatch, "/api/v1/project-modules/metrics", `{"enabled":true}`, map[string]string{"X-Crowsnest-CSRF": csrf, "X-Crowsnest-Project": projB}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("enable metrics on projB: %d %s", w.Code, w.Body.String())
	}

	// Create cni_ ingest key for proj_default (metrics protocol) and projB.
	w, ikResp := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Prom A","protocols":["metrics"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key A: %d %s", w.Code, w.Body.String())
	}
	keyA := ikResp["secret"].(string)

	w, ikBResp := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Prom B","protocols":["metrics"]}`, map[string]string{"X-Crowsnest-CSRF": csrf, "X-Crowsnest-Project": projB}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key B: %d %s", w.Code, w.Body.String())
	}
	keyB := ikBResp["secret"].(string)

	// Ingest realistic node_exporter series via Remote Write 1.0 into proj_default.
	now := time.Now().UTC().Truncate(time.Second)
	t1 := now.Add(-2 * time.Minute).UnixMilli()
	t2 := now.Add(-1 * time.Minute).UnixMilli()
	t3 := now.UnixMilli()
	rw1 := &prompb.WriteRequest{
		Timeseries: []prompb.TimeSeries{
			{
				Labels:  []prompb.Label{{Name: "__name__", Value: "node_cpu_seconds_total"}, {Name: "instance", Value: "node-1:9100"}, {Name: "cpu", Value: "0"}, {Name: "mode", Value: "user"}},
				Samples: []prompb.Sample{{Value: 100, Timestamp: t1}, {Value: 130, Timestamp: t2}, {Value: 160, Timestamp: t3}},
			},
			{
				Labels:  []prompb.Label{{Name: "__name__", Value: "node_memory_MemAvailable_bytes"}, {Name: "instance", Value: "node-1:9100"}},
				Samples: []prompb.Sample{{Value: 4e9, Timestamp: t3}},
			},
			{
				Labels:  []prompb.Label{{Name: "__name__", Value: "node_memory_MemTotal_bytes"}, {Name: "instance", Value: "node-1:9100"}},
				Samples: []prompb.Sample{{Value: 8e9, Timestamp: t3}},
			},
			{
				Labels:  []prompb.Label{{Name: "__name__", Value: "node_filesystem_size_bytes"}, {Name: "instance", Value: "node-1:9100"}, {Name: "mountpoint", Value: "/"}},
				Samples: []prompb.Sample{{Value: 1e11, Timestamp: t3}},
			},
			{
				Labels:  []prompb.Label{{Name: "__name__", Value: "node_load1"}, {Name: "instance", Value: "node-1:9100"}},
				Samples: []prompb.Sample{{Value: 1.25, Timestamp: t3}},
			},
		},
		Metadata: []prompb.MetricMetadata{{
			Type: prompb.MetricMetadata_GAUGE, MetricFamilyName: "node_load1", Help: "1 minute load average",
		}},
	}
	rawRW1, _ := rw1.Marshal()
	rec := ts.doRaw(http.MethodPost, "/api/v1/write", snappy.Encode(nil, rawRW1), map[string]string{
		"Authorization": "Bearer " + keyA, "Content-Type": "application/x-protobuf", "X-Prometheus-Remote-Write-Version": "0.1.0",
	}, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remote write v1 A: %d %s", rec.Code, rec.Body.String())
	}

	// Write a secret series into projB via Remote Write 2.0.
	rw2 := &writev2.Request{
		Symbols: []string{"", "__name__", "secret_proj_b_load", "instance", "vault-1"},
		Timeseries: []writev2.TimeSeries{{
			LabelsRefs: []uint32{1, 2, 3, 4},
			Samples:    []writev2.Sample{{Value: 77, Timestamp: t3}},
		}},
	}
	rawRW2, _ := rw2.Marshal()
	rec = ts.doRaw(http.MethodPost, "/api/v1/write", snappy.Encode(nil, rawRW2), map[string]string{
		"Authorization": "Bearer " + keyB, "Content-Type": "application/x-protobuf;proto=io.prometheus.write.v2.Request", "X-Prometheus-Remote-Write-Version": "2.0.0",
	}, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remote write v2 B: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Prometheus-Remote-Write-Written-Samples") != "1" {
		t.Fatalf("expected X-Prometheus-Remote-Write-Written-Samples=1 on RW2, got %q", rec.Header().Get("X-Prometheus-Remote-Write-Written-Samples"))
	}

	// Grafana read key for proj_default.
	w, readKey := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"Grafana","scopes":["metrics:read"],"projectId":"proj_default"}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create metrics:read key: %d %s", w.Code, w.Body.String())
	}
	auth := bearer(readKey["token"].(string))

	// Instant query (GET and POST form).
	w, body := ts.do(http.MethodGet, fmt.Sprintf("/api/v1/query?query=node_load1&time=%d", now.Unix()), "", auth, nil)
	if w.Code != http.StatusOK || body["status"] != "success" {
		t.Fatalf("GET /query: %d %s", w.Code, w.Body.String())
	}
	data := body["data"].(map[string]any)
	if data["resultType"] != "vector" || len(data["result"].([]any)) != 1 {
		t.Fatalf("GET /query data = %#v", data)
	}
	rec = ts.doRaw(http.MethodPost, "/api/v1/query", []byte(fmt.Sprintf("query=100*(1-node_memory_MemAvailable_bytes/node_memory_MemTotal_bytes)&time=%d", now.Unix())), map[string]string{
		"Authorization": auth["Authorization"], "Content-Type": "application/x-www-form-urlencoded",
	}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"50"`) {
		t.Fatalf("POST /query mem%%: %d %s", rec.Code, rec.Body.String())
	}

	// Range query (rate of node_cpu_seconds_total).
	w, body = ts.do(http.MethodGet, fmt.Sprintf("/api/v1/query_range?query=%s&start=%d&end=%d&step=60s", "rate(node_cpu_seconds_total[2m])", now.Add(-2*time.Minute).Unix(), now.Unix()), "", auth, nil)
	if w.Code != http.StatusOK || body["status"] != "success" {
		t.Fatalf("GET /query_range: %d %s", w.Code, w.Body.String())
	}
	if body["data"].(map[string]any)["resultType"] != "matrix" {
		t.Fatalf("expected matrix result, got %#v", body["data"])
	}

	// Point-per-pixel downsampling: clamp step so 24h never exceeds maxPoints per series.
	seedStart := now.Add(-50 * time.Minute).Truncate(time.Second)
	for i := 0; i < 4; i++ {
		tsISO := seedStart.Add(time.Duration(i*10) * time.Minute)
		if _, err := ms.WriteSamples(t.Context(), "proj_default", []metrics.Sample{{
			Labels:      []metrics.Label{{Name: "__name__", Value: "downsample_test_metric"}, {Name: "host", Value: "h1"}},
			TimestampMS: tsISO.UnixMilli(),
			Value:       float64(i + 1),
		}}, nil); err != nil {
			t.Fatalf("seed downsample metric: %v", err)
		}
	}
	rangeURL := fmt.Sprintf("/api/v1/query_range?query=downsample_test_metric&start=%d&end=%d&step=1s&maxPoints=3000",
		now.Add(-24*time.Hour).Unix(), now.Unix())
	rec = ts.doRaw(http.MethodGet, rangeURL, nil, map[string]string{"Authorization": auth["Authorization"]}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("downsampled query_range = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Crowsnest-Step-Seconds"); got == "" {
		t.Fatal("downsampled query_range missing X-Crowsnest-Step-Seconds header")
	} else if stepSec, _ := strconv.ParseFloat(got, 64); stepSec < 29 {
		t.Fatalf("effective step = %v s, want at least ~29 s for 24h/3000", stepSec)
	}
	var downsampleResp struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Values [][2]any `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &downsampleResp); err != nil {
		t.Fatalf("decode downsampled response: %v", err)
	}
	if len(downsampleResp.Data.Result) != 1 {
		t.Fatalf("downsampled result series = %d, want 1", len(downsampleResp.Data.Result))
	}
	if pts := len(downsampleResp.Data.Result[0].Values); pts < 2 || pts > 3001 {
		t.Fatalf("downsampled points = %d, want 2..3001", pts)
	}
	// Explicit smaller pixel budget clamps further via the pixels alias.
	rec = ts.doRaw(http.MethodGet, fmt.Sprintf("/api/v1/query_range?query=downsample_test_metric&start=%d&end=%d&step=1s&pixels=1440",
		now.Add(-24*time.Hour).Unix(), now.Unix()), nil, map[string]string{"Authorization": auth["Authorization"]}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("pixels query_range = %d %s", rec.Code, rec.Body.String())
	}
	var pixelResp struct {
		Data struct {
			Result []struct {
				Values [][2]any `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pixelResp); err != nil {
		t.Fatal(err)
	}
	if pts := len(pixelResp.Data.Result[0].Values); pts > 1441 {
		t.Fatalf("pixels=1440 returned %d points, want <= 1441", pts)
	}
	// Without maxPoints the existing 11,000-point guard still rejects 1s over 24h.
	rec = ts.doRaw(http.MethodGet, fmt.Sprintf("/api/v1/query_range?query=downsample_test_metric&start=%d&end=%d&step=1s",
		now.Add(-24*time.Hour).Unix(), now.Unix()), nil, map[string]string{"Authorization": auth["Authorization"]}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unclamped fine range = %d, want 400", rec.Code)
	}

	// labels, label values, series, metadata.
	w, body = ts.do(http.MethodGet, "/api/v1/labels", "", auth, nil)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), metrics.ProjectLabel) || strings.Contains(w.Body.String(), "secret_proj_b") {
		t.Fatalf("GET /labels: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/label/__name__/values", "", auth, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "node_load1") || strings.Contains(w.Body.String(), "secret_proj_b_load") {
		t.Fatalf("GET /label/__name__/values: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/series?match[]=node_load1", "", auth, nil)
	if w.Code != http.StatusOK || len(body["data"].([]any)) != 1 {
		t.Fatalf("GET /series: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/metadata?metric=node_load1", "", auth, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "1 minute load average") {
		t.Fatalf("GET /metadata: %d %s", w.Code, w.Body.String())
	}

	// Direct cross-project query attempt returns zero series.
	w, body = ts.do(http.MethodGet, fmt.Sprintf(`/api/v1/query?query=%s&time=%d`, `secret_proj_b_load`, now.Unix()), "", auth, nil)
	if w.Code != http.StatusOK || len(body["data"].(map[string]any)["result"].([]any)) != 0 {
		t.Fatalf("cross-project leak: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, fmt.Sprintf("/api/v1/query?query=%%7B__crowsnest_project__%%3D%%22%s%%22%%7D&time=%d", projB, now.Unix()), "", auth, nil)
	if w.Code != http.StatusOK || len(body["data"].(map[string]any)["result"].([]any)) != 0 {
		t.Fatalf("explicit ProjectLabel matcher leak: %d %s", w.Code, w.Body.String())
	}

	// Browser navigation to GET /metrics without Authorization returns SPA HTML; Bearer cn_ returns Prometheus text.
	rec = ts.doRaw(http.MethodGet, "/metrics", nil, map[string]string{"Accept": "text/html,application/xhtml+xml"}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("browser GET /metrics: %d ct=%q body=%s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	rec = ts.doRaw(http.MethodGet, "/metrics", nil, auth, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "crowsnest_metrics_active_series") {
		t.Fatalf("scraper GET /metrics: %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSoundingsOTLPScrapeAlertAndImport(t *testing.T) {
	ts, _ := soundingsTestServer(t, true)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	headers := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Disabled metrics module returns 202 and drops on ingest, and 403 module_disabled on read.
	w, ikResp := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Prom","protocols":["metrics"]}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	key := ikResp["secret"].(string)

	otlpReq := &colmetricspb.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricspb.ResourceMetrics{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "payments"}}},
			}},
			ScopeMetrics: []*metricspb.ScopeMetrics{{
				Metrics: []*metricspb.Metric{{
					Name: "app.queue_depth",
					Data: &metricspb.Metric_Gauge{Gauge: &metricspb.Gauge{
						DataPoints: []*metricspb.NumberDataPoint{{
							TimeUnixNano: uint64(time.Now().UnixNano()),
							Value:        &metricspb.NumberDataPoint_AsDouble{AsDouble: 99},
						}},
					}},
				}},
			}},
		}},
	}
	otlpRaw, _ := proto.Marshal(otlpReq)
	rec := ts.doRaw(http.MethodPost, "/otlp/v1/metrics", otlpRaw, map[string]string{
		"Authorization": "Bearer " + key, "Content-Type": "application/x-protobuf",
	}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("OTLP with disabled module: %d %s, want 202", rec.Code, rec.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/metrics/cardinality", "", nil, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cardinality with disabled module: %d, want 403", w.Code)
	}

	// Enable metrics and send OTLP again.
	w, _ = ts.do(http.MethodPatch, "/api/v1/project-modules/metrics", `{"enabled":true}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("enable metrics: %d %s", w.Code, w.Body.String())
	}
	rec = ts.doRaw(http.MethodPost, "/otlp/v1/metrics", otlpRaw, map[string]string{
		"Authorization": "Bearer " + key, "Content-Type": "application/x-protobuf",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("OTLP enabled: %d %s", rec.Code, rec.Body.String())
	}

	// Scrape target CRUD + on-demand scrape.
	exporter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = fmt.Fprintln(w, "custom_worker_up 1")
	}))
	defer exporter.Close()
	w, tResp := ts.do(http.MethodPost, "/api/v1/metrics/targets", fmt.Sprintf(`{"name":"Local","job":"worker","url":%q}`, exporter.URL), headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create scrape target: %d %s", w.Code, w.Body.String())
	}
	targetID := tResp["id"].(string)
	w, tResp = ts.do(http.MethodPost, "/api/v1/metrics/targets/"+targetID+"/scrape", "", headers, cookies)
	if w.Code != http.StatusOK || tResp["lastStatus"] != "up" {
		t.Fatalf("scrape target: %d %s", w.Code, w.Body.String())
	}

	// Notification channel + PromQL alert rule that fires immediately (forSeconds=0) and queues notification.
	w, chResp := ts.do(http.MethodPost, "/api/v1/notification-channels", `{"name":"Ops","kind":"webhook","target":"https://example.com/hook","events":["down"],"enabled":true}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create channel: %d %s", w.Code, w.Body.String())
	}
	chID := chResp["channel"].(map[string]any)["id"].(string)
	w, ruleResp := ts.do(http.MethodPost, "/api/v1/metrics/alerts", fmt.Sprintf(`{"name":"QueueHigh","expr":"app_queue_depth > 50","forSeconds":0,"severity":"critical","channelId":%q}`, chID), headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create alert rule: %d %s", w.Code, w.Body.String())
	}
	ruleID := ruleResp["id"].(string)
	w, ruleResp = ts.do(http.MethodPost, "/api/v1/metrics/alerts/"+ruleID+"/evaluate", "", headers, cookies)
	if w.Code != http.StatusOK || ruleResp["state"] != "firing" {
		t.Fatalf("evaluate alert rule: %d %s", w.Code, w.Body.String())
	}
	var queued int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM notifications WHERE channel_id = $1`, chID).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("expected 1 queued notification for firing rule, got %d err=%v", queued, err)
	}

	// Import Prometheus rules YAML.
	importBody, _ := json.Marshal(map[string]any{
		"kind": "rules",
		"yaml": "groups:\n  - name: test\n    rules:\n      - alert: LowMem\n        expr: node_memory_MemAvailable_bytes < 100\n        for: 1m\n",
	})
	w, impResp := ts.do(http.MethodPost, "/api/v1/import/prometheus", string(importBody), headers, cookies)
	if w.Code != http.StatusOK || impResp["imported"] != float64(1) {
		t.Fatalf("import rules: %d %s", w.Code, w.Body.String())
	}

	// MCP query_metrics tool returns real series.
	mcpBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"query_metrics","arguments":{"query":"app_queue_depth"}}}`
	rec = ts.doRaw(http.MethodPost, "/api/v1/mcp", []byte(mcpBody), map[string]string{
		"X-Crowsnest-CSRF": csrf,
		"Content-Type":     "application/json",
		"Accept":           "application/json, text/event-stream",
	}, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "99") {
		t.Fatalf("MCP query_metrics: %d %s", rec.Code, rec.Body.String())
	}
}

func TestParsePromStepRejectsSubMillisecond(t *testing.T) {
	for _, raw := range []string{"0.0000000001", "0.0005", "500us", "0s", "-1s"} {
		if _, err := parsePromStep(raw); err == nil {
			t.Errorf("parsePromStep(%q) succeeded, want an error", raw)
		}
	}
	for raw, want := range map[string]time.Duration{
		"1ms":   time.Millisecond,
		"0.001": time.Millisecond,
		"60":    60 * time.Second,
		"60s":   60 * time.Second,
	} {
		got, err := parsePromStep(raw)
		if err != nil || got != want {
			t.Errorf("parsePromStep(%q) = %v err=%v, want %v", raw, got, err, want)
		}
	}
}
