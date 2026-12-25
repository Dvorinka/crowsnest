// Package sightline runs deterministic five-step incident root-cause correlation
// across changes, edge checks, hosts, metrics, errors, traces and logs with zero
// model calls and bilingual English/Czech summaries.
package sightline

import (
	"fmt"
	"sort"
	"time"
)

type LayerEvidence struct {
	Layer       string    `json:"layer"` // changes, edge, hosts, metrics, errors, traces, logs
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
	Changes       []LayerEvidence
	Edge          []LayerEvidence
	Hosts         []LayerEvidence
	Metrics       []LayerEvidence
	Errors        []LayerEvidence
	Traces        []LayerEvidence
	Logs          []LayerEvidence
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
	Simultaneous  bool            `json:"simultaneous"`
	HasSufficient bool            `json:"hasSufficientData"`
}

var layerOrder = map[string]int{
	"changes": 0,
	"hosts":   1,
	"metrics": 2,
	"traces":  3,
	"logs":    4,
	"errors":  5,
	"edge":    6,
}

var layerLabelEN = map[string]string{
	"changes": "a recent change",
	"hosts":   "host pressure",
	"metrics": "metric anomaly",
	"traces":  "trace latency or errors",
	"logs":    "log error burst",
	"errors":  "application errors",
	"edge":    "edge check failures",
}

var layerLabelCS = map[string]string{
	"changes": "nedavna zmena",
	"hosts":   "zatizeni serveru",
	"metrics": "odchylka metrik",
	"traces":  "chyby nebo zpozdeni tras",
	"logs":    "narust chyb v lozich",
	"errors":  "chyby aplikace",
	"edge":    "selhani kontrol na okraji",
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
			return fmt.Sprintf("%d s pred zacatkem", abs)
		}
		return fmt.Sprintf("%d s po zacatku", abs)
	}
	mins := abs / 60
	if secs < 0 {
		return fmt.Sprintf("%d min pred zacatkem", mins)
	}
	return fmt.Sprintf("%d min po zacatku", mins)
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
	appendGroup("edge", in.Edge)

	if len(rep.Layers) == 0 {
		rep.SummaryEN = "Not enough correlated signal data in the incident window to identify a likely cause."
		rep.SummaryCS = "V okne incidentu neni dostatek korelovanych signalu pro urceni pravdepodobne priciny."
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
		rep.SummaryCS = "Zaznamenana pouze selhani kontrol na okraji; pro urceni priciny pridejte zmeny, metriky serveru nebo telemetrii."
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
			"Dve vrstvy se zhorsily soucasne (%s: %s; %s: %s). Zkontrolujte obe pro pripad sdilene zavislosti.",
			layerLabelCS[lead.Layer], lead.Title,
			layerLabelCS[rep.Layers[1].Layer], rep.Layers[1].Title,
		)
	case nonEdge >= 2 && (lead.Layer == "changes" || lead.DeltaSecs < 0):
		rep.Confidence = "high"
		rep.SummaryEN = fmt.Sprintf(
			"Earliest shift is %s (%s, %s), followed by %d correlated signal(s).",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs), len(rep.Layers)-1,
		)
		rep.SummaryCS = fmt.Sprintf(
			"Nejdrive se zmenila %s (%s, %s), nasledovana %d korelovanymi signaly.",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs), len(rep.Layers)-1,
		)
	case nonEdge >= 1:
		rep.Confidence = "medium"
		rep.SummaryEN = fmt.Sprintf(
			"Likely starting point is %s (%s, %s).",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs),
		)
		rep.SummaryCS = fmt.Sprintf(
			"Pravdepodobny zacatek je %s (%s, %s).",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs),
		)
	default:
		rep.Confidence = "low"
		rep.SummaryEN = fmt.Sprintf(
			"Only %s (%s, %s) appeared in the window; no upstream cause was recorded.",
			layerLabelEN[lead.Layer], lead.Title, formatOffset(lead.DeltaSecs),
		)
		rep.SummaryCS = fmt.Sprintf(
			"V okne se objevila pouze %s (%s, %s); zadna predchazejici pricina nebyla zaznamenana.",
			layerLabelCS[lead.Layer], lead.Title, formatOffsetCS(lead.DeltaSecs),
		)
	}
	return rep
}
