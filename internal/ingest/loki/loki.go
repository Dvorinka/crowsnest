// Package loki decodes Loki HTTP push payloads (JSON and Snappy-compressed
// protobuf) into normalized crowsnest telemetry LogRecord entries.
package loki

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/Dvorinka/crowsnest/internal/gzipx"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

const (
	MaxBodyBytes         = 20 << 20
	MaxDecompressedBytes = 100 << 20
)

var ErrTooLarge = errors.New("loki payload exceeds body limit")

type jsonPushRequest struct {
	Streams []jsonStream `json:"streams"`
}

type jsonStream struct {
	Stream map[string]string `json:"stream"`
	Values []json.RawMessage `json:"values"`
}

// DecodePush decodes a /loki/api/v1/push body (JSON with optional gzip, or
// Snappy-compressed logproto.PushRequest protobuf).
func DecodePush(body io.Reader, contentType, contentEncoding, projectID, workspaceID string) ([]telemetry.LogRecord, int, error) {
	raw, err := io.ReadAll(io.LimitReader(body, MaxBodyBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(raw) > MaxBodyBytes {
		return nil, 0, ErrTooLarge
	}
	ct := strings.ToLower(strings.TrimSpace(contentType))
	enc := strings.ToLower(strings.TrimSpace(contentEncoding))
	if enc == "gzip" {
		gz, err := gzipx.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, 0, fmt.Errorf("invalid gzip loki payload: %w", err)
		}
		defer func() { _ = gz.Close() }()
		raw, err = gz.ReadAll(MaxDecompressedBytes)
		if err != nil {
			if errors.Is(err, gzipx.ErrTooLarge) {
				return nil, 0, ErrTooLarge
			}
			return nil, 0, fmt.Errorf("read gzip loki payload: %w", err)
		}
	}
	if strings.Contains(ct, "application/json") || (ct == "" && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{') {
		return decodeJSON(raw, projectID, workspaceID)
	}
	// Loki protobuf push payloads use raw Snappy block compression by default.
	if enc != "identity" && (enc == "snappy" || enc == "" || strings.Contains(ct, "protobuf")) {
		decLen, err := snappy.DecodedLen(raw)
		if err == nil {
			if decLen > MaxDecompressedBytes {
				return nil, 0, ErrTooLarge
			}
			decoded, err := snappy.Decode(nil, raw)
			if err == nil {
				raw = decoded
			} else if enc == "snappy" {
				return nil, 0, fmt.Errorf("invalid snappy loki payload: %w", err)
			}
		} else if enc == "snappy" {
			return nil, 0, fmt.Errorf("invalid snappy loki length: %w", err)
		}
	}
	return decodeProtobuf(raw, projectID, workspaceID)
}

func decodeJSON(raw []byte, projectID, workspaceID string) ([]telemetry.LogRecord, int, error) {
	var req jsonPushRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, 0, fmt.Errorf("decode loki JSON: %w", err)
	}
	var out []telemetry.LogRecord
	rejected := 0
	for _, stream := range req.Streams {
		for _, item := range stream.Values {
			var tuple []json.RawMessage
			if err := json.Unmarshal(item, &tuple); err != nil || len(tuple) < 2 {
				rejected++
				continue
			}
			var tsStr, line string
			if err := json.Unmarshal(tuple[0], &tsStr); err != nil {
				rejected++
				continue
			}
			if err := json.Unmarshal(tuple[1], &line); err != nil {
				rejected++
				continue
			}
			var meta map[string]string
			if len(tuple) >= 3 {
				_ = json.Unmarshal(tuple[2], &meta)
			}
			ts, err := parseNanoTime(tsStr)
			if err != nil {
				ts = time.Now().UTC()
			}
			out = append(out, buildRecord(ts, line, stream.Stream, meta, projectID, workspaceID))
		}
	}
	return out, rejected, nil
}

// decodeProtobuf decodes Loki logproto.PushRequest using protowire:
//
//	PushRequest { repeated StreamAdapter streams = 1; }
//	StreamAdapter { string labels = 1; repeated EntryAdapter entries = 2; }
//	EntryAdapter { google.protobuf.Timestamp timestamp = 1; string line = 2; repeated LabelPairAdapter structured_metadata = 3; }
//	LabelPairAdapter { string name = 1; string value = 2; }
func decodeProtobuf(raw []byte, projectID, workspaceID string) ([]telemetry.LogRecord, int, error) {
	var out []telemetry.LogRecord
	rejected := 0
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return nil, 0, fmt.Errorf("decode loki protobuf tag: %w", protowire.ParseError(n))
		}
		raw = raw[n:]
		if num == 1 && typ == protowire.BytesType {
			msg, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return nil, 0, fmt.Errorf("decode loki stream: %w", protowire.ParseError(m))
			}
			raw = raw[m:]
			recs, rej, err := decodeStream(msg, projectID, workspaceID)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, recs...)
			rejected += rej
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, raw)
		if m < 0 {
			return nil, 0, fmt.Errorf("skip loki field: %w", protowire.ParseError(m))
		}
		raw = raw[m:]
	}
	return out, rejected, nil
}

func decodeStream(raw []byte, projectID, workspaceID string) ([]telemetry.LogRecord, int, error) {
	labels := map[string]string{}
	type entry struct {
		ts   time.Time
		line string
		meta map[string]string
	}
	var entries []entry
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return nil, 0, protowire.ParseError(n)
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return nil, 0, protowire.ParseError(m)
			}
			raw = raw[m:]
			labels = parseLabelSet(s)
		case num == 2 && typ == protowire.BytesType:
			msg, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return nil, 0, protowire.ParseError(m)
			}
			raw = raw[m:]
			ts, line, meta, err := decodeEntry(msg)
			if err != nil {
				return nil, 0, err
			}
			entries = append(entries, entry{ts: ts, line: line, meta: meta})
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return nil, 0, protowire.ParseError(m)
			}
			raw = raw[m:]
		}
	}
	out := make([]telemetry.LogRecord, 0, len(entries))
	for _, e := range entries {
		ts := e.ts
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		out = append(out, buildRecord(ts, e.line, labels, e.meta, projectID, workspaceID))
	}
	return out, 0, nil
}

func decodeEntry(raw []byte) (time.Time, string, map[string]string, error) {
	var ts time.Time
	var line string
	var meta map[string]string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return ts, "", nil, protowire.ParseError(n)
		}
		raw = raw[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			msg, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return ts, "", nil, protowire.ParseError(m)
			}
			raw = raw[m:]
			ts = decodeTimestamp(msg)
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				return ts, "", nil, protowire.ParseError(m)
			}
			raw = raw[m:]
			line = s
		case num == 3 && typ == protowire.BytesType:
			msg, m := protowire.ConsumeBytes(raw)
			if m < 0 {
				return ts, "", nil, protowire.ParseError(m)
			}
			raw = raw[m:]
			k, v := decodeLabelPair(msg)
			if k != "" {
				if meta == nil {
					meta = map[string]string{}
				}
				meta[k] = v
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				return ts, "", nil, protowire.ParseError(m)
			}
			raw = raw[m:]
		}
	}
	return ts, line, meta, nil
}

func decodeTimestamp(raw []byte) time.Time {
	var sec, nanos int64
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			sec = int64(v)
		} else if num == 2 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			nanos = int64(v)
		} else {
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
		}
	}
	if sec == 0 && nanos == 0 {
		return time.Time{}
	}
	return time.Unix(sec, nanos).UTC()
}

func decodeLabelPair(raw []byte) (string, string) {
	var k, v string
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			break
		}
		raw = raw[n:]
		if num == 1 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			k = s
		} else if num == 2 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
			v = s
		} else {
			m := protowire.ConsumeFieldValue(num, typ, raw)
			if m < 0 {
				break
			}
			raw = raw[m:]
		}
	}
	return k, v
}

// parseLabelSet parses PromQL/Loki selector syntax `{app="api",env="prod"}`.
func parseLabelSet(s string) map[string]string {
	out := map[string]string{}
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == ',' || s[i] == '\t') {
			i++
		}
		keyStart := i
		for i < len(s) && s[i] != '=' && s[i] != ',' {
			i++
		}
		key := strings.TrimSpace(s[keyStart:i])
		if i >= len(s) || s[i] != '=' {
			break
		}
		i++ // '='
		if i >= len(s) {
			break
		}
		var val string
		if s[i] == '"' {
			i++
			var buf strings.Builder
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) {
					i++
					buf.WriteByte(s[i])
					i++
					continue
				}
				buf.WriteByte(s[i])
				i++
			}
			if i < len(s) && s[i] == '"' {
				i++
			}
			val = buf.String()
		} else {
			valStart := i
			for i < len(s) && s[i] != ',' {
				i++
			}
			val = strings.TrimSpace(s[valStart:i])
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func parseNanoTime(raw string) (time.Time, error) {
	ns, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || ns <= 0 {
		return time.Time{}, errors.New("invalid timestamp")
	}
	return time.Unix(0, ns).UTC(), nil
}

func buildRecord(ts time.Time, line string, labels, meta map[string]string, projectID, workspaceID string) telemetry.LogRecord {
	resAttrs := map[string]string{"crowsnest.source": "loki"}
	for k, v := range labels {
		resAttrs[k] = v
	}
	service := firstNonEmpty(labels["service_name"], labels["service"], labels["app"], labels["job"], meta["service.name"], "loki")
	if host := firstNonEmpty(labels["host"], labels["host.name"], labels["instance"], labels["node"]); host != "" && resAttrs["host.name"] == "" {
		resAttrs["host.name"] = host
	}
	if container := firstNonEmpty(labels["container"], labels["container_name"], labels["container.name"]); container != "" && resAttrs["container.name"] == "" {
		resAttrs["container.name"] = container
	}
	if env := firstNonEmpty(labels["env"], labels["environment"], labels["deployment.environment"]); env != "" && resAttrs["deployment.environment"] == "" {
		resAttrs["deployment.environment"] = env
	}
	resAttrs["service.name"] = service

	logAttrs := map[string]string{"crowsnest.source": "loki"}
	for k, v := range meta {
		logAttrs[k] = v
	}
	traceID := firstNonEmpty(meta["trace_id"], meta["traceID"], meta["traceId"], labels["trace_id"], labels["traceID"], labels["traceId"])
	spanID := firstNonEmpty(meta["span_id"], meta["spanID"], meta["spanId"], labels["span_id"], labels["spanID"], labels["spanId"])
	level := firstNonEmpty(meta["level"], meta["severity"], labels["level"], labels["severity"])

	// Lift correlation and level fields from structured JSON log lines when absent.
	trimmed := strings.TrimSpace(line)
	if len(trimmed) > 1 && trimmed[0] == '{' {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			if traceID == "" {
				traceID = firstString(obj, "trace_id", "traceID", "traceId")
			}
			if spanID == "" {
				spanID = firstString(obj, "span_id", "spanID", "spanId")
			}
			if level == "" {
				level = firstString(obj, "level", "severity")
			}
		}
	}
	sevText, sevNum := mapLevel(level)
	return telemetry.LogRecord{
		Timestamp:          ts,
		TraceID:            traceID,
		SpanID:             spanID,
		SeverityText:       sevText,
		SeverityNumber:     sevNum,
		ServiceName:        service,
		Body:               line,
		ResourceAttributes: resAttrs,
		ScopeName:          "loki",
		LogAttributes:      logAttrs,
		ProjectID:          projectID,
		WorkspaceID:        workspaceID,
	}
}

func mapLevel(lvl string) (string, int32) {
	switch strings.ToLower(strings.TrimSpace(lvl)) {
	case "fatal", "critical", "crit", "panic":
		return "FATAL", 21
	case "error", "err":
		return "ERROR", 17
	case "warn", "warning":
		return "WARN", 13
	case "debug":
		return "DEBUG", 5
	case "trace":
		return "TRACE", 1
	default:
		return "INFO", 9
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
