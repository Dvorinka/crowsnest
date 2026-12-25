package loki

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/golang/snappy"
	"google.golang.org/protobuf/encoding/protowire"
)

func fuzzLokiGzip(t testing.TB, raw []byte) []byte {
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

func fuzzLokiLabelPair(k, v string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, k)
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, v)
	return b
}

func fuzzLokiPushProto() []byte {
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	var ts []byte
	ts = protowire.AppendTag(ts, 1, protowire.VarintType)
	ts = protowire.AppendVarint(ts, 1700000001)
	ts = protowire.AppendTag(ts, 2, protowire.VarintType)
	ts = protowire.AppendVarint(ts, 500)
	entry = protowire.AppendBytes(entry, ts)
	entry = protowire.AppendTag(entry, 2, protowire.BytesType)
	entry = protowire.AppendString(entry, "payment failed")
	entry = protowire.AppendTag(entry, 3, protowire.BytesType)
	entry = protowire.AppendBytes(entry, fuzzLokiLabelPair("trace_id", "abcdef1234567890abcdef1234567890"))
	entry = protowire.AppendTag(entry, 3, protowire.BytesType)
	entry = protowire.AppendBytes(entry, fuzzLokiLabelPair("level\u0000", "warn"))

	var stream []byte
	stream = protowire.AppendTag(stream, 1, protowire.BytesType)
	stream = protowire.AppendString(stream, `{app="payments",host="app-3",container="pay-1"}`)
	stream = protowire.AppendTag(stream, 2, protowire.BytesType)
	stream = protowire.AppendBytes(stream, entry)

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, stream)
	return req
}

func FuzzDecodePush(f *testing.F) {
	jsonBody := []byte(`{"streams":[{"stream":{"service_name":"api","env":"prod","host":"app-1"},"values":[["1700000000000000000","{\"level\":\"error\",\"msg\":\"timeout\",\"trace_id\":\"0102030405060708090a0b0c0d0e0f10\",\"span_id\":\"0102030405060708\"}",{"container":"api-1"}],["bad-entry"]]}]}`)
	protoRaw := fuzzLokiPushProto()
	snappyProto := snappy.Encode(nil, protoRaw)
	// A compressed body with a declared snappy length larger than our cap is
	// rejected before allocation.
	declaredHuge := protowire.AppendVarint(nil, uint64(MaxDecompressedBytes+1))

	type seed struct {
		body []byte
		ct   string
		enc  string
	}
	seeds := []seed{
		{jsonBody, "application/json", ""},
		{fuzzLokiGzip(f, jsonBody), "application/json", "gzip"},
		{snappyProto, "application/x-protobuf", "snappy"},
		{snappyProto, "application/x-protobuf", ""},
		{protoRaw, "application/x-protobuf", "identity"},
		{fuzzLokiGzip(f, protoRaw), "application/x-protobuf", "gzip"},
		{[]byte(`{"streams":[{"stream":{"app":"payments"},"values":[["1700000000000000000","hello ✓ 日本語"]]}]}`), "application/json; charset=utf-8", ""},
		{[]byte(`{"streams":[{"stream":{"app":"` + strings.Repeat("x", 300) + `"},"values":[]}]}`), "application/json", ""},
		{[]byte(`{"streams":[` + strings.Repeat(`{"stream":{"a":"b"},"values":[["1700000000","x"]]},`, 128) + `{}]}`), "application/json", ""},
		{[]byte(`{"streams":[{"values":[["not-a-time","ü"]]}]}`), "application/json", ""},
		{[]byte(`not json`), "application/json", ""},
		{[]byte{0x00, 0xff, 0xfe}, "application/x-protobuf", "snappy"},
		{[]byte{0xff, 0xff, 0xff}, "application/x-protobuf", "snappy"},
		{declaredHuge, "application/x-protobuf", "snappy"},
		{[]byte("garbage"), "application/x-protobuf", "gzip"},
		{[]byte{}, "", ""},
		{[]byte{0x00}, "application/x-protobuf", "identity"},
	}
	for _, s := range seeds {
		f.Add(s.body, s.ct, s.enc)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, contentEncoding string) {
		if len(body) > 1<<20 || len(contentType) > 128 || len(contentEncoding) > 64 {
			return
		}
		_, _, _ = DecodePush(bytes.NewReader(body), contentType, contentEncoding, "proj_fuzz", "ws_fuzz")
	})
}
