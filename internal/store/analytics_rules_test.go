package store

import (
	"context"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestProductVitalsValueAndSamples(t *testing.T) {
	ctx := context.Background()
	st := New(testdb.New(t))
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	batch := []events.Event{
		{Name: "$web_vitals", DistinctID: "u1", Time: now.Add(-2 * time.Minute), Props: map[string]any{"metric": "LCP", "value": 2000}},
		{Name: "$web_vitals", DistinctID: "u2", Time: now.Add(-time.Minute), Props: map[string]any{"metric_name": "lcp", "value": "3000"}},
		{Name: "$web_vitals", DistinctID: "u3", Time: now.Add(-time.Minute), Props: map[string]any{"name": "lcp", "value": 4000}},
		{Name: "$web_vitals", DistinctID: "u4", Time: now.Add(-time.Minute), Props: map[string]any{"metric": "lcp", "value": "NaN"}},
		{Name: "$web_vitals", DistinctID: "u5", Time: now.Add(-time.Minute), Props: map[string]any{"metric": "inp", "value": 120}},
		{Name: "$web_vitals", DistinctID: "u6", Time: now.Add(2 * time.Minute), Props: map[string]any{"metric": "lcp", "value": 9999}},
		{Name: "pageview", DistinctID: "u7", Time: now.Add(-time.Minute), Props: map[string]any{"metric": "lcp", "value": 9999}},
		{Name: "$web_vitals", DistinctID: "u8", Time: now.Add(-time.Hour), Props: map[string]any{"metric": "lcp", "value": 9999}},
	}
	if _, err := st.InsertEvents(ctx, "posthog", "", "vitals-test", batch); err != nil {
		t.Fatal(err)
	}
	since := now.Add(-5 * time.Minute)
	until := now.Add(time.Minute)
	avg, err := st.ProductVitalsValue(ctx, "LCP", since, until)
	if err != nil {
		t.Fatal(err)
	}
	if avg != 3000 {
		t.Fatalf("lcp avg = %v, want 3000", avg)
	}
	count, err := st.CountProductVitalsSamples(ctx, "lcp", since, until)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("lcp samples = %d, want 3", count)
	}
	inp, err := st.ProductVitalsValue(ctx, "inp", since, until)
	if err != nil || inp != 120 {
		t.Fatalf("inp avg = %v err=%v, want 120", inp, err)
	}
	// Empty metric defaults to lcp and absent windows return zero.
	if got, err := st.ProductVitalsValue(ctx, "", since, until); err != nil || got != 3000 {
		t.Fatalf("default metric avg = %v err=%v", got, err)
	}
	if got, err := st.ProductVitalsValue(ctx, "cls", now.Add(-10*time.Minute), now.Add(-9*time.Minute)); err != nil || got != 0 {
		t.Fatalf("absent avg = %v err=%v", got, err)
	}
	// until is exclusive for the new helper.
	if got, err := st.ProductVitalsValue(ctx, "lcp", since, now.Add(-3*time.Minute)); err != nil || got != 0 {
		t.Fatalf("exclusive until avg = %v err=%v", got, err)
	}
}

func TestRecentProductEventsForContext(t *testing.T) {
	ctx := context.Background()
	st := New(testdb.New(t))
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	batch := []events.Event{
		{Name: "checkout_started", DistinctID: "alice", Time: now.Add(-2 * time.Minute), Props: map[string]any{"$session_id": "s-1", "step": 1}},
		{Name: "checkout_failed", DistinctID: "bob", Time: now.Add(-time.Minute), Props: map[string]any{"$current_url": "https://shop.example/cart", "reason": "card"}},
		{Name: "checkout_completed", DistinctID: "alice", Time: now.Add(-30 * time.Second), Props: map[string]any{"$session_id": "s-1", "total": 42}},
		{Name: "other", DistinctID: "carol", Time: now.Add(-time.Minute), Props: map[string]any{"$session_id": "s-2", "total": 7}},
	}
	if _, err := st.InsertEvents(ctx, "posthog", "", "context-test", batch); err != nil {
		t.Fatal(err)
	}
	since := now.Add(-5 * time.Minute)
	until := now.Add(time.Minute)
	bySession, err := st.RecentProductEventsForContext(ctx, "", "s-1", "", since, until, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bySession) != 2 {
		t.Fatalf("session events = %+v", bySession)
	}
	byURL, err := st.RecentProductEventsForContext(ctx, "", "", "https://shop.example/cart", since, until, 10)
	if err != nil || len(byURL) != 1 || byURL[0].Name != "checkout_failed" {
		t.Fatalf("url events = %+v err=%v", byURL, err)
	}
	byDistinct, err := st.RecentProductEventsForContext(ctx, "alice", "", "", since, until, 10)
	if err != nil || len(byDistinct) != 2 {
		t.Fatalf("distinct events = %+v err=%v", byDistinct, err)
	}
	none, err := st.RecentProductEventsForContext(ctx, "", "", "", since, until, 10)
	if err != nil || len(none) != 0 {
		t.Fatalf("empty filters events = %+v err=%v", none, err)
	}
}

func TestCountProductEventsInRangeExclusiveUpperBound(t *testing.T) {
	ctx := context.Background()
	st := New(testdb.New(t))
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	mid := now.Add(-5 * time.Minute)
	batch := []events.Event{
		{Name: "$pageview", Time: mid.Add(-time.Second), Props: map[string]any{}},
		{Name: "$pageview", Time: mid, Props: map[string]any{}},
		{Name: "$pageview", Time: mid.Add(time.Second), Props: map[string]any{}},
	}
	if _, err := st.InsertEvents(ctx, "posthog", "", "range-test", batch); err != nil {
		t.Fatal(err)
	}
	before, err := st.CountProductEventsInRange(ctx, "$pageview", now.Add(-10*time.Minute), mid)
	if err != nil || before != 1 {
		t.Fatalf("before mid count = %d err=%v, want 1", before, err)
	}
	after, err := st.CountProductEventsInRange(ctx, "$pageview", mid, now)
	if err != nil || after != 2 {
		t.Fatalf("after mid count = %d err=%v, want 2", after, err)
	}
}
