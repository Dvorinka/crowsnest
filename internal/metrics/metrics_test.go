package metrics

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
	writev2 "github.com/prometheus/prometheus/prompb/io/prometheus/write/v2"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func openTestStore(t *testing.T, maxSeries int) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(Config{Dir: dir, MaxSeriesPerMetric: maxSeries})
	if err != nil {
		t.Fatalf("open metrics store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dir
}

func TestTSDBIsolationCardinalityAndPersistence(t *testing.T) {
	st, dir := openTestStore(t, 100)
	ctx := t.Context()
	now := time.Now().Truncate(time.Second)

	_, err := st.WriteSamples(ctx, "proj_a", []Sample{
		{
			Labels:      []Label{{Name: "__name__", Value: "http_requests_total"}, {Name: "job", Value: "api"}, {Name: ProjectLabel, Value: "proj_b"}},
			TimestampMS: now.Add(-10 * time.Second).UnixMilli(),
			Value:       10,
		},
		{
			Labels:      []Label{{Name: "__name__", Value: "http_requests_total"}, {Name: "job", Value: "api"}},
			TimestampMS: now.UnixMilli(),
			Value:       25,
		},
	}, []MetricMetadata{{MetricFamilyName: "http_requests_total", Type: "counter", Help: "Requests"}})
	if err != nil {
		t.Fatalf("write proj_a: %v", err)
	}
	_, err = st.WriteSamples(ctx, "proj_b", []Sample{
		{
			Labels:      []Label{{Name: "__name__", Value: "secret_metric"}, {Name: "job", Value: "vault"}},
			TimestampMS: now.UnixMilli(),
			Value:       99,
		},
	}, nil)
	if err != nil {
		t.Fatalf("write proj_b: %v", err)
	}

	// Project A cannot see Project B even with explicit ProjectLabel matcher.
	res, err := st.InstantQueryPayload(ctx, "proj_a", `{__crowsnest_project__="proj_b"}`, now)
	if err != nil {
		t.Fatalf("query explicit tenant label: %v", err)
	}
	if got := res.Result.([]map[string]any); len(got) != 0 {
		t.Fatalf("expected 0 leaked series, got %#v", got)
	}

	namesA, err := st.LabelNames(ctx, "proj_a", nil, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range namesA {
		if n == ProjectLabel {
			t.Fatalf("internal ProjectLabel leaked in LabelNames: %v", namesA)
		}
	}
	valsA, err := st.LabelValues(ctx, "proj_a", "__name__", nil, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(valsA) != 1 || valsA[0] != "http_requests_total" {
		t.Fatalf("proj_a metric names = %v, want [http_requests_total]", valsA)
	}
	valsLeak, err := st.LabelValues(ctx, "proj_a", ProjectLabel, nil, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil || len(valsLeak) != 0 {
		t.Fatalf("proj_a ProjectLabel values = %v, err = %v", valsLeak, err)
	}

	card, err := st.Cardinality(ctx, "proj_a", 5)
	if err != nil {
		t.Fatal(err)
	}
	if card.ActiveSeries != 1 || card.UniqueMetrics != 1 {
		t.Fatalf("cardinality = %+v, want 1 series / 1 metric", card)
	}

	// Snapshot succeeds into a sibling directory.
	snapDir := filepath.Join(t.TempDir(), "snap")
	if err := st.Snapshot(snapDir); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	entries, err := os.ReadDir(snapDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("snapshot dir empty: entries=%v err=%v", entries, err)
	}

	// Close and reopen preserves WAL samples.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(Config{Dir: dir, MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	gotA, err := st2.InstantQueryPayload(ctx, "proj_a", `http_requests_total`, now)
	if err != nil {
		t.Fatal(err)
	}
	items := gotA.Result.([]map[string]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 persisted series after reopen, got %#v", items)
	}
	metricMap := items[0]["metric"].(map[string]string)
	if _, leaked := metricMap[ProjectLabel]; leaked {
		t.Fatalf("ProjectLabel leaked in query metric map: %#v", metricMap)
	}
}

func TestSeriesCapDropsExcessAndCounts(t *testing.T) {
	st, _ := openTestStore(t, 2)
	now := time.Now().UnixMilli()
	res, err := st.WriteSamples(t.Context(), "proj_a", []Sample{
		{Labels: []Label{{Name: "__name__", Value: "cpu"}, {Name: "id", Value: "1"}}, TimestampMS: now, Value: 1},
		{Labels: []Label{{Name: "__name__", Value: "cpu"}, {Name: "id", Value: "2"}}, TimestampMS: now, Value: 2},
		{Labels: []Label{{Name: "__name__", Value: "cpu"}, {Name: "id", Value: "3"}}, TimestampMS: now, Value: 3},
		{Labels: []Label{{Name: "__name__", Value: "cpu"}, {Name: "id", Value: "1"}}, TimestampMS: now + 1000, Value: 4},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Accepted != 3 || res.DroppedSeries != 1 {
		t.Fatalf("write result = %+v, want accepted=3 dropped=1", res)
	}
	if st.Stats().DroppedSeries != 1 {
		t.Fatalf("dropped total = %d, want 1", st.Stats().DroppedSeries)
	}
}

func TestDecodeRemoteWriteV1AndV2(t *testing.T) {
	v1 := &prompb.WriteRequest{
		Timeseries: []prompb.TimeSeries{{
			Labels:  []prompb.Label{{Name: "__name__", Value: "node_load1"}, {Name: "instance", Value: "app-1"}},
			Samples: []prompb.Sample{{Value: 1.5, Timestamp: 1700000000000}},
		}},
		Metadata: []prompb.MetricMetadata{{
			Type: prompb.MetricMetadata_GAUGE, MetricFamilyName: "node_load1", Help: "1m load",
		}},
	}
	rawV1, _ := v1.Marshal()
	samples, metas, isV2, err := DecodeRemoteWrite(bytes.NewReader(snappy.Encode(nil, rawV1)), "application/x-protobuf", "0.1.0")
	if err != nil || isV2 || len(samples) != 1 || len(metas) != 1 {
		t.Fatalf("v1 decode: samples=%d metas=%d isV2=%v err=%v", len(samples), len(metas), isV2, err)
	}

	v2 := &writev2.Request{
		Symbols: []string{"", "__name__", "req_total", "service", "api", "Total requests"},
		Timeseries: []writev2.TimeSeries{{
			LabelsRefs: []uint32{1, 2, 3, 4},
			Samples:    []writev2.Sample{{Value: 42, Timestamp: 1700000001000}},
			Metadata:   writev2.Metadata{Type: writev2.Metadata_METRIC_TYPE_COUNTER, HelpRef: 5},
		}},
	}
	rawV2, _ := v2.Marshal()
	samples2, metas2, isV2, err := DecodeRemoteWrite(bytes.NewReader(snappy.Encode(nil, rawV2)), "application/x-protobuf;proto=io.prometheus.write.v2.Request", "2.0.0")
	if err != nil || !isV2 || len(samples2) != 1 || len(metas2) != 1 || metas2[0].Help != "Total requests" {
		t.Fatalf("v2 decode: samples=%v metas=%v isV2=%v err=%v", samples2, metas2, isV2, err)
	}

	// Out-of-bounds symbol index fails cleanly.
	badV2 := &writev2.Request{
		Symbols:    []string{""},
		Timeseries: []writev2.TimeSeries{{LabelsRefs: []uint32{1, 99}}},
	}
	rawBad, _ := badV2.Marshal()
	if _, _, _, err := DecodeRemoteWrite(bytes.NewReader(snappy.Encode(nil, rawBad)), "application/x-protobuf;proto=io.prometheus.write.v2.Request", "2.0.0"); err == nil {
		t.Fatal("expected bounds error on invalid v2 symbol index")
	}
}

func TestDecodeOTLPDeltaToCumulativeAndJSON(t *testing.T) {
	sum := 12.5
	req := &colmetricspb.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricspb.ResourceMetrics{{
			Resource: &resourcepb.Resource{
				Attributes: []*commonpb.KeyValue{
					{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "checkout"}}},
					{Key: "host.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "app-1"}}},
				},
			},
			ScopeMetrics: []*metricspb.ScopeMetrics{{
				Metrics: []*metricspb.Metric{
					{
						Name: "http.requests",
						Data: &metricspb.Metric_Sum{Sum: &metricspb.Sum{
							IsMonotonic:            true,
							AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
							DataPoints: []*metricspb.NumberDataPoint{{
								TimeUnixNano: uint64(time.Unix(1700000000, 0).UnixNano()),
								Value:        &metricspb.NumberDataPoint_AsInt{AsInt: 5},
							}},
						}},
					},
					{
						Name: "http.latency_ms",
						Data: &metricspb.Metric_Histogram{Histogram: &metricspb.Histogram{
							AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
							DataPoints: []*metricspb.HistogramDataPoint{{
								TimeUnixNano:   uint64(time.Unix(1700000000, 0).UnixNano()),
								Count:          2,
								Sum:            &sum,
								ExplicitBounds: []float64{10, 50},
								BucketCounts:   []uint64{1, 1, 0},
							}},
						}},
					},
				},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	delta := NewDeltaConverter()
	samples1, _, hints, err := DecodeOTLP(bytes.NewReader(raw), "application/x-protobuf", "", "proj_a", delta)
	if err != nil || len(hints) != 1 || hints[0].Service != "checkout" {
		t.Fatalf("otlp decode 1: hints=%+v err=%v", hints, err)
	}
	// Second delta batch (gzipped JSON) should accumulate sum to 10 and histogram count to 4.
	jsonRaw, _ := protojson.Marshal(req)
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, _ = gz.Write(jsonRaw)
	_ = gz.Close()
	samples2, _, _, err := DecodeOTLP(&gzBuf, "application/json", "gzip", "proj_a", delta)
	if err != nil {
		t.Fatalf("otlp decode 2: %v", err)
	}
	if len(samples1) != 6 || len(samples2) != 6 {
		t.Fatalf("sample counts: first=%d second=%d, want 6 each", len(samples1), len(samples2))
	}
	if samples2[0].Value != 10 {
		t.Fatalf("delta sum cumulative = %v, want 10", samples2[0].Value)
	}
	// Last sample is _count.
	if samples2[len(samples2)-1].Value != 4 {
		t.Fatalf("delta histogram cumulative count = %v, want 4", samples2[len(samples2)-1].Value)
	}
}

func TestScraperSafenetRelabelAndFileSD(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = fmt.Fprintln(w, `# HELP demo_temp Demo temperature`)
		_, _ = fmt.Fprintln(w, `# TYPE demo_temp gauge`)
		_, _ = fmt.Fprintln(w, `demo_temp{env="prod",dropme="yes"} 21.5`)
	}))
	defer srv.Close()

	// safenet blocks loopback when AllowPrivate=false.
	blocked := ScrapeOnce(t.Context(), safenet.HTTPClient(false, 2*time.Second), ScrapeSpec{
		Job: "demo", URL: srv.URL, BearerToken: "secret-tok",
	})
	if blocked.Up {
		t.Fatal("expected safenet to block loopback scrape when AllowPrivate=false")
	}

	ok := ScrapeOnce(t.Context(), safenet.HTTPClient(true, 2*time.Second), ScrapeSpec{
		Job: "demo", URL: srv.URL, BearerToken: "secret-tok",
		Relabel: []RelabelRule{
			{Action: "replace", SourceLabels: []string{"env"}, TargetLabel: "tier"},
			{Action: "labeldrop", Regex: "dropme"},
		},
	})
	if !ok.Up || len(ok.Samples) < 3 {
		t.Fatalf("expected successful scrape, got %+v", ok)
	}
	foundTier := false
	for _, l := range ok.Samples[0].Labels {
		if l.Name == "dropme" {
			t.Fatalf("labeldrop failed: %+v", ok.Samples[0].Labels)
		}
		if l.Name == "tier" && l.Value == "prod" {
			foundTier = true
		}
	}
	if !foundTier {
		t.Fatalf("replace relabel failed: %+v", ok.Samples[0].Labels)
	}

	sdFile := filepath.Join(t.TempDir(), "targets.json")
	_ = os.WriteFile(sdFile, []byte(`[{"targets":["127.0.0.1:9100"],"labels":{"env":"prod"}}]`), 0o600)
	groups, err := ResolveFileSD(sdFile)
	if err != nil || len(groups) != 1 || groups[0].Targets[0] != "127.0.0.1:9100" {
		t.Fatalf("ResolveFileSD: groups=%+v err=%v", groups, err)
	}
}

func TestPrometheusAndAlertmanagerYAMLImport(t *testing.T) {
	rulesYAML := []byte(`
groups:
  - name: core
    rules:
      - alert: HighLoad
        expr: node_load1 > 4
        for: 2m
        labels:
          severity: critical
        annotations:
          summary: Load high
      - record: job:cpu:avg
        expr: avg(rate(node_cpu_seconds_total[5m]))
`)
	rules, warns, err := ParsePrometheusRulesYAML(rulesYAML)
	if err != nil || len(rules) != 1 || rules[0].ForSeconds != 120 || len(warns) != 1 {
		t.Fatalf("rules parse: rules=%+v warns=%v err=%v", rules, warns, err)
	}

	scrapeYAML := []byte(`
global:
  scrape_interval: 15s
scrape_configs:
  - job_name: node
    static_configs:
      - targets: ['127.0.0.1:9100']
        labels:
          env: prod
`)
	targets, _, err := ParsePrometheusScrapeYAML(scrapeYAML)
	if err != nil || len(targets) != 1 || targets[0].URL != "http://127.0.0.1:9100/metrics" || targets[0].IntervalSeconds != 15 {
		t.Fatalf("scrape parse: targets=%+v err=%v", targets, err)
	}

	amYAML := []byte(`
route:
  receiver: ops
receivers:
  - name: ops
    webhook_configs:
      - url: https://hooks.example.com/secret
  - name: legacy
    pagerduty_configs:
      - routing_key: hidden
`)
	recs, routes, amWarns, err := ParseAlertmanagerYAML(amYAML)
	if err != nil || len(recs) != 1 || len(routes) != 1 || len(amWarns) < 1 {
		t.Fatalf("alertmanager parse: recs=%+v routes=%+v warns=%v err=%v", recs, routes, amWarns, err)
	}
}

func TestRemoteStoreMode(t *testing.T) {
	var wrote bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/write":
			wrote = true
			w.WriteHeader(http.StatusNoContent)
		case "/api/v1/query":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"__name__":"up"},"value":[1700000000,"1"]}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st, err := Open(Config{
		RemoteWriteURL:   srv.URL + "/api/v1/write",
		RemoteQueryURL:   srv.URL,
		RemoteHTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.WriteSamples(t.Context(), "proj_a", []Sample{
		{Labels: []Label{{Name: "__name__", Value: "up"}}, TimestampMS: 1700000000000, Value: 1},
	}, nil); err != nil || !wrote {
		t.Fatalf("remote write failed: wrote=%v err=%v", wrote, err)
	}
	res, err := st.InstantQueryPayload(t.Context(), "proj_a", "up", time.Unix(1700000000, 0))
	if err != nil || res.ResultType != "vector" {
		t.Fatalf("remote query failed: res=%+v err=%v", res, err)
	}
}

func BenchmarkWriteAndQuery(b *testing.B) {
	dir := b.TempDir()
	st, err := Open(Config{Dir: dir, MaxSeriesPerMetric: 50_000})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	const seriesCount = 200
	baseTS := time.Now().Add(-time.Duration(b.N+10) * time.Second).UnixMilli()
	batch := make([]Sample, seriesCount)
	for i := 0; i < seriesCount; i++ {
		batch[i] = Sample{
			Labels: []Label{
				{Name: "__name__", Value: "bench_gauge"},
				{Name: "instance", Value: fmt.Sprintf("host-%03d", i)},
			},
			Value: float64(i),
		}
	}
	b.ResetTimer()
	for iter := 0; iter < b.N; iter++ {
		ts := baseTS + int64(iter)*1000
		for i := range batch {
			batch[i].TimestampMS = ts
			batch[i].Value = float64(iter + i)
		}
		if _, err := st.WriteSamples(ctx, "proj_bench", batch, nil); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	samplesPerSec := float64(b.N*seriesCount) / b.Elapsed().Seconds()
	b.ReportMetric(samplesPerSec, "samples/s")
	b.ReportMetric(float64(st.Stats().ActiveSeries), "series")
}

func TestResolveDockerSD(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"Names": []string{"/api"},
				"Image": "ghcr.io/example/api:1",
				"State": "running",
				"Labels": map[string]string{
					"prometheus.io/scrape": "true",
					"prometheus.io/port":   "9100",
					"prometheus.io/path":   "/custom/metrics",
				},
				"NetworkSettings": map[string]any{"Networks": map[string]any{"bridge": map[string]any{"IPAddress": "172.17.0.5"}}},
			},
			{
				"Names":  []string{"/ignored"},
				"Image":  "nginx",
				"State":  "running",
				"Labels": map[string]string{"prometheus.io/scrape": "false"},
			},
		})
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	groups, err := ResolveDockerSD(t.Context(), sockPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Targets[0] != "172.17.0.5:9100" || groups[0].Labels["__metrics_path__"] != "/custom/metrics" || groups[0].Labels["container_name"] != "api" {
		t.Fatalf("unexpected docker SD groups: %+v", groups)
	}
}
