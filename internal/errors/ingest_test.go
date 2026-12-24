package errors

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEventFromPayloadScrubsAndNormalizes(t *testing.T) {
	raw := `{
		"event_id":"0123456789abcdef0123456789abcdef",
		"timestamp":1766577600,
		"level":"error",
		"platform":"javascript",
		"release":"web@1.4.0",
		"environment":"production",
		"message":"Checkout failed for order 991",
		"transaction":"POST /checkout",
		"culprit":"src/cart.js: pay",
		"fingerprint":["checkout","payment"],
		"tags":{"service":"web","region":"eu"},
		"user":{"id":"user-42","email":"buyer@example.test"},
		"request":{"headers":{"Authorization":"Bearer topsecretvalue","Cookie":"sid=secret"},"data":{"password":"hunter2"}},
		"breadcrumbs":{"values":[{"message":"token=supersecretvalue failed"}]},
		"exception":{"values":[{"type":"TypeError","value":"cannot read total","stacktrace":{"frames":[
			{"function":"pay","filename":"src/cart.js","lineno":42,"in_app":true},
			{"function":"main","module":"src/index.js","in_app":false}]}}]}
	}`
	in, err := EventFromPayload([]byte(raw), "", time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC), ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if in.EventID != "0123456789abcdef0123456789abcdef" || in.Title != "Checkout failed for order 991" {
		t.Fatalf("ids = %+v", in)
	}
	if in.Release != "web@1.4.0" || in.Environment != "production" || in.Level != "error" || in.Platform != "javascript" {
		t.Fatalf("meta = %+v", in)
	}
	if in.Culprit != "src/cart.js: pay" || in.ExceptionType != "TypeError" || in.ExceptionValue != "cannot read total" {
		t.Fatalf("exception = %+v", in)
	}
	if in.OccurredAt.Unix() != 1766577600 || in.DistinctID == "" {
		t.Fatalf("time/user = %+v %q", in.OccurredAt, in.DistinctID)
	}
	if !strings.HasPrefix(in.GroupKey, "fp:") || in.GroupingVersion != 1 {
		t.Fatalf("group = %q v%d", in.GroupKey, in.GroupingVersion)
	}
	payload := string(in.Payload)
	for _, secret := range []string{"topsecretvalue", "hunter2", "supersecretvalue", "sid=secret"} {
		if strings.Contains(payload, secret) {
			t.Fatalf("payload leaked %q: %s", secret, payload)
		}
	}
	var tags map[string]any
	if err := json.Unmarshal(in.Tags, &tags); err != nil || tags["service"] != "web" {
		t.Fatalf("tags = %s (%v)", in.Tags, err)
	}
	var stack []map[string]any
	if err := json.Unmarshal(in.Stacktrace, &stack); err != nil || len(stack) != 2 || stack[0]["function"] != "pay" {
		t.Fatalf("stack = %s (%v)", in.Stacktrace, err)
	}
}

func TestEventFromPayloadFallbackIDAndInvalid(t *testing.T) {
	in, err := EventFromPayload([]byte(`{"message":"hello","level":"warning"}`), "abcdefabcdefabcdefabcdefabcdefab", time.Time{}, ScrubConfig{})
	if err != nil || in.EventID != "abcdefabcdefabcdefabcdefabcdefab" || in.Title != "hello" || in.Level != "warning" {
		t.Fatalf("fallback = %+v (%v)", in, err)
	}
	if !strings.HasPrefix(in.GroupKey, "log:") {
		t.Fatalf("log group = %q", in.GroupKey)
	}
	if _, err := EventFromPayload([]byte(`not json`), "", time.Now(), ScrubConfig{}); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := EventFromPayload([]byte(`{"message":"x"}`), "", time.Now(), ScrubConfig{}); err == nil {
		t.Fatal("missing event id accepted")
	}
}
