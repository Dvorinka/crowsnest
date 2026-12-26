package metrics

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
	writev2 "github.com/prometheus/prometheus/prompb/io/prometheus/write/v2"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"
)

func fuzzMetricsGzip(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func FuzzDecodeOTLP(f *testing.F) {
	sum := 12.5
	req := &colmetricspb.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricspb.ResourceMetrics{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "checkout"}}},
				{Key: "host.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "app-1"}}},
			}},
			ScopeMetrics: []*metricspb.ScopeMetrics{{
				Metrics: []*metricspb.Metric{
					{
						Name: "http.requests",
						Data: &metricspb.Metric_Sum{Sum: &metricspb.Sum{
							IsMonotonic:            true,
							AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
							DataPoints: []*metricspb.NumberDataPoint{{
								TimeUnixNano: 1700000000000000000,
								Value:        &metricspb.NumberDataPoint_AsInt{AsInt: 5},
							}},
						}},
					},
					{
						Name: "http.latency_ms",
						Data: &metricspb.Metric_Histogram{Histogram: &metricspb.Histogram{
							AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
							DataPoints: []*metricspb.HistogramDataPoint{{
								TimeUnixNano:   1700000000000000000,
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
	rawProto, err := proto.Marshal(req)
	if err != nil {
		f.Fatal(err)
	}
	jsonBody := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeMetrics":[{"metrics":[{"name":"http.requests","sum":{"isMonotonic":true,"aggregationTemporality":"AGGREGATION_TEMPORALITY_CUMULATIVE","dataPoints":[{"timeUnixNano":"1700000000000000000","asInt":"5"}]}}]}]}]}`)
	jsonGzip := fuzzMetricsGzip(f, jsonBody)
	protoGzip := fuzzMetricsGzip(f, rawProto)

	type seed struct {
		body []byte
		ct   string
		enc  string
	}
	seeds := []seed{
		{rawProto, "application/x-protobuf", ""},
		{protoGzip, "application/x-protobuf", "gzip"},
		{jsonBody, "application/json", ""},
		{jsonGzip, "application/json", "gzip"},
		{jsonBody, "", ""},
		{[]byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"ünï✓"}}]}}]}`), "application/json; charset=utf-8", ""},
		{[]byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"` + strings.Repeat("m", 300) + `"}]}]}]}`), "application/json", ""},
		{[]byte(`{"resourceMetrics":[]}`), "application/json", ""},
		{[]byte(`{bad`), "application/json", ""},
		{[]byte("not protobuf"), "application/x-protobuf", ""},
		{[]byte{0x00, 0xff, 0xfe}, "application/x-protobuf", ""},
		{[]byte("not gzip"), "application/x-protobuf", "gzip"},
		{[]byte{}, "", ""},
		{bytes.Repeat([]byte("a"), 1<<20+1), "application/json", ""},
	}
	for _, s := range seeds {
		f.Add(s.body, s.ct, s.enc)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, contentEncoding string) {
		if len(body) > 1<<19 || len(contentType) > 128 || len(contentEncoding) > 32 {
			return
		}
		_, _, _, _ = DecodeOTLP(bytes.NewReader(body), contentType, contentEncoding, "proj_fuzz", NewDeltaConverter())
	})
}

func FuzzDecodeRemoteWrite(f *testing.F) {
	v1 := &prompb.WriteRequest{
		Timeseries: []prompb.TimeSeries{{
			Labels:  []prompb.Label{{Name: "__name__", Value: "node_load1"}, {Name: "instance", Value: "app-1"}},
			Samples: []prompb.Sample{{Value: 1.5, Timestamp: 1700000000000}},
		}},
		Metadata: []prompb.MetricMetadata{{Type: prompb.MetricMetadata_GAUGE, MetricFamilyName: "node_load1", Help: "1m load"}},
	}
	rawV1, err := v1.Marshal()
	if err != nil {
		f.Fatal(err)
	}
	v2 := &writev2.Request{
		Symbols: []string{"", "__name__", "req_total", "service", "api", "Total requests"},
		Timeseries: []writev2.TimeSeries{{
			LabelsRefs: []uint32{1, 2, 3, 4},
			Samples:    []writev2.Sample{{Value: 42, Timestamp: 1700000001000}},
			Metadata:   writev2.Metadata{Type: writev2.Metadata_METRIC_TYPE_COUNTER, HelpRef: 5},
		}},
	}
	rawV2, err := v2.Marshal()
	if err != nil {
		f.Fatal(err)
	}
	badV2 := &writev2.Request{Symbols: []string{""}, Timeseries: []writev2.TimeSeries{{LabelsRefs: []uint32{1, 99}}}}
	rawBadV2, err := badV2.Marshal()
	if err != nil {
		f.Fatal(err)
	}

	type seed struct {
		body []byte
		ct   string
		ver  string
	}
	seeds := []seed{
		{snappy.Encode(nil, rawV1), "application/x-protobuf", "0.1.0"},
		{snappy.Encode(nil, rawV1), "", ""},
		{snappy.Encode(nil, rawV2), "application/x-protobuf;proto=io.prometheus.write.v2.Request", "2.0.0"},
		{snappy.Encode(nil, rawBadV2), "application/x-protobuf;proto=io.prometheus.write.v2.Request", "2.0.0"},
		{snappy.Encode(nil, []byte("ünï✓ not protobuf")), "application/x-protobuf", ""},
		{rawV1, "application/x-protobuf", ""},
		{[]byte("not snappy"), "application/x-protobuf", ""},
		{snappy.Encode(nil, nil), "application/x-protobuf", ""},
		{[]byte{}, "application/x-protobuf", ""},
		{[]byte{0xff, 0xff, 0xff}, "application/x-protobuf", "2.0.0"},
		{snappy.Encode(nil, rawV1), "application/json", strings.Repeat("2.", 100)},
	}
	for _, s := range seeds {
		f.Add(s.body, s.ct, s.ver)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, versionHeader string) {
		if len(body) > 1<<19 || len(contentType) > 128 || len(versionHeader) > 64 {
			return
		}
		_, _, _, _ = DecodeRemoteWrite(bytes.NewReader(body), contentType, versionHeader)
	})
}

func FuzzParseAlertmanagerYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte(`
route:
  receiver: ops
  routes:
    - receiver: legacy
      match:
        severity: critical
receivers:
  - name: ops
    webhook_configs:
      - url: https://hooks.example.com/secret
  - name: legacy
    pagerduty_configs:
      - routing_key: hidden
`),
		[]byte(`
receivers:
  - name: all
    slack_configs:
      - api_url: https://hooks.slack.com/x
        channel: "#ops"
    discord_configs:
      - webhook_url: https://discord.example/x
    telegram_configs:
      - bot_token: tok
        chat_id: -100
    email_configs:
      - to: ops@example.test
`),
		[]byte("receivers:\n  - name: \"ünï✓\"\n    webhook_configs:\n      - url: \"https://hooks.example.test/ünï\"\nroute:\n  receiver: \"ünï✓\"\n"),
		[]byte("receivers:\n  - name: x\n    webhook_configs:\n      - url: " + strings.Repeat("h", 1000) + "\n"),
		[]byte("not: [valid"),
		[]byte("- a\n- b"),
		[]byte("receivers: []"),
		[]byte("null"),
		[]byte(""),
		[]byte{0x00, 0xff, 0xfe},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<16 {
			return
		}
		_, _, _, _ = ParseAlertmanagerYAML(raw)
	})
}

func FuzzParsePrometheusRulesYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte(`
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
`),
		[]byte("groups:\n  - name: ünï\n    rules:\n      - alert: \"✓\"\n        expr: up == 0\n        for: 30s\n        labels:\n          severity: warning\n"),
		[]byte("groups:\n  - name: bad\n    rules:\n      - alert: X\n        expr: rate(\n"),
		[]byte("not: [valid"),
		[]byte("groups: []"),
		[]byte("null"),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<16 {
			return
		}
		_, _, _ = ParsePrometheusRulesYAML(raw)
	})
}

func FuzzParsePrometheusScrapeYAML(f *testing.F) {
	seeds := [][]byte{
		[]byte(`
global:
  scrape_interval: 15s
scrape_configs:
  - job_name: node
    static_configs:
      - targets: ['127.0.0.1:9100']
        labels:
          env: prod
`),
		[]byte(`
global:
  scrape_interval: 30s
  scrape_timeout: 5s
scrape_configs:
  - job_name: api
    metrics_path: /metrics
    scheme: https
    static_configs:
      - targets: ['[::1]:9100', 'node-1:9100']
        labels:
          env: ünï✓
`),
		[]byte("scrape_configs:\n  - job_name: x\n    static_configs:\n      - targets:\n          - " + strings.Repeat("h", 500) + "\n"),
		[]byte("not: [valid"),
		[]byte("scrape_configs: []"),
		[]byte("null"),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<16 {
			return
		}
		_, _, _ = ParsePrometheusScrapeYAML(raw)
	})
}

func FuzzParseExpr(f *testing.F) {
	seeds := []string{
		"up",
		"http_requests_total",
		`rate(node_cpu_seconds_total{mode="idle"}[5m])`,
		`sum by (instance) (rate(http_requests_total{job="api"}[5m])) / ignoring(instance) group_left count(node_cpu_seconds_total)`,
		`histogram_quantile(0.95, sum(rate(http_request_duration_seconds_bucket[5m])) by (le))`,
		`up == 0 and on(instance) node_load1 > 4`,
		`{__name__=~"http_.+", env!=""}`,
		`label_replace(up, "x", "$1", "instance", "(.*)")`,
		"rate(",
		"up +",
		`{job="ünï✓"}`,
		"\x00",
		"",
		strings.Repeat("(", 500) + "up" + strings.Repeat(")", 500),
		strings.Repeat("a", 4096),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, expr string) {
		if len(expr) > 1<<14 {
			return
		}
		_, _ = ParseExpr(expr)
	})
}
