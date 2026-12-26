// Package sightline runs deterministic five-step incident root-cause correlation
// across changes, edge checks, hosts, metrics, errors, traces and logs with zero
// model calls and bilingual English/Czech summaries.
package sightline

import (
	"fmt"
	"math"
	"sort"
	"time"
)

type LayerEvidence struct {
	Layer       string    `json:"layer"` // changes, edge, hosts, metrics, errors, traces, logs, product
	Title       string    `json:"title"`
	Detail      string    `json:"detail"`
	Onset       time.Time `json:"onset"`
	DeltaSecs   int64     `json:"deltaSeconds"` // negative = preceded incident start
	Severity    string    `json:"severity"`     // info, warn, critical
	Href        string    `json:"href,omitempty"`
	Observed    int       `json:"observed"`
	BaselineAvg float64   `json:"baselineAvg,omitempty"`
}

type Input struct {
	IncidentID    string
	IncidentTitle string
	StartedAt     time.Time
	BaselineDays  int
	CheckedLayers []string
	Changes       []LayerEvidence
	Edge          []LayerEvidence
	Hosts         []LayerEvidence
	Metrics       []LayerEvidence
	Errors        []LayerEvidence
	Traces        []LayerEvidence
	Logs          []LayerEvidence
	Product       []LayerEvidence
}

type Report struct {
	IncidentID    string          `json:"incidentId"`
	StartedAt     time.Time       `json:"startedAt"`
	Confidence    string          `json:"confidence"` // high, medium, low, insufficient
	LeadingLayer  string          `json:"leadingLayer,omitempty"`
	LeadingTitle  string          `json:"leadingTitle,omitempty"`
	SummaryEN     string          `json:"summaryEn"`
	SummaryCS     string          `json:"summaryCs"`
	Layers        []LayerEvidence `json:"layers"`
	RuledOut      []string        `json:"ruledOut"`
	Simultaneous  bool            `json:"simultaneous"`
	HasSufficient bool            `json:"hasSufficientData"`
	Baselines     []Baseline      `json:"baselines,omitempty"`
	Timeline      *Timeline       `json:"timeline,omitempty"`
}

type Baseline struct {
	Layer          string  `json:"layer"`
	Metric         string  `json:"metric"`
	Observed       float64 `json:"observed"`
	BaselineMean   float64 `json:"baselineMean"`
	BaselineStddev float64 `json:"baselineStddev"`
	ZScore         float64 `json:"zScore"`
	SampleDays     int     `json:"sampleDays"`
	OK             bool    `json:"ok"`
}

type TimelinePoint struct {
	T     time.Time `json:"t"`
	Value float64   `json:"value"`
}

type TimelineSeries struct {
	Layer  string          `json:"layer"`
	Label  string          `json:"label"`
	Points []TimelinePoint `json:"points"`
}

type Timeline struct {
	Start  time.Time        `json:"start"`
	End    time.Time        `json:"end"`
	Onset  time.Time        `json:"onset"`
	Series []TimelineSeries `json:"series"`
}

// ComputeBaseline compares an observed value against a rolling sample set.
// Non-finite samples are ignored. A flat or single-point baseline cannot
// produce a meaningful z-score, so OK stays false instead of reporting ±Inf.
func ComputeBaseline(layer, metric string, observed float64, samples []float64, sampleDays int) Baseline {
	b := Baseline{Layer: layer, Metric: metric, Observed: observed, SampleDays: sampleDays}
	clean := make([]float64, 0, len(samples))
	for _, v := range samples {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		clean = append(clean, v)
	}
	if len(clean) == 0 {
		return b
	}
	var sum float64
	for _, v := range clean {
		sum += v
	}
	mean := sum / float64(len(clean))
	var sq float64
	for _, v := range clean {
		d := v - mean
		sq += d * d
	}
	stddev := math.Sqrt(sq / float64(len(clean)))
	b.BaselineMean = mean
	b.BaselineStddev = stddev
	if len(clean) < 2 || stddev < 1e-9 {
		return b
	}
	b.OK = true
	b.ZScore = (observed - mean) / stddev
	return b
}

// BuildEvidenceTimeline lays every affected signal layer on one shared clock
// from the incident's correlation window. Checked but quiet layers stay in the
// series list with empty points so the view can show them as ruled out.
func BuildEvidenceTimeline(start, end, onset time.Time, checked []string, layers []LayerEvidence) Timeline {
	start = start.UTC()
	end = end.UTC()
	onset = onset.UTC()
	if !end.After(start) {
		start = onset.Add(-30 * time.Minute)
		end = onset.Add(15 * time.Minute)
	}
	tl := Timeline{Start: start, End: end, Onset: onset, Series: []TimelineSeries{}}
	byLayer := map[string][]LayerEvidence{}
	for _, l := range layers {
		byLayer[l.Layer] = append(byLayer[l.Layer], l)
	}
	checkedSet := map[string]bool{}
	for _, l := range checked {
		checkedSet[l] = true
	}
	ordered := []string{"changes", "hosts", "metrics", "traces", "logs", "errors", "product", "edge"}
	for _, layer := range ordered {
		ev := byLayer[layer]
		if len(ev) == 0 && !checkedSet[layer] {
			continue
		}
		pts := make([]TimelinePoint, 0, len(ev))
		for _, it := range ev {
			t := it.Onset.UTC()
			if t.Before(start) || t.After(end) {
				continue
			}
			v := float64(it.Observed)
			if v <= 0 {
				v = 1
			}
			pts = append(pts, TimelinePoint{T: t, Value: v})
		}
		sort.Slice(pts, func(i, j int) bool { return pts[i].T.Before(pts[j].T) })
		label := layer
		if text, ok := layerLabelEN[layer]; ok {
			label = text
		}
		tl.Series = append(tl.Series, TimelineSeries{Layer: layer, Label: label, Points: pts})
	}
	return tl
}

var layerOrder = map[string]int{
	"changes": 0,
	"hosts":   1,
	"metrics": 2,
	"traces":  3,
	"logs":    4,
	"errors":  5,
	"product": 6,
	"edge":    7,
}

var layerLabelEN = map[string]string{
	"changes": "a recent change",
	"hosts":   "host pressure",
	"metrics": "metric anomaly",
	"traces":  "trace latency or errors",
	"logs":    "log error burst",
	"errors":  "application errors",
	"product": "product signal shift",
	"edge":    "edge check failures",
}

var layerLabelCS = map[string]string{
	"changes": "nedávná změna",
	"hosts":   "zatížení serveru",
	"metrics": "odchylka metrik",
	"traces":  "chyby nebo zpoždění tras",
	"logs":    "nárůst chyb v lozích",
	"errors":  "chyby aplikace",
	"product": "posun produktových signálů",
	"edge":    "selhání kontrol na okraji",
}

func pluralEN(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func pluralCS(n int, one, few, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	if n >= 2 && n <= 4 {
		return fmt.Sprintf("%d %s", n, few)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func formatOffset(secs int64) string {
	abs := secs
	if abs < 0 {
		abs = -abs
	}
	if abs < 60 {
		if secs < 0 {
			return fmt.Sprintf("%ds before onset", abs)
		}
		return fmt.Sprintf("%ds after onset", abs)
	}
	mins := abs / 60
	if secs < 0 {
		return fmt.Sprintf("%dm before onset", mins)
	}
	return fmt.Sprintf("%dm after onset", mins)
}

func formatOffsetCS(secs int64) string {
	abs := secs
	if abs < 0 {
		abs = -abs
	}
	if abs < 60 {
		if secs < 0 {
			return fmt.Sprintf("%d s před začátkem", abs)
		}
		return fmt.Sprintf("%d s po začátku", abs)
	}
	mins := abs / 60
	if secs < 0 {
		return fmt.Sprintf("%d min před začátkem", mins)
	}
	return fmt.Sprintf("%d min po začátku", mins)
}

// Analyze correlates available signals around StartedAt deterministically:
// 1. Collect all observed evidence items inside the correlation window (-30m..+15m).
// 2. Compute onset offset relative to the incident start time.
// 3. Order by earliest onset, then causal layer precedence (changes -> hosts -> ... -> edge).
// 4. Detect simultaneous competing onsets (within 30s).
// 5. Emit explicit EN and CS summaries, or report insufficient data instead of guessing.
func Analyze(in Input) Report {
	rep := Report{
		IncidentID: in.IncidentID,
		StartedAt:  in.StartedAt.UTC(),
		Confidence: "insufficient",
		Layers:     []LayerEvidence{},
		RuledOut:   []string{},
	}

	windowStart := in.StartedAt.Add(-30 * time.Minute)
	windowEnd := in.StartedAt.Add(15 * time.Minute)

	appendGroup := func(layer string, items []LayerEvidence) {
		for _, it := range items {
			if it.Onset.IsZero() {
				it.Onset = in.StartedAt
			}
			if it.Onset.Before(windowStart) || it.Onset.After(windowEnd) {
				continue
			}
			it.Layer = layer
			it.DeltaSecs = int64(it.Onset.Sub(in.StartedAt) / time.Second)
			if it.Severity == "" {
				it.Severity = "warn"
			}
			rep.Layers = append(rep.Layers, it)
		}
	}

	appendGroup("changes", in.Changes)
	appendGroup("hosts", in.Hosts)
	appendGroup("metrics", in.Metrics)
	appendGroup("traces", in.Traces)
	appendGroup("logs", in.Logs)
	appendGroup("errors", in.Errors)
	appendGroup("product", in.Product)
	appendGroup("edge", in.Edge)

	affected := make(map[string]bool, len(rep.Layers))
	for _, l := range rep.Layers {
		affected[l.Layer] = true
	}
	seenChecked := make(map[string]bool, len(in.CheckedLayers))
	for _, layer := range in.CheckedLayers {
		if seenChecked[layer] || affected[layer] {
			continue
		}
		if _, ok := layerOrder[layer]; !ok {
			continue
		}
		seenChecked[layer] = true
		rep.RuledOut = append(rep.RuledOut, layer)
	}
	sort.Slice(rep.RuledOut, func(i, j int) bool {
		return layerOrder[rep.RuledOut[i]] < layerOrder[rep.RuledOut[j]]
	})

	if len(rep.Layers) == 0 {
		rep.SummaryEN = "Not enough correlated signal data in the incident window to identify a likely cause."
		rep.SummaryCS = "V okně incidentu není dostatek korelovaných signálů pro určení pravděpodobné příčiny."
		return rep
	}

	sort.Slice(rep.Layers, func(i, j int) bool {
		a, b := rep.Layers[i], rep.Layers[j]
		if a.DeltaSecs != b.DeltaSecs {
			return a.DeltaSecs < b.DeltaSecs
		}
		if layerOrder[a.Layer] != layerOrder[b.Layer] {
			return layerOrder[a.Layer] < layerOrder[b.Layer]
		}
		return a.Title < b.Title
	})

	lead := rep.Layers[0]
	// Edge checks alone confirm impact rather than root cause.
	if len(rep.Layers) == 1 && lead.Layer == "edge" && in.BaselineDays < 1 {
		rep.SummaryEN = "Only edge check failures were observed; add change events, host metrics or telemetry for root-cause correlation."
		rep.SummaryCS = "Zaznamenána pouze selhání kontrol na okraji; pro určení příčiny přidejte změny, metriky serveru nebo telemetrii."
		return rep
	}

	rep.HasSufficient = true
	rep.LeadingLayer = lead.Layer
	rep.LeadingTitle = lead.Title

	nonEdge := 0
	for _, l := range rep.Layers {
		if l.Layer != "edge" {
			nonEdge++
		}
	}

	if len(rep.Layers) >= 2 {
		second := rep.Layers[1]
		diff := second.DeltaSecs - lead.DeltaSecs
		if diff < 0 {
			diff = -diff
		}
		if diff <= 30 && second.Layer != lead.Layer && lead.Layer != "changes" {
			rep.Simultaneous = true
		}
	}

	switch {
	case rep.Simultaneous:
		rep.Confidence = "medium"
		rep.SummaryEN = fmt.Sprintf(
			"Two layers shifted together (%s: %s; %s: %s). Check both before ruling out a shared dependency.",
			layerLabelEN[lead.Layer], lead.Title,
			layerLabelEN[rep.Layers[1].Layer], rep.Layers[1].Title,
		)
		rep.SummaryCS = fmt.Sprintf(
			"Dvě vrstvy se zhoršily současně (%s: %s; %s: %s). Zkontrolujte obě pro případ sdílené závislosti.",
			layerLabelCS[lead.Layer], lead.Title,
			layerLabelCS[rep.Layers[1].Layer], rep.Layers[1].Title,
		)
	case nonEdge >= 2 && (lead.Layer == "changes" || lead.DeltaSecs < 0):
		rep.Confidence = "high"
		follow := len(rep.Layers) - 1
		rep.SummaryEN = fmt.Sprintf(
			"Earliest shift is %s (%s, %s), followed by %s.",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs),
			pluralEN(follow, "correlated signal", "correlated signals"),
		)
		rep.SummaryCS = fmt.Sprintf(
			"Nejdříve se změnila %s (%s, %s), následovaná %s.",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs),
			pluralCS(follow, "korelovaným signálem", "korelovanými signály", "korelovanými signály"),
		)
	case nonEdge >= 1:
		rep.Confidence = "medium"
		rep.SummaryEN = fmt.Sprintf(
			"Likely starting point is %s (%s, %s).",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs),
		)
		rep.SummaryCS = fmt.Sprintf(
			"Pravděpodobný začátek je %s (%s, %s).",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs),
		)
	default:
		rep.Confidence = "low"
		rep.SummaryEN = fmt.Sprintf(
			"Only %s (%s, %s) appeared in the window; no upstream cause was recorded.",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs),
		)
		rep.SummaryCS = fmt.Sprintf(
			"V okně se objevila pouze %s (%s, %s); žádná předcházející příčina nebyla zaznamenána.",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs),
		)
	}
	return rep
}
