package loki

import (
	"bytes"
	"compress/gzip"
	"errors"
	"testing"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protowire"
)

func encodeLabelPair(k, v string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, k)
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, v)
	return b
}

func encodeTimestamp(sec, nanos int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(sec))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(nanos))
	return b
}

func TestDecodeLokiJSONAndGzip(t *testing.T) {
	body := `{"streams":[
		{"stream":{"service_name":"api","env":"prod","host":"app-1"},"values":[
			["1700000000000000000","{\"level\":\"error\",\"msg\":\"timeout\",\"trace_id\":\"0102030405060708090a0b0c0d0e0f10\",\"span_id\":\"0102030405060708\"}",{"container":"api-1"}],
			["bad-entry"]
		]}
	]}`
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(body))
	_ = zw.Close()

	rows, rejected, err := DecodePush(&gz, "application/json", "gzip", "proj_a", "ws_a")
	if err != nil {
		t.Fatalf("decode json gzip: %v", err)
	}
	if len(rows) != 1 || rejected != 1 {
		t.Fatalf("rows=%d rejected=%d, want 1/1", len(rows), rejected)
	}
	r := rows[0]
	if r.ServiceName != "api" || r.SeverityText != "ERROR" || r.TraceID != "0102030405060708090a0b0c0d0e0f10" ||
		r.SpanID != "0102030405060708" || r.ResourceAttributes["host.name"] != "app-1" || r.LogAttributes["container"] != "api-1" {
		t.Fatalf("row = %+v", r)
	}
}

func TestDecodeLokiSnappyProtobuf(t *testing.T) {
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	entry = protowire.AppendBytes(entry, encodeTimestamp(1700000001, 500))
	entry = protowire.AppendTag(entry, 2, protowire.BytesType)
	entry = protowire.AppendString(entry, "payment failed")
	entry = protowire.AppendTag(entry, 3, protowire.BytesType)
	entry = protowire.AppendBytes(entry, encodeLabelPair("trace_id", "abcdef1234567890abcdef1234567890"))
	entry = protowire.AppendTag(entry, 3, protowire.BytesType)
	entry = protowire.AppendBytes(entry, encodeLabelPair("level", "warn"))

	var stream []byte
	stream = protowire.AppendTag(stream, 1, protowire.BytesType)
	stream = protowire.AppendString(stream, `{app="payments",host="app-3",container="pay-1"}`)
	stream = protowire.AppendTag(stream, 2, protowire.BytesType)
	stream = protowire.AppendBytes(stream, entry)

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, stream)

	compressed := snappy.Encode(nil, req)
	rows, rejected, err := DecodePush(bytes.NewReader(compressed), "application/x-protobuf", "snappy", "proj_b", "ws_b")
	if err != nil {
		t.Fatalf("decode snappy protobuf: %v", err)
	}
	if len(rows) != 1 || rejected != 0 {
		t.Fatalf("rows=%d rejected=%d", len(rows), rejected)
	}
	r := rows[0]
	if r.ServiceName != "payments" || r.SeverityText != "WARN" || r.TraceID != "abcdef1234567890abcdef1234567890" ||
		r.ResourceAttributes["host.name"] != "app-3" || r.ResourceAttributes["container.name"] != "pay-1" || r.ProjectID != "proj_b" {
		t.Fatalf("row = %+v", r)
	}

	if _, _, err := DecodePush(bytes.NewReader(bytes.Repeat([]byte("a"), MaxBodyBytes+1)), "application/json", "", "p", "w"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize err = %v, want ErrTooLarge", err)
	}
}
