package telemetry

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/gzipx"
)

const (
	MaxBodyBytes         = 20 << 20
	MaxDecompressedBytes = 100 << 20
)

var ErrTooLarge = errors.New("payload exceeds OTLP body limit")

// SpanEvent is one span event stored in the nested Events column.
type SpanEvent struct {
	Name         string            `json:"name" ch:"Name"`
	TimeUnixNano uint64            `json:"timeUnixNano" ch:"TimeUnixNano"`
	Attributes   map[string]string `json:"attributes,omitempty" ch:"Attributes"`
}

// SpanLink is one span link stored in the nested Links column.
type SpanLink struct {
	TraceID    string            `json:"traceId" ch:"TraceId"`
	SpanID     string            `json:"spanId" ch:"SpanId"`
	TraceState string            `json:"traceState,omitempty" ch:"TraceState"`
	Attributes map[string]string `json:"attributes,omitempty" ch:"Attributes"`
}

// TraceRecord is one normalized OTLP span written to otel_traces.
type TraceRecord struct {
	Timestamp          time.Time         `json:"timestamp" ch:"Timestamp"`
	TraceID            string            `json:"traceId" ch:"TraceId"`
	SpanID             string            `json:"spanId" ch:"SpanId"`
	ParentSpanID       string            `json:"parentSpanId,omitempty" ch:"ParentSpanId"`
	TraceState         string            `json:"traceState,omitempty" ch:"TraceState"`
	SpanName           string            `json:"spanName" ch:"SpanName"`
	SpanKind           string            `json:"spanKind" ch:"SpanKind"`
	ServiceName        string            `json:"serviceName" ch:"ServiceName"`
	ResourceAttributes map[string]string `json:"resourceAttributes,omitempty" ch:"ResourceAttributes"`
	ScopeName          string            `json:"scopeName,omitempty" ch:"ScopeName"`
	ScopeVersion       string            `json:"scopeVersion,omitempty" ch:"ScopeVersion"`
	SpanAttributes     map[string]string `json:"spanAttributes,omitempty" ch:"SpanAttributes"`
	Duration           int64             `json:"duration" ch:"Duration"`
	StatusCode         string            `json:"statusCode,omitempty" ch:"StatusCode"`
	StatusMessage      string            `json:"statusMessage,omitempty" ch:"StatusMessage"`
	Events             []SpanEvent       `json:"events,omitempty" ch:"Events"`
	Links              []SpanLink        `json:"links,omitempty" ch:"Links"`
	ProjectID          string            `json:"projectId" ch:"ProjectId"`
	WorkspaceID        string            `json:"workspaceId,omitempty" ch:"WorkspaceId"`
	EntityIDs          []string          `json:"entityIds,omitempty" ch:"EntityIds"`
	EffectiveKind      string            `json:"effectiveKind" ch:"EffectiveKind"`
	DependencyType     string            `json:"dependencyType,omitempty" ch:"DependencyType"`
	DependencySystem   string            `json:"dependencySystem,omitempty" ch:"DependencySystem"`
	DependencyTarget   string            `json:"dependencyTarget,omitempty" ch:"DependencyTarget"`
	DependencyEntityID string            `json:"dependencyEntityId,omitempty" ch:"DependencyEntityId"`
	IngestDedupeToken  string            `json:"ingestDedupeToken,omitempty" ch:"IngestDedupeToken"`
}

// LogRecord is one normalized OTLP log entry written to otel_logs.
type LogRecord struct {
	Timestamp          time.Time         `json:"timestamp" ch:"Timestamp"`
	TraceID            string            `json:"traceId,omitempty" ch:"TraceId"`
	SpanID             string            `json:"spanId,omitempty" ch:"SpanId"`
	TraceFlags         uint32            `json:"traceFlags,omitempty" ch:"TraceFlags"`
	SeverityText       string            `json:"severityText,omitempty" ch:"SeverityText"`
	SeverityNumber     int32             `json:"severityNumber,omitempty" ch:"SeverityNumber"`
	ServiceName        string            `json:"serviceName" ch:"ServiceName"`
	Body               string            `json:"body" ch:"Body"`
	ResourceSchemaURL  string            `json:"resourceSchemaUrl,omitempty" ch:"ResourceSchemaUrl"`
	ResourceAttributes map[string]string `json:"resourceAttributes,omitempty" ch:"ResourceAttributes"`
	ScopeSchemaURL     string            `json:"scopeSchemaUrl,omitempty" ch:"ScopeSchemaUrl"`
	ScopeName          string            `json:"scopeName,omitempty" ch:"ScopeName"`
	ScopeVersion       string            `json:"scopeVersion,omitempty" ch:"ScopeVersion"`
	ScopeAttributes    map[string]string `json:"scopeAttributes,omitempty" ch:"ScopeAttributes"`
	LogAttributes      map[string]string `json:"logAttributes,omitempty" ch:"LogAttributes"`
	ProjectID          string            `json:"projectId" ch:"ProjectId"`
	WorkspaceID        string            `json:"workspaceId,omitempty" ch:"WorkspaceId"`
	EntityIDs          []string          `json:"entityIds,omitempty" ch:"EntityIds"`
	IngestDedupeToken  string            `json:"ingestDedupeToken,omitempty" ch:"IngestDedupeToken"`
}

// SpanEnvelope and LogEnvelope are the durable spool frames for telemetry.
type SpanEnvelope struct {
	ProjectID   string        `json:"projectId"`
	WorkspaceID string        `json:"workspaceId"`
	Source      string        `json:"source"`
	Spans       []TraceRecord `json:"spans"`
}

type LogEnvelope struct {
	ProjectID   string      `json:"projectId"`
	WorkspaceID string      `json:"workspaceId"`
	Source      string      `json:"source"`
	Logs        []LogRecord `json:"logs"`
}

func readOTLPBody(body io.Reader, encoding string) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(body, MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBodyBytes {
		return nil, ErrTooLarge
	}
	if strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
		gz, err := gzipx.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid gzip payload: %w", err)
		}
		defer func() { _ = gz.Close() }()
		out, err := gz.ReadAll(MaxDecompressedBytes)
		if err != nil {
			if errors.Is(err, gzipx.ErrTooLarge) {
				return nil, ErrTooLarge
			}
			return nil, fmt.Errorf("read gzip payload: %w", err)
		}
		return out, nil
	}
	return raw, nil
}

func isJSON(contentType string, raw []byte) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "application/json") || (ct == "" && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{')
}

// DecodeOTLPTraces decodes OTLP/HTTP trace protobuf or JSON (optionally gzip)
// and returns normalized spans plus the count of rejected spans.
func DecodeOTLPTraces(body io.Reader, contentType, contentEncoding, projectID, workspaceID string) ([]TraceRecord, int, error) {
	raw, err := readOTLPBody(body, contentEncoding)
	if err != nil {
		return nil, 0, err
	}
	var req collectortracepb.ExportTraceServiceRequest
	if isJSON(contentType, raw) {
		raw = normalizeOTLPJSONIDs(raw)
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &req); err != nil {
			return nil, 0, fmt.Errorf("decode OTLP traces JSON: %w", err)
		}
	} else if err := proto.Unmarshal(raw, &req); err != nil {
		return nil, 0, fmt.Errorf("decode OTLP traces protobuf: %w", err)
	}
	var out []TraceRecord
	rejected := 0
	for _, rs := range req.ResourceSpans {
		if rs == nil || rs.Resource == nil {
			if rs != nil {
				for _, ss := range rs.ScopeSpans {
					if ss != nil {
						rejected += len(ss.Spans)
					}
				}
			}
			continue
		}
		resAttrs := attrsToStringMap(rs.Resource.Attributes)
		service := strings.TrimSpace(resAttrs["service.name"])
		for _, ss := range rs.ScopeSpans {
			if ss == nil || ss.Scope == nil {
				if ss != nil {
					rejected += len(ss.Spans)
				}
				continue
			}
			for _, sp := range ss.Spans {
				if sp == nil {
					rejected++
					continue
				}
				rec, ok := convertSpan(sp, resAttrs, service, ss.Scope, projectID, workspaceID)
				if !ok {
					rejected++
					continue
				}
				out = append(out, rec)
			}
		}
	}
	return out, rejected, nil
}

func convertSpan(sp *tracepb.Span, resAttrs map[string]string, service string, scope *commonpb.InstrumentationScope, projectID, workspaceID string) (TraceRecord, bool) {
	if len(sp.TraceId) != 16 || len(sp.SpanId) != 8 || sp.Name == "" {
		return TraceRecord{}, false
	}
	attrs := attrsToStringMap(sp.Attributes)
	ts := time.Unix(0, int64(sp.StartTimeUnixNano)).UTC()
	if sp.StartTimeUnixNano == 0 {
		ts = time.Now().UTC()
	}
	parent := ""
	if len(sp.ParentSpanId) == 8 {
		parent = hex.EncodeToString(sp.ParentSpanId)
	}
	written := spanKindString(sp.Kind)
	rec := TraceRecord{
		Timestamp:          ts,
		TraceID:            hex.EncodeToString(sp.TraceId),
		SpanID:             hex.EncodeToString(sp.SpanId),
		ParentSpanID:       parent,
		TraceState:         sp.TraceState,
		SpanName:           truncate(sp.Name, 500),
		SpanKind:           written,
		ServiceName:        truncate(service, 200),
		ResourceAttributes: resAttrs,
		ScopeName:          truncate(scope.GetName(), 200),
		ScopeVersion:       truncate(scope.GetVersion(), 100),
		SpanAttributes:     attrs,
		Duration:           int64(sp.EndTimeUnixNano - sp.StartTimeUnixNano),
		StatusCode:         statusCodeString(sp.Status.GetCode()),
		StatusMessage:      truncate(sp.Status.GetMessage(), 1000),
		ProjectID:          projectID,
		WorkspaceID:        workspaceID,
	}
	if rec.Duration < 0 {
		rec.Duration = 0
	}
	rec.EffectiveKind = EffectiveKind(written, attrs, parent == "")
	for _, ev := range sp.Events {
		if ev == nil {
			continue
		}
		rec.Events = append(rec.Events, SpanEvent{Name: ev.Name, TimeUnixNano: ev.TimeUnixNano, Attributes: attrsToStringMap(ev.Attributes)})
	}
	for _, lk := range sp.Links {
		if lk == nil {
			continue
		}
		link := SpanLink{TraceState: lk.TraceState, Attributes: attrsToStringMap(lk.Attributes)}
		if len(lk.TraceId) == 16 {
			link.TraceID = hex.EncodeToString(lk.TraceId)
		}
		if len(lk.SpanId) == 8 {
			link.SpanID = hex.EncodeToString(lk.SpanId)
		}
		rec.Links = append(rec.Links, link)
	}
	return rec, true
}

// DecodeOTLPLogs decodes OTLP/HTTP log protobuf or JSON (optionally gzip).
func DecodeOTLPLogs(body io.Reader, contentType, contentEncoding, projectID, workspaceID string) ([]LogRecord, int, error) {
	raw, err := readOTLPBody(body, contentEncoding)
	if err != nil {
		return nil, 0, err
	}
	var req collectorlogspb.ExportLogsServiceRequest
	if isJSON(contentType, raw) {
		raw = normalizeOTLPJSONIDs(raw)
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &req); err != nil {
			return nil, 0, fmt.Errorf("decode OTLP logs JSON: %w", err)
		}
	} else if err := proto.Unmarshal(raw, &req); err != nil {
		return nil, 0, fmt.Errorf("decode OTLP logs protobuf: %w", err)
	}
	var out []LogRecord
	rejected := 0
	for _, rl := range req.ResourceLogs {
		if rl == nil || rl.Resource == nil {
			if rl != nil {
				for _, sl := range rl.ScopeLogs {
					if sl != nil {
						rejected += len(sl.LogRecords)
					}
				}
			}
			continue
		}
		resAttrs := attrsToStringMap(rl.Resource.Attributes)
		service := strings.TrimSpace(resAttrs["service.name"])
		for _, sl := range rl.ScopeLogs {
			if sl == nil || sl.Scope == nil {
				if sl != nil {
					rejected += len(sl.LogRecords)
				}
				continue
			}
			for _, lr := range sl.LogRecords {
				if lr == nil {
					rejected++
					continue
				}
				ts := lr.TimeUnixNano
				if ts == 0 {
					ts = lr.ObservedTimeUnixNano
				}
				if ts == 0 {
					ts = uint64(time.Now().UnixNano())
				}
				rec := LogRecord{
					Timestamp:          time.Unix(0, int64(ts)).UTC(),
					TraceID:            hexID(lr.TraceId),
					SpanID:             hexID(lr.SpanId),
					TraceFlags:         lr.Flags,
					SeverityText:       truncate(lr.SeverityText, 64),
					SeverityNumber:     int32(lr.SeverityNumber),
					ServiceName:        truncate(service, 200),
					Body:               anyValueString(lr.Body),
					ResourceSchemaURL:  truncate(rl.SchemaUrl, 500),
					ResourceAttributes: resAttrs,
					ScopeSchemaURL:     truncate(sl.SchemaUrl, 500),
					ScopeName:          truncate(sl.Scope.GetName(), 200),
					ScopeVersion:       truncate(sl.Scope.GetVersion(), 100),
					ScopeAttributes:    attrsToStringMap(sl.Scope.Attributes),
					LogAttributes:      attrsToStringMap(lr.Attributes),
					ProjectID:          projectID,
					WorkspaceID:        workspaceID,
				}
				out = append(out, rec)
			}
		}
	}
	return out, rejected, nil
}

func hexID(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return hex.EncodeToString(b)
}

func spanKindString(k tracepb.Span_SpanKind) string {
	switch k {
	case tracepb.Span_SPAN_KIND_SERVER:
		return "server"
	case tracepb.Span_SPAN_KIND_CLIENT:
		return "client"
	case tracepb.Span_SPAN_KIND_PRODUCER:
		return "producer"
	case tracepb.Span_SPAN_KIND_CONSUMER:
		return "consumer"
	case tracepb.Span_SPAN_KIND_INTERNAL:
		return "internal"
	default:
		return "unspecified"
	}
}

func statusCodeString(c tracepb.Status_StatusCode) string {
	switch c {
	case tracepb.Status_STATUS_CODE_OK:
		return "ok"
	case tracepb.Status_STATUS_CODE_ERROR:
		return "error"
	default:
		return "unset"
	}
}

// EffectiveKind preserves the written span kind and derives a role only when
// OTLP left the kind unspecified.
func EffectiveKind(written string, attrs map[string]string, root bool) string {
	if written != "" && written != "unspecified" {
		return written
	}
	if _, ok := attrs["messaging.system"]; ok {
		op := strings.ToLower(attrs["messaging.operation"])
		if strings.Contains(op, "receive") || strings.Contains(op, "process") || strings.Contains(op, "consume") {
			return "consumer"
		}
		return "producer"
	}
	if _, ok := attrs["db.system"]; ok {
		return "client"
	}
	if _, ok := attrs["rpc.system"]; ok {
		return "client"
	}
	if _, ok := attrs["gen_ai.system"]; ok {
		return "client"
	}
	if _, ok := attrs["gen_ai.provider.name"]; ok {
		return "client"
	}
	if _, ok := attrs["http.route"]; ok {
		return "server"
	}
	if _, ok := attrs["http.request.method"]; ok {
		if root {
			return "server"
		}
		return "client"
	}
	if _, ok := attrs["url.full"]; ok {
		return "client"
	}
	if root {
		return "server"
	}
	return "internal"
}

// attributesToStringMap converts OTel KeyValues to stable string maps.
func attrsToStringMap(attrs []*commonpb.KeyValue) map[string]string {
	out := map[string]string{}
	for _, kv := range attrs {
		if kv == nil || kv.Key == "" {
			continue
		}
		out[kv.Key] = anyValueString(kv.Value)
	}
	return out
}

func anyValueString(v *commonpb.AnyValue) string {
	if v == nil {
		return ""
	}
	switch val := v.Value.(type) {
	case *commonpb.AnyValue_StringValue:
		return val.StringValue
	case *commonpb.AnyValue_BoolValue:
		if val.BoolValue {
			return "true"
		}
		return "false"
	case *commonpb.AnyValue_IntValue:
		return fmt.Sprintf("%d", val.IntValue)
	case *commonpb.AnyValue_DoubleValue:
		if math.IsNaN(val.DoubleValue) || math.IsInf(val.DoubleValue, 0) {
			return fmt.Sprintf("%v", val.DoubleValue)
		}
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.6f", val.DoubleValue), "0"), ".")
	case *commonpb.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(val.BytesValue)
	case *commonpb.AnyValue_ArrayValue:
		if val.ArrayValue == nil {
			return ""
		}
		parts := make([]string, 0, len(val.ArrayValue.Values))
		for _, item := range val.ArrayValue.Values {
			parts = append(parts, anyValueString(item))
		}
		return strings.Join(parts, ",")
	case *commonpb.AnyValue_KvlistValue:
		if val.KvlistValue == nil {
			return ""
		}
		m := attrsToStringMap(val.KvlistValue.Values)
		raw, _ := json.Marshal(m)
		return string(raw)
	default:
		return ""
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// GenAIEvents extracts custom events from gen_ai.* span attributes. Each
// span with GenAI usage attributes becomes one app event named
// "gen_ai.turn" with token and model properties.
func GenAIEvents(spans []TraceRecord) []events.Event {
	out := []events.Event{}
	for _, sp := range spans {
		props := map[string]any{}
		for k, v := range sp.SpanAttributes {
			if strings.HasPrefix(k, "gen_ai.") {
				props[k] = v
			}
		}
		if len(props) == 0 {
			continue
		}
		hasUsage := false
		for k := range props {
			if strings.Contains(k, "token") || strings.Contains(k, "usage") {
				hasUsage = true
				break
			}
		}
		if !hasUsage {
			continue
		}
		name := "gen_ai.turn"
		if model, ok := props["gen_ai.request.model"].(string); ok && model != "" {
			props["model"] = model
		}
		if provider, ok := props["gen_ai.provider.name"].(string); ok && provider != "" {
			props["provider"] = provider
		} else if sys, ok := props["gen_ai.system"].(string); ok && sys != "" {
			props["provider"] = sys
		}
		distinct := sp.SpanAttributes["gen_ai.conversation.id"]
		if distinct == "" {
			distinct = sp.TraceID
		}
		out = append(out, events.Event{
			Name: name, Time: sp.Timestamp, DistinctID: distinct, Props: props,
			DedupeID: sp.TraceID + ":" + sp.SpanID,
		})
	}
	return out
}

// normalizeOTLPJSONIDs converts OTLP JSON hex trace/span IDs to the base64
// form protojson expects for protobuf bytes fields. Invalid or already
// encoded values are left untouched so protojson can report them.
func normalizeOTLPJSONIDs(raw []byte) []byte {
	if !json.Valid(raw) {
		return raw
	}
	var out []byte
	last := 0
	for i := 0; i < len(raw); {
		if raw[i] != '"' {
			i++
			continue
		}
		keyStart := i + 1
		j := keyStart
		for j < len(raw) && raw[j] != '"' {
			if raw[j] == '\\' && j+1 < len(raw) {
				j += 2
				continue
			}
			j++
		}
		if j >= len(raw) {
			break
		}
		key := raw[keyStart:j]
		keyEnd := j + 1
		i = keyEnd
		if !isOTLPIDKey(key) {
			continue
		}
		k := keyEnd
		for k < len(raw) && isJSONSpace(raw[k]) {
			k++
		}
		if k >= len(raw) || raw[k] != ':' {
			continue
		}
		k++
		for k < len(raw) && isJSONSpace(raw[k]) {
			k++
		}
		if k >= len(raw) || raw[k] != '"' {
			continue
		}
		valStart := k + 1
		valEnd := valStart
		for valEnd < len(raw) && raw[valEnd] != '"' {
			if raw[valEnd] == '\\' {
				break
			}
			valEnd++
		}
		if valEnd >= len(raw) || raw[valEnd] != '"' {
			continue
		}
		hexLen := valEnd - valStart
		if hexLen != 16 && hexLen != 32 {
			continue
		}
		decoded := make([]byte, hexLen/2)
		ok := true
		for n := 0; n < hexLen; n++ {
			v, valid := hexNibble(raw[valStart+n])
			if !valid {
				ok = false
				break
			}
			if n%2 == 0 {
				decoded[n/2] = v << 4
			} else {
				decoded[n/2] |= v
			}
		}
		if !ok {
			continue
		}
		out = append(out, raw[last:valStart]...)
		out = append(out, base64.StdEncoding.EncodeToString(decoded)...)
		last = valEnd
		i = valEnd + 1
	}
	if last == 0 {
		return raw
	}
	out = append(out, raw[last:]...)
	return out
}

func isOTLPIDKey(key []byte) bool {
	return bytes.Equal(key, []byte("traceId")) || bytes.Equal(key, []byte("spanId")) || bytes.Equal(key, []byte("parentSpanId"))
}

func isJSONSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
