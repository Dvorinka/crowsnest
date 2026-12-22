package metrics

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/golang/snappy"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/prompb"
	writev2 "github.com/prometheus/prometheus/prompb/io/prometheus/write/v2"
)

// DecodeRemoteWrite decodes Prometheus Remote Write 1.0 or 2.0 snappy-compressed
// protobuf bodies with strict compressed and decompressed size limits.
func DecodeRemoteWrite(body io.Reader, contentType, versionHeader string) ([]Sample, []MetricMetadata, bool, error) {
	compressed, err := io.ReadAll(io.LimitReader(body, MaxBodyBytes+1))
	if err != nil {
		return nil, nil, false, err
	}
	if len(compressed) > MaxBodyBytes {
		return nil, nil, false, ErrTooLarge
	}
	decodedLen, err := snappy.DecodedLen(compressed)
	if err != nil {
		return nil, nil, false, fmt.Errorf("invalid snappy payload: %w", err)
	}
	if decodedLen < 0 || decodedLen > MaxDecompressedBytes {
		return nil, nil, false, ErrTooLarge
	}
	raw, err := snappy.Decode(make([]byte, 0, decodedLen), compressed)
	if err != nil {
		return nil, nil, false, fmt.Errorf("decode snappy payload: %w", err)
	}
	isV2 := strings.Contains(strings.ToLower(contentType), "io.prometheus.write.v2.request") || strings.HasPrefix(strings.TrimSpace(versionHeader), "2.")
	if isV2 {
		samples, metas, err := decodeWriteV2(raw)
		return samples, metas, true, err
	}
	samples, metas, err := decodeWriteV1(raw)
	return samples, metas, false, err
}

func decodeWriteV1(raw []byte) ([]Sample, []MetricMetadata, error) {
	var req prompb.WriteRequest
	if err := req.Unmarshal(raw); err != nil {
		return nil, nil, fmt.Errorf("decode remote write v1 protobuf: %w", err)
	}
	samples := make([]Sample, 0, len(req.Timeseries))
	for _, ts := range req.Timeseries {
		lbls := make([]Label, 0, len(ts.Labels))
		for _, l := range ts.Labels {
			lbls = append(lbls, Label{Name: l.Name, Value: l.Value})
		}
		for _, s := range ts.Samples {
			samples = append(samples, Sample{
				Labels:      lbls,
				TimestampMS: s.Timestamp,
				Value:       s.Value,
			})
		}
	}
	metas := make([]MetricMetadata, 0, len(req.Metadata))
	for _, m := range req.Metadata {
		metas = append(metas, MetricMetadata{
			MetricFamilyName: m.MetricFamilyName,
			Type:             strings.ToLower(m.Type.String()),
			Help:             m.Help,
			Unit:             m.Unit,
		})
	}
	return samples, metas, nil
}

func decodeWriteV2(raw []byte) ([]Sample, []MetricMetadata, error) {
	var req writev2.Request
	if err := req.Unmarshal(raw); err != nil {
		return nil, nil, fmt.Errorf("decode remote write v2 protobuf: %w", err)
	}
	symbols := req.Symbols
	lookup := func(idx uint32) (string, error) {
		if int(idx) >= len(symbols) {
			return "", errors.New("remote write v2 symbol index out of bounds")
		}
		return symbols[idx], nil
	}
	samples := make([]Sample, 0, len(req.Timeseries))
	metas := []MetricMetadata{}
	seenMeta := map[string]struct{}{}
	for _, ts := range req.Timeseries {
		if len(ts.LabelsRefs)%2 != 0 {
			return nil, nil, errors.New("remote write v2 labels_refs length must be even")
		}
		lbls := make([]Label, 0, len(ts.LabelsRefs)/2)
		metricName := ""
		for i := 0; i < len(ts.LabelsRefs); i += 2 {
			k, err := lookup(ts.LabelsRefs[i])
			if err != nil {
				return nil, nil, err
			}
			v, err := lookup(ts.LabelsRefs[i+1])
			if err != nil {
				return nil, nil, err
			}
			if k == model.MetricNameLabel {
				metricName = v
			}
			lbls = append(lbls, Label{Name: k, Value: v})
		}
		for _, s := range ts.Samples {
			samples = append(samples, Sample{
				Labels:      lbls,
				TimestampMS: s.Timestamp,
				Value:       s.Value,
			})
		}
		if metricName != "" && (ts.Metadata.HelpRef != 0 || ts.Metadata.UnitRef != 0 || ts.Metadata.Type != writev2.Metadata_METRIC_TYPE_UNSPECIFIED) {
			if _, ok := seenMeta[metricName]; !ok {
				help, err := lookup(ts.Metadata.HelpRef)
				if err != nil {
					return nil, nil, err
				}
				unit, err := lookup(ts.Metadata.UnitRef)
				if err != nil {
					return nil, nil, err
				}
				seenMeta[metricName] = struct{}{}
				metas = append(metas, MetricMetadata{
					MetricFamilyName: metricName,
					Type:             metaTypeV2String(ts.Metadata.Type),
					Help:             help,
					Unit:             unit,
				})
			}
		}
	}
	return samples, metas, nil
}

func metaTypeV2String(t writev2.Metadata_MetricType) string {
	switch t {
	case writev2.Metadata_METRIC_TYPE_COUNTER:
		return "counter"
	case writev2.Metadata_METRIC_TYPE_GAUGE:
		return "gauge"
	case writev2.Metadata_METRIC_TYPE_HISTOGRAM:
		return "histogram"
	case writev2.Metadata_METRIC_TYPE_GAUGEHISTOGRAM:
		return "gaugehistogram"
	case writev2.Metadata_METRIC_TYPE_SUMMARY:
		return "summary"
	case writev2.Metadata_METRIC_TYPE_INFO:
		return "info"
	case writev2.Metadata_METRIC_TYPE_STATESET:
		return "stateset"
	default:
		return "unknown"
	}
}
