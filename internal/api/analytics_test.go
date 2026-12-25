package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func transientLCPValue(t *testing.T, ms *metrics.Store, projectID, query string, at time.Time) (string, bool) {
	t.Helper()
	payload, err := ms.InstantQueryPayload(t.Context(), projectID, query, at)
	if err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	items, ok := payload.Result.([]map[string]any)
	if !ok || len(items) == 0 {
		return "", false
	}
	value, _ := items[0]["value"].([2]any)
	if len(value) != 2 {
		return "", false
	}
	s, _ := value[1].(string)
	return s, true
}

func TestEventSpoolerEnrichesExceptionsWebVitalsAndKeepsOriginalEvents(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	sp, err := spool.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	dataDir := t.TempDir()
	resetSentrySpoolsForTest()
	t.Cleanup(resetSentrySpoolsForTest)

	spooler := NewEventSpooler(sp, st, nil)
	spooler.SetTelemetry(nil, ms, dataDir)
	now := time.Now().UTC().Truncate(time.Millisecond)

	env := SpoolEnvelope{
		ProjectID: "proj_default", WorkspaceID: "ws_default", Source: "posthog",
		DedupeScope: "scope-1",
		Events: []events.Event{
			{DedupeID: "ev-page", Name: "$pageview", Time: now.Add(-2 * time.Second), DistinctID: "u-1",
				Props: map[string]any{"$current_url": "https://shop.example/pricing", "$set": map[string]any{"plan": "pro"}}},
			{DedupeID: "ev-err-1", Name: "$exception", Time: now.Add(-time.Second), DistinctID: "u-1",
				Props: map[string]any{
					"$exception_level": "error",
					"$exception_list": []any{map[string]any{
						"type": "TypeError", "value": "boom",
						"stacktrace": []any{map[string]any{"filename": "app.js", "function": "run", "lineno": float64(12)}},
					}},
				}},
			{DedupeID: "ev-err-2", Name: "$exception", Time: now, DistinctID: "u-2",
				Props: map[string]any{
					"$exception": map[string]any{"type": "RangeError", "value": "bad index", "stacktrace": "at go (app.js:9)"},
					"message":    "range failed",
				}},
			{DedupeID: "ev-lcp", Name: "$web_vitals", Time: now.Add(time.Second), DistinctID: "u-1",
				Props: map[string]any{"metric": "lcp", "value": float64(1234.5), "page": "/pricing"}},
			{DedupeID: "ev-cls", Name: "$web_vitals", Time: now.Add(2 * time.Second), DistinctID: "u-1",
				Props: map[string]any{"metric": "cls", "value": float64(0.12), "page": "/pricing"}},
			{DedupeID: "ev-perf", Name: "$performance", Time: now.Add(3 * time.Second), DistinctID: "u-1",
				Props: map[string]any{
					"page":                   "/pricing",
					"$web_vitals_inp_value":  float64(120),
					"$web_vitals_fcp_value":  "900",
					"$web_vitals_ttfb_value": float64(300),
				}},
			{DedupeID: "ev-bad", Name: "$web_vitals", Time: now.Add(4 * time.Second), DistinctID: "u-1",
				Props: map[string]any{"metric": "lcp", "value": "not-a-number", "page": "/pricing"}},
		},
	}
	if err := spooler.Enqueue(env); err != nil {
		t.Fatal(err)
	}
	if err := spooler.Flush(t.Context()); err != nil {
		t.Fatalf("flush: %v", err)
	}

	// Original PostHog events stay in Postgres, including exceptions.
	for name, want := range map[string]int{"$pageview": 1, "$exception": 2, "$web_vitals": 3, "$performance": 1} {
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM app_events WHERE project_id = 'proj_default' AND name = $1`, name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatalf("app_events %s = %d, want %d", name, count, want)
		}
	}

	// $exception events become scrubbed Sentry-shaped error spool records.
	errorSpool, err := openSentrySpoolDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	var records []apperrors.SentryRecord
	if _, err := errorSpool.Drain(t.Context(), func(rec apperrors.SentryRecord) error {
		records = append(records, rec)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("error spool records = %d, want 2", len(records))
	}
	for _, rec := range records {
		if rec.ProjectID != "proj_default" || rec.WorkspaceID != "ws_default" || rec.Source != "posthog" || rec.Kind != "event" || len(rec.EventID) != 32 {
			t.Fatalf("record metadata %+v", rec)
		}
		in, err := apperrors.EventFromPayload(rec.Payload, rec.EventID, rec.ReceivedAt, apperrors.ScrubConfig{})
		if err != nil {
			t.Fatalf("payload not Sentry-shaped: %v payload=%s", err, rec.Payload)
		}
		if in.OccurredAt.IsZero() || in.Level == "" || in.Platform == "" {
			t.Fatalf("decoded exception missing fields: %+v", in)
		}
	}
	first, _ := apperrors.EventFromPayload(records[0].Payload, records[0].EventID, records[0].ReceivedAt, apperrors.ScrubConfig{})
	if first.ExceptionType != "TypeError" || first.ExceptionValue != "boom" || !strings.Contains(string(first.Stacktrace), "app.js") || first.Message != "boom" {
		t.Fatalf("first exception decoded: %+v payload=%s", first, records[0].Payload)
	}
	second, _ := apperrors.EventFromPayload(records[1].Payload, records[1].EventID, records[1].ReceivedAt, apperrors.ScrubConfig{})
	if second.ExceptionType != "RangeError" || second.ExceptionValue != "bad index" {
		t.Fatalf("second exception decoded: %+v payload=%s", second, records[1].Payload)
	}

	// Web vitals land in the embedded TSDB with the expected metric families.
	lcp, ok := transientLCPValue(t, ms, "proj_default", `crowsnest_web_vitals_ms{metric="lcp",page="/pricing"}`, now.Add(5*time.Second))
	if !ok || lcp != "1234.5" {
		t.Fatalf("lcp = %q (%v), want 1234.5", lcp, ok)
	}
	for metric, want := range map[string]string{"inp": "120", "fcp": "900", "ttfb": "300"} {
		got, ok := transientLCPValue(t, ms, "proj_default", fmt.Sprintf(`crowsnest_web_vitals_ms{metric=%q,page="/pricing"}`, metric), now.Add(5*time.Second))
		if !ok || got != want {
			t.Fatalf("%s = %q (%v), want %s", metric, got, ok, want)
		}
	}
	cls, ok := transientLCPValue(t, ms, "proj_default", `crowsnest_web_vitals_cls{page="/pricing"}`, now.Add(5*time.Second))
	if !ok || cls != "0.12" {
		t.Fatalf("cls = %q (%v), want 0.12", cls, ok)
	}
	series, err := ms.Series(t.Context(), "proj_default", []string{`crowsnest_web_vitals_ms`, `crowsnest_web_vitals_cls`}, now.Add(-time.Minute), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, s := range series {
		labels[s["__name__"]+"|"+s["metric"]+"|"+s["page"]] = true
	}
	for _, want := range []string{"crowsnest_web_vitals_ms|lcp|/pricing", "crowsnest_web_vitals_ms|inp|/pricing", "crowsnest_web_vitals_ms|fcp|/pricing", "crowsnest_web_vitals_ms|ttfb|/pricing", "crowsnest_web_vitals_cls||/pricing"} {
		if !labels[want] {
			t.Fatalf("missing series %s in %#v", want, labels)
		}
	}
	if len(series) != 5 {
		t.Fatalf("vital series = %d, want 5: %#v", len(series), labels)
	}
	if meta := ms.Metadata("proj_default", "crowsnest_web_vitals_ms", 10); len(meta) == 0 {
		t.Fatalf("metric metadata missing: %#v", meta)
	}

	// A second flush of a new envelope with telemetry and metrics disabled must
	// not panic; exceptions still spool and Postgres still stores rows.
	dataDir2 := t.TempDir()
	sp2, err := spool.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp2.Close()
	bare := NewEventSpooler(sp2, st, nil)
	bare.SetTelemetry(nil, nil, dataDir2)
	env2 := SpoolEnvelope{
		ProjectID: "proj_default", WorkspaceID: "ws_default", Source: "posthog", DedupeScope: "scope-2",
		Events: []events.Event{
			{DedupeID: "ev-bare-1", Name: "$exception", Time: now, DistinctID: "u-3",
				Props: map[string]any{"message": "plain failure", "$exception_level": "warning"}},
			{DedupeID: "ev-bare-2", Name: "$web_vitals", Time: now, DistinctID: "u-3",
				Props: map[string]any{"metric": "cls", "value": float64(0.2), "page": "/"}},
		},
	}
	if err := bare.Enqueue(env2); err != nil {
		t.Fatal(err)
	}
	if err := bare.Flush(t.Context()); err != nil {
		t.Fatalf("bare flush: %v", err)
	}
	var stored int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM app_events WHERE project_id = 'proj_default' AND dedupe_id = 'ev-bare-1'`).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("bare exception stored = %d err %v", stored, err)
	}
	sp2b, err := openSentrySpoolDir(dataDir2)
	if err != nil {
		t.Fatal(err)
	}
	var bareRecords int
	if _, err := sp2b.Drain(t.Context(), func(rec apperrors.SentryRecord) error {
		if !json.Valid(rec.Payload) || rec.Kind != "event" {
			t.Fatalf("bare record %+v", rec)
		}
		bareRecords++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if bareRecords != 1 {
		t.Fatalf("bare error records = %d, want 1", bareRecords)
	}
}
