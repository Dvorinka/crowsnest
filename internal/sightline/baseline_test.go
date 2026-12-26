package sightline

import (
	"math"
	"testing"
	"time"
)

func TestComputeBaselineZScoreAndGuards(t *testing.T) {
	// Mean 10, population stddev sqrt(8/3); observed 16 is above +3 sigma.
	b := ComputeBaseline("metrics", "down", 16, []float64{8, 10, 12}, 7)
	wantStd := math.Sqrt(8.0 / 3.0)
	if !b.OK || math.Abs(b.BaselineMean-10) > 1e-9 || math.Abs(b.BaselineStddev-wantStd) > 1e-9 || math.Abs(b.ZScore-6/wantStd) > 1e-9 {
		t.Fatalf("unexpected baseline: %+v", b)
	}
	if b.SampleDays != 7 || b.Layer != "metrics" || b.Metric != "down" {
		t.Fatalf("metadata lost: %+v", b)
	}

	// Single sample, flat series and non-finite input must not report ±Inf.
	for _, tc := range []struct {
		name    string
		samples []float64
	}{
		{"empty", nil},
		{"single", []float64{4}},
		{"flat", []float64{5, 5, 5}},
		{"nonfinite", []float64{math.NaN(), math.Inf(1)}},
	} {
		got := ComputeBaseline("logs", "errors", 9, tc.samples, 7)
		if got.OK || got.ZScore != 0 {
			t.Fatalf("%s: expected ok=false z=0, got %+v", tc.name, got)
		}
	}
}

func TestBuildEvidenceTimelineSharedClockAndRuledOut(t *testing.T) {
	start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	onset := start.Add(30 * time.Minute)
	layers := []LayerEvidence{
		{Layer: "changes", Title: "deploy", Onset: onset.Add(-2 * time.Minute), Observed: 1},
		{Layer: "metrics", Title: "errors", Onset: onset.Add(-1 * time.Minute), Observed: 4},
	}
	tl := BuildEvidenceTimeline(start, start.Add(45*time.Minute), onset, []string{"changes", "hosts", "metrics", "edge"}, layers)
	if !tl.Start.Equal(start) || !tl.End.Equal(start.Add(45*time.Minute)) || !tl.Onset.Equal(onset) {
		t.Fatalf("clock mismatch: %+v", tl)
	}
	// Ordered layers, checked-but-quiet hosts/edge stay visible with no points.
	wantOrder := []string{"changes", "hosts", "metrics", "edge"}
	if len(tl.Series) != len(wantOrder) {
		t.Fatalf("series count = %d, want %d: %+v", len(tl.Series), len(wantOrder), tl.Series)
	}
	for i, layer := range wantOrder {
		if tl.Series[i].Layer != layer {
			t.Fatalf("series[%d] layer = %q, want %q", i, tl.Series[i].Layer, layer)
		}
	}
	if len(tl.Series[2].Points) != 1 || tl.Series[2].Points[0].Value != 4 {
		t.Fatalf("metric point missing: %+v", tl.Series[2])
	}
	if len(tl.Series[1].Points) != 0 {
		t.Fatalf("quiet host layer should have no points: %+v", tl.Series[1])
	}
}
