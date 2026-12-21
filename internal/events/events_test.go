package events

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// The shape T3 Code's AnalyticsService posts to `${T3CODE_TELEMETRY_HOST}/batch/`.
const t3Batch = `{
  "api_key": "cn_test_key",
  "batch": [
    {"uuid": "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e01", "event": "turn completed", "distinct_id": "install-hash",
     "properties": {"provider": "anthropic", "model": "claude-opus-5-5", "inputTokens": 18234, "outputTokens": 912,
                    "outcome": "completed", "durationMs": 48211, "$process_person_profile": false},
     "timestamp": "2026-12-20T11:59:58.120Z"},
    {"uuid": "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e02", "event": "turn completed", "distinct_id": "install-hash",
     "properties": {"provider": "openai", "model": "gpt-5.5", "inputTokens": 4021, "outputTokens": 388}, "timestamp": "2026-12-20T11:59:59Z"}
  ]
}`

func TestPostHogBatchFromT3Code(t *testing.T) {
	res, err := PostHog([]byte(t3Batch), now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Key != "cn_test_key" || len(res.Events) != 2 || res.Dropped != 0 {
		t.Fatalf("key %q events %d dropped %d", res.Key, len(res.Events), res.Dropped)
	}
	e := res.Events[0]
	if e.Name != "turn completed" || e.DistinctID != "install-hash" || e.DedupeID != "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e01" {
		t.Fatalf("event %+v", e)
	}
	if e.Props["provider"] != "anthropic" || e.Props["inputTokens"] != float64(18234) {
		t.Fatalf("props %+v", e.Props)
	}
	if !e.Time.Equal(time.Date(2026, 12, 20, 11, 59, 58, 120e6, time.UTC)) {
		t.Fatalf("time %v", e.Time)
	}
}

func TestPostHogJSArrayWithTokenInProperties(t *testing.T) {
	raw := `[{"event":"$pageview","properties":{"token":"cn_browser","distinct_id":"d-1","$current_url":"https://shop.example/cart"}}]`
	res, err := PostHog([]byte(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Key != "cn_browser" || res.Events[0].DistinctID != "d-1" {
		t.Fatalf("res %+v", res)
	}
	if _, leaked := res.Events[0].Props["token"]; leaked {
		t.Fatal("the write key must not be stored with the event")
	}
	if !res.Events[0].Time.Equal(now) {
		t.Fatal("an event without a timestamp takes the receive time")
	}
}

func TestPostHogSingleCapture(t *testing.T) {
	res, err := PostHog([]byte(`{"api_key":"cn_x","event":"signup","distinct_id":42,"properties":{"plan":"pro"}}`), now)
	if err != nil || len(res.Events) != 1 || res.Events[0].DistinctID != "42" {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestDropsBadEventsAndKeepsTheRest(t *testing.T) {
	raw := `{"api_key":"k","batch":[{"event":""},{"event":"ok"},{"event":"later","timestamp":"yesterday"}]}`
	res, err := PostHog([]byte(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) != 1 || res.Dropped != 2 || res.Reason != "an event has no name" {
		t.Fatalf("res %+v", res)
	}
}

func TestFutureTimestampIsClamped(t *testing.T) {
	res, _ := Native([]byte(`{"name":"x","time":"2027-06-01T00:00:00Z"}`), now)
	if !res.Events[0].Time.Equal(now) {
		t.Fatalf("time %v", res.Events[0].Time)
	}
}

func TestSegmentBatch(t *testing.T) {
	raw := `{"writeKey":"cn_seg","batch":[
	  {"type":"track","event":"Order Completed","userId":"u-7","messageId":"m-1","properties":{"revenue":42.5},"context":{"library":{"name":"analytics-node"}}},
	  {"type":"page","name":"Pricing","anonymousId":"a-1","messageId":"m-2"},
	  {"type":"identify","userId":"u-7","traits":{"plan":"team"}},
	  {"type":"teleport"}
	]}`
	res, err := Segment([]byte(raw), "", now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Key != "cn_seg" || len(res.Events) != 3 || res.Dropped != 1 {
		t.Fatalf("res %+v", res)
	}
	if res.Events[0].Name != "Order Completed" || res.Events[0].Props["revenue"] != 42.5 || res.Events[0].Props["context"] == nil {
		t.Fatalf("track %+v", res.Events[0])
	}
	if res.Events[1].Name != "Page viewed" || res.Events[1].Props["name"] != "Pricing" || res.Events[1].DistinctID != "a-1" {
		t.Fatalf("page %+v", res.Events[1])
	}
	if res.Events[2].Name != "Identify" || res.Events[2].Props["traits"] == nil {
		t.Fatalf("identify %+v", res.Events[2])
	}
}

func TestSegmentSingleTrackUsesPathType(t *testing.T) {
	res, err := Segment([]byte(`{"event":"Clicked","userId":"u"}`), "track", now)
	if err != nil || len(res.Events) != 1 || res.Events[0].Name != "Clicked" {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestNativeBatch(t *testing.T) {
	res, err := Native([]byte(`{"events":[{"id":"e1","name":"llm.call","properties":{"tokens":120,"provider":"google"}}]}`), now)
	if err != nil || len(res.Events) != 1 || res.Events[0].DedupeID != "e1" {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestLimits(t *testing.T) {
	big := `{"events":[` + strings.Repeat(`{"name":"x"},`, MaxBatch) + `{"name":"x"}]}`
	if _, err := Native([]byte(big), now); !errors.Is(err, ErrTooMany) {
		t.Fatalf("want ErrTooMany, got %v", err)
	}
	huge := `{"name":"x","properties":{"blob":"` + strings.Repeat("a", MaxEventBytes) + `"}}`
	res, _ := Native([]byte(huge), now)
	if res.Dropped != 1 {
		t.Fatal("an event over the size limit is dropped")
	}
	if _, err := Native([]byte(`{"events":[]}`), now); !errors.Is(err, ErrEmpty) {
		t.Fatalf("want ErrEmpty, got %v", err)
	}
	if _, err := PostHog([]byte(`not json`), now); !errors.Is(err, ErrFormat) {
		t.Fatalf("want ErrFormat, got %v", err)
	}
}

func TestDecodeGzipBase64AndForm(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(`[{"event":"a"}]`))
	_ = zw.Close()
	raw, err := Decode(bytes.NewReader(buf.Bytes()), "text/plain", "", url.Values{"compression": {"gzip-js"}})
	if err != nil || string(raw) != `[{"event":"a"}]` {
		t.Fatalf("gzip-js: %q %v", raw, err)
	}
	raw, err = Decode(bytes.NewReader(buf.Bytes()), "application/json", "gzip", url.Values{})
	if err != nil || string(raw) != `[{"event":"a"}]` {
		t.Fatalf("content-encoding: %q %v", raw, err)
	}
	form := "data=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(`{"event":"b"}`)))
	raw, err = Decode(strings.NewReader(form), "application/x-www-form-urlencoded", "", url.Values{})
	if err != nil || string(raw) != `{"event":"b"}` {
		t.Fatalf("form: %q %v", raw, err)
	}
	if _, err := Decode(strings.NewReader("x"), "text/plain", "", url.Values{"compression": {"lz64"}}); !errors.Is(err, ErrFormat) {
		t.Fatalf("lz64 should be refused, got %v", err)
	}
}
