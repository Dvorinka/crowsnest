package events

import (
	"testing"
	"time"
)

var fuzzNow = time.Unix(1_800_000_000, 0).UTC()

func FuzzPostHogDecode(f *testing.F) {
	f.Add([]byte(`{"batch":[{"event":"$pageview","properties":{"token":"cni_test","distinct_id":"u1"}}]}`))
	f.Add([]byte(`{"event":"purchase","properties":{"token":"cni_test","distinct_id":"u1","revenue":12.5}}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128<<10 {
			return
		}
		res, err := PostHog(raw, fuzzNow)
		if err != nil {
			return
		}
		if len(res.Events) > 50_000 {
			t.Fatalf("accepted %d events from bounded input", len(res.Events))
		}
	})
}

func FuzzSegmentDecode(f *testing.F) {
	f.Add([]byte(`{"batch":[{"type":"track","event":"Order Completed","userId":"u1","messageId":"m1","properties":{"revenue":42}}]}`))
	f.Add([]byte(`{"type":"identify","userId":"u1","traits":{"email":"a@b.c"}}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128<<10 {
			return
		}
		for _, kind := range []string{"", "track", "identify", "page"} {
			_, _ = Segment(raw, kind, fuzzNow)
		}
	})
}

func FuzzNativeDecode(f *testing.F) {
	f.Add([]byte(`{"events":[{"name":"signup","distinctId":"u1","properties":{"plan":"pro"}}]}`))
	f.Add([]byte(`{"events":[{"id":"e1","name":"x","time":"2026-01-01T00:00:00Z"}]}`))
	f.Add([]byte(`{"events":[]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128<<10 {
			return
		}
		_, _ = Native(raw, fuzzNow)
	})
}
