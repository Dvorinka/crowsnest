package metrics

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/Dvorinka/crowsnest/internal/gzipx"
)

var nonPromChar = regexp.MustCompile(`[^a-zA-Z0-9_:]`)

// EntityHint captures resource identity observed on incoming OTLP metrics.
type EntityHint struct {
	Service     string
	Host        string
	Environment string
}

// DeltaConverter converts OTLP delta temporality sums and histograms into
// monotonic cumulative values per project and series key.
type DeltaConverter struct {
	mu         sync.Mutex
	sums       map[string]float64
	histCounts map[string]uint64
	histSums   map[string]float64
	histBucket map[string][]uint64
}

func NewDeltaConverter() *DeltaConverter {
	return &DeltaConverter{
		sums:       map[string]float64{},
		histCounts: map[string]uint64{},
		histSums:   map[string]float64{},
		histBucket: map[string][]uint64{},
	}
}

func (d *DeltaConverter) addSum(key string, delta float64) float64 {
	if d == nil {
		return delta
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.sums) > 250_000 {
		d.sums = map[string]float64{}
	}
	next := d.sums[key] + delta
	d.sums[key] = next
	return next
}

func (d *DeltaConverter) addHistogram(key string, count uint64, sum float64, buckets []uint64) (uint64, float64, []uint64) {
	if d == nil {
		return count, sum, buckets
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.histCounts) > 100_000 {
		d.histCounts = map[string]uint64{}
		d.histSums = map[string]float64{}
		d.histBucket = map[string][]uint64{}
	}
	nextCount := d.histCounts[key] + count
	nextSum := d.histSums[key] + sum
	d.histCounts[key] = nextCount
	d.histSums[key] = nextSum
	prev := d.histBucket[key]
	if len(prev) != len(buckets) {
		prev = make([]uint64, len(buckets))
	}
	out := make([]uint64, len(buckets))
	for i := range buckets {
		out[i] = prev[i] + buckets[i]
	}
	d.histBucket[key] = out
	return nextCount, nextSum, out
}

func sanitizePromName(raw string) string {
	s := nonPromChar.ReplaceAllString(strings.TrimSpace(raw), "_")
	if s == "" {
		return "metric"
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "_" + s
	}
	return s
}

func attrsToLabels(attrs []*commonpb.KeyValue) map[string]string {
	out := make(map[string]string, len(attrs))
	for _, kv := range attrs {
		if kv == nil || kv.Key == "" || kv.Value == nil {
			continue
		}
		v := anyValueString(kv.Value)
		if v == "" {
			continue
		}
		out[sanitizePromName(kv.Key)] = v
	}
	return out
}

func anyValueString(v *commonpb.AnyValue) string {
	switch x := v.Value.(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *commonpb.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'f', -1, 64)
	case *commonpb.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	default:
		return ""
	}
}

func numberValue(dp *metricspb.NumberDataPoint) float64 {
	switch v := dp.Value.(type) {
	case *metricspb.NumberDataPoint_AsDouble:
		return v.AsDouble
	case *metricspb.NumberDataPoint_AsInt:
		return float64(v.AsInt)
	default:
		return 0
	}
}

func seriesKey(projectID, name string, lbls []Label) string {
	sorted := make([]string, 0, len(lbls)+2)
	sorted = append(sorted, projectID, name)
	for _, l := range lbls {
		sorted = append(sorted, l.Name+"="+l.Value)
	}
	sort.Strings(sorted[2:])
	return strings.Join(sorted, "\x00")
}

func mergeLabels(metricName string, resLabels, pointLabels map[string]string) []Label {
	merged := make(map[string]string, len(resLabels)+len(pointLabels)+1)
	for k, v := range resLabels {
		if k != ProjectLabel {
			merged[k] = v
		}
	}
	for k, v := range pointLabels {
		if k != ProjectLabel {
			merged[k] = v
		}
	}
	merged["__name__"] = metricName
	out := make([]Label, 0, len(merged))
	for k, v := range merged {
		out = append(out, Label{Name: k, Value: v})
	}
	return out
}

// DecodeOTLP decodes OTLP/HTTP ExportMetricsServiceRequest in protobuf or JSON
// (optionally gzip-encoded) into Prometheus samples, metadata, and entity hints.
func DecodeOTLP(body io.Reader, contentType, contentEncoding, projectID string, delta *DeltaConverter) ([]Sample, []MetricMetadata, []EntityHint, error) {
	raw, err := io.ReadAll(io.LimitReader(body, MaxBodyBytes+1))
	if err != nil {
		return nil, nil, nil, err
	}
	if len(raw) > MaxBodyBytes {
		return nil, nil, nil, ErrTooLarge
	}
	if strings.EqualFold(strings.TrimSpace(contentEncoding), "gzip") {
		gz, err := gzipx.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("invalid gzip payload: %w", err)
		}
		defer func() { _ = gz.Close() }()
		uncompressed, err := gz.ReadAll(MaxDecompressedBytes)
		if err != nil {
			if errors.Is(err, gzipx.ErrTooLarge) {
				return nil, nil, nil, ErrTooLarge
			}
			return nil, nil, nil, fmt.Errorf("read gzip payload: %w", err)
		}
		raw = uncompressed
	}
	var req colmetricspb.ExportMetricsServiceRequest
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "application/json") || (ct == "" && len(raw) > 0 && raw[0] == '{') {
		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(raw, &req); err != nil {
			return nil, nil, nil, fmt.Errorf("decode OTLP metrics JSON: %w", err)
		}
	} else {
		if err := proto.Unmarshal(raw, &req); err != nil {
			return nil, nil, nil, fmt.Errorf("decode OTLP metrics protobuf: %w", err)
		}
	}

	var samples []Sample
	var metas []MetricMetadata
	var hints []EntityHint
	seenMeta := map[string]struct{}{}
	for _, rm := range req.ResourceMetrics {
		if rm == nil {
			continue
		}
		var resAttrs []*commonpb.KeyValue
		if rm.Resource != nil {
			resAttrs = rm.Resource.Attributes
		}
		resMap := attrsToLabels(resAttrs)
		hint := EntityHint{}
		for _, kv := range resAttrs {
			if kv == nil || kv.Value == nil {
				continue
			}
			switch kv.Key {
			case "service.name":
				hint.Service = anyValueString(kv.Value)
			case "host.name":
				hint.Host = anyValueString(kv.Value)
			case "deployment.environment", "deployment.environment.name":
				hint.Environment = anyValueString(kv.Value)
			}
		}
		if hint.Service != "" || hint.Host != "" {
			hints = append(hints, hint)
		}
		// Copy useful resource labels to job/instance when absent.
		if resMap["job"] == "" && hint.Service != "" {
			resMap["job"] = hint.Service
		}
		if resMap["instance"] == "" && hint.Host != "" {
			resMap["instance"] = hint.Host
		}
		for _, sm := range rm.ScopeMetrics {
			if sm == nil {
				continue
			}
			for _, m := range sm.Metrics {
				if m == nil || m.Name == "" {
					continue
				}
				baseName := sanitizePromName(m.Name)
				addMeta := func(name, typ string) {
					if _, ok := seenMeta[name]; ok {
						return
					}
					seenMeta[name] = struct{}{}
					metas = append(metas, MetricMetadata{
						MetricFamilyName: name,
						Type:             typ,
						Help:             m.Description,
						Unit:             m.Unit,
					})
				}
				switch data := m.Data.(type) {
				case *metricspb.Metric_Gauge:
					if data.Gauge == nil {
						continue
					}
					addMeta(baseName, "gauge")
					for _, dp := range data.Gauge.DataPoints {
						if dp == nil {
							continue
						}
						samples = append(samples, Sample{
							Labels:      mergeLabels(baseName, resMap, attrsToLabels(dp.Attributes)),
							TimestampMS: int64(dp.TimeUnixNano / 1e6),
							Value:       numberValue(dp),
						})
					}
				case *metricspb.Metric_Sum:
					if data.Sum == nil {
						continue
					}
					typ := "gauge"
					if data.Sum.IsMonotonic {
						typ = "counter"
					}
					addMeta(baseName, typ)
					isDelta := data.Sum.AggregationTemporality == metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA
					for _, dp := range data.Sum.DataPoints {
						if dp == nil {
							continue
						}
						lbls := mergeLabels(baseName, resMap, attrsToLabels(dp.Attributes))
						val := numberValue(dp)
						if isDelta {
							val = delta.addSum(seriesKey(projectID, baseName, lbls), val)
						}
						samples = append(samples, Sample{
							Labels:      lbls,
							TimestampMS: int64(dp.TimeUnixNano / 1e6),
							Value:       val,
						})
					}
				case *metricspb.Metric_Histogram:
					if data.Histogram == nil {
						continue
					}
					addMeta(baseName, "histogram")
					isDelta := data.Histogram.AggregationTemporality == metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA
					for _, dp := range data.Histogram.DataPoints {
						if dp == nil {
							continue
						}
						ptMap := attrsToLabels(dp.Attributes)
						tsMS := int64(dp.TimeUnixNano / 1e6)
						cnt := dp.Count
						sum := 0.0
						if dp.Sum != nil {
							sum = *dp.Sum
						}
						buckets := dp.BucketCounts
						if isDelta {
							key := seriesKey(projectID, baseName, mergeLabels(baseName, resMap, ptMap))
							cnt, sum, buckets = delta.addHistogram(key, cnt, sum, buckets)
						}
						var cum uint64
						for i, bound := range dp.ExplicitBounds {
							if i < len(buckets) {
								cum += buckets[i]
							}
							bMap := make(map[string]string, len(ptMap)+1)
							for k, v := range ptMap {
								bMap[k] = v
							}
							bMap["le"] = strconv.FormatFloat(bound, 'f', -1, 64)
							samples = append(samples, Sample{
								Labels:      mergeLabels(baseName+"_bucket", resMap, bMap),
								TimestampMS: tsMS,
								Value:       float64(cum),
							})
						}
						if len(buckets) > len(dp.ExplicitBounds) {
							cum += buckets[len(buckets)-1]
						}
						infMap := make(map[string]string, len(ptMap)+1)
						for k, v := range ptMap {
							infMap[k] = v
						}
						infMap["le"] = "+Inf"
						samples = append(samples,
							Sample{Labels: mergeLabels(baseName+"_bucket", resMap, infMap), TimestampMS: tsMS, Value: float64(cum)},
						)
						if !math.IsNaN(sum) && !math.IsInf(sum, 0) {
							samples = append(samples, Sample{Labels: mergeLabels(baseName+"_sum", resMap, ptMap), TimestampMS: tsMS, Value: sum})
						}
						samples = append(samples,
							Sample{Labels: mergeLabels(baseName+"_count", resMap, ptMap), TimestampMS: tsMS, Value: float64(cnt)},
						)
					}
				}
			}
		}
	}
	return samples, metas, hints, nil
}
