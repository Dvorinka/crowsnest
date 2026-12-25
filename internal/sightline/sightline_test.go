package sightline

import (
	"strings"
	"testing"
	"time"
)

func TestSightlineGoldenScenarios(t *testing.T) {
	t0 := time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC)

	t.Run("clear deploy cause", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_1", StartedAt: t0, BaselineDays: 7,
			CheckedLayers: []string{"edge", "changes", "hosts", "metrics", "errors", "hosts"},
			Changes:       []LayerEvidence{{Title: "Deploy api@2.1.0", Onset: t0.Add(-4 * time.Minute), Severity: "info"}},
			Errors:        []LayerEvidence{{Title: "StripeTimeoutError", Onset: t0.Add(-1 * time.Minute), Severity: "critical"}},
			Edge:          []LayerEvidence{{Title: "Checkout HTTP 502", Onset: t0, Severity: "critical"}},
		})
		if rep.Confidence != "high" || rep.LeadingLayer != "changes" || !strings.Contains(rep.SummaryEN, "Deploy api@2.1.0") || rep.SummaryCS == "" {
			t.Fatalf("unexpected deploy report: %+v", rep)
		}
		if strings.Contains(rep.SummaryEN, "(s)") || strings.Contains(rep.SummaryCS, "(s)") {
			t.Fatalf("unexpected (s) slop in summaries: en=%q cs=%q", rep.SummaryEN, rep.SummaryCS)
		}
		if len(rep.RuledOut) != 2 || rep.RuledOut[0] != "hosts" || rep.RuledOut[1] != "metrics" {
			t.Fatalf("expected RuledOut=[hosts metrics], got %+v", rep.RuledOut)
		}
		if !strings.Contains(rep.SummaryEN, "2 correlated signals") || !strings.Contains(rep.SummaryCS, "Nejdříve") {
			t.Fatalf("unexpected EN/CS phrasing: en=%q cs=%q", rep.SummaryEN, rep.SummaryCS)
		}
	})

	t.Run("clear deploy cause singular signal", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_1s", StartedAt: t0, BaselineDays: 7,
			Changes: []LayerEvidence{{Title: "Deploy api@2.1.1", Onset: t0.Add(-2 * time.Minute), Severity: "info"}},
			Errors:  []LayerEvidence{{Title: "Timeout", Onset: t0.Add(-1 * time.Minute), Severity: "critical"}},
		})
		if !strings.Contains(rep.SummaryEN, "1 correlated signal.") || !strings.Contains(rep.SummaryCS, "1 korelovaným signálem") {
			t.Fatalf("unexpected singular EN/CS phrasing: en=%q cs=%q", rep.SummaryEN, rep.SummaryCS)
		}
	})

	t.Run("clear host io wait cause", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_2", StartedAt: t0, BaselineDays: 7,
			Hosts:   []LayerEvidence{{Title: "db-01 IO wait 82%", Onset: t0.Add(-3 * time.Minute), Severity: "critical"}},
			Metrics: []LayerEvidence{{Title: "p95 query latency spike", Onset: t0.Add(-2 * time.Minute), Severity: "warn"}},
			Edge:    []LayerEvidence{{Title: "Orders API timeout", Onset: t0, Severity: "critical"}},
		})
		if rep.Confidence != "high" || rep.LeadingLayer != "hosts" {
			t.Fatalf("expected high confidence hosts cause, got %+v", rep)
		}
	})

	t.Run("insufficient data", func(t *testing.T) {
		rep := Analyze(Input{IncidentID: "inc_3", StartedAt: t0})
		if rep.Confidence != "insufficient" || rep.HasSufficient || rep.LeadingLayer != "" {
			t.Fatalf("expected insufficient, got %+v", rep)
		}
	})

	t.Run("edge only without baseline says insufficient", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_4", StartedAt: t0, BaselineDays: 0,
			Edge: []LayerEvidence{{Title: "Homepage down", Onset: t0}},
		})
		if rep.Confidence != "insufficient" {
			t.Fatalf("expected insufficient for sparse edge-only, got %+v", rep)
		}
	})

	t.Run("two simultaneous onsets", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_5", StartedAt: t0, BaselineDays: 7,
			Hosts:  []LayerEvidence{{Title: "api-01 CPU 98%", Onset: t0.Add(-90 * time.Second), Severity: "critical"}},
			Traces: []LayerEvidence{{Title: "POST /checkout p95 4.2s", Onset: t0.Add(-75 * time.Second), Severity: "critical"}},
		})
		if !rep.Simultaneous || rep.Confidence != "medium" {
			t.Fatalf("expected simultaneous medium confidence, got %+v", rep)
		}
	})

	t.Run("7d baseline with gaps ignores out of window signals", func(t *testing.T) {
		rep := Analyze(Input{
			IncidentID: "inc_6", StartedAt: t0, BaselineDays: 7,
			Changes: []LayerEvidence{{Title: "Old deploy", Onset: t0.Add(-2 * time.Hour)}},
			Errors:  []LayerEvidence{{Title: "Recent error", Onset: t0.Add(-30 * time.Second)}},
		})
		if rep.LeadingLayer != "errors" || len(rep.Layers) != 1 {
			t.Fatalf("out-of-window change should be ignored: %+v", rep)
		}
	})
}
