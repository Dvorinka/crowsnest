// Package grafana imports Grafana dashboard JSON into crowsnest dashboard
// definitions. Supported Prometheus panels become regular panels; unsupported
// panels become note panels that keep their original JSON.
package grafana

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/prometheus/prometheus/promql/parser"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type rawDashboard struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Templating  struct {
		List []rawVariable `json:"list"`
	} `json:"templating"`
	Panels []rawPanel `json:"panels"`
}

type rawVariable struct {
	Name    string          `json:"name"`
	Type    string          `json:"type"`
	Label   string          `json:"label"`
	Query   json.RawMessage `json:"query"`
	Options json.RawMessage `json:"options"`
	Current struct {
		Value json.RawMessage `json:"value"`
	} `json:"current"`
}

type rawPanel struct {
	ID          int    `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	GridPos     *struct {
		X int `json:"x"`
		Y int `json:"y"`
		W int `json:"w"`
		H int `json:"h"`
	} `json:"gridPos"`
	Targets []struct {
		Expr string `json:"expr"`
	} `json:"targets"`
	Options     json.RawMessage `json:"options"`
	FieldConfig struct {
		Defaults struct {
			Unit       string `json:"unit"`
			Thresholds struct {
				Steps []struct {
					Value *float64 `json:"value"`
					Color string   `json:"color"`
				} `json:"steps"`
			} `json:"thresholds"`
		} `json:"defaults"`
	} `json:"fieldConfig"`
	Panels []rawPanel `json:"panels"`
}

var supportedKinds = map[string]string{
	"timeseries": "line",
	"graph":      "line",
	"stat":       "stat",
	"gauge":      "gauge",
	"bargauge":   "bars",
	"table":      "table",
	"heatmap":    "heatmap",
	"text":       "text",
}

// Parse decodes one Grafana dashboard export, API wrapper, array of dashboards
// or folder export map into normalized dashboard inputs plus warning notes.
func Parse(raw []byte) ([]store.DashboardInput, []string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil, errors.New("grafana: empty dashboard JSON")
	}
	if len(raw) > 8<<20 {
		return nil, nil, errors.New("grafana: dashboard JSON exceeds 8 MiB")
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, nil, fmt.Errorf("grafana: invalid JSON: %w", err)
	}
	dashboards, notes, err := collectDashboards(root)
	if err != nil {
		return nil, notes, err
	}
	if len(dashboards) == 0 {
		return nil, notes, errors.New("grafana: no dashboard with panels was found")
	}
	return dashboards, notes, nil
}

func collectDashboards(root any) ([]store.DashboardInput, []string, error) {
	var out []store.DashboardInput
	var notes []string
	switch v := root.(type) {
	case []any:
		for _, item := range v {
			inner, n, err := collectDashboards(item)
			if err != nil {
				return out, append(notes, n...), err
			}
			out = append(out, inner...)
			notes = append(notes, n...)
		}
	case map[string]any:
		if inner, ok := v["dashboard"]; ok {
			raw, err := json.Marshal(inner)
			if err != nil {
				return nil, nil, err
			}
			var d rawDashboard
			if err := json.Unmarshal(raw, &d); err != nil {
				return nil, nil, fmt.Errorf("grafana: dashboard wrapper is invalid: %w", err)
			}
			one, oneNotes, err := convertDashboard(d)
			if err != nil {
				return nil, oneNotes, err
			}
			out = append(out, one)
			notes = append(notes, oneNotes...)
			return out, notes, nil
		}
		if _, hasPanels := v["panels"]; hasPanels {
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, nil, err
			}
			var d rawDashboard
			if err := json.Unmarshal(raw, &d); err != nil {
				return nil, nil, fmt.Errorf("grafana: dashboard is invalid: %w", err)
			}
			one, oneNotes, err := convertDashboard(d)
			if err != nil {
				return nil, oneNotes, err
			}
			out = append(out, one)
			notes = append(notes, oneNotes...)
			return out, notes, nil
		}
		// Folder export keyed by dashboard name or uid.
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := v[k]
			m, ok := child.(map[string]any)
			if !ok {
				continue
			}
			if _, ok := m["panels"]; !ok {
				continue
			}
			raw, err := json.Marshal(m)
			if err != nil {
				return nil, nil, err
			}
			var d rawDashboard
			if err := json.Unmarshal(raw, &d); err != nil {
				continue
			}
			if d.Title == "" {
				d.Title = k
			}
			one, oneNotes, err := convertDashboard(d)
			if err != nil {
				return nil, oneNotes, err
			}
			out = append(out, one)
			notes = append(notes, oneNotes...)
		}
	default:
		return nil, nil, errors.New("grafana: expected a dashboard object or export")
	}
	return out, notes, nil
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func convertDashboard(d rawDashboard) (store.DashboardInput, []string, error) {
	notes := []string{}
	name := truncateRunes(d.Title, 120)
	if name == "" {
		name = "Grafana import"
	}
	input := store.DashboardInput{
		Name:        name,
		Description: truncateRunes(d.Description, 500),
		Tags:        []string{},
		Variables:   []store.DashboardVariable{},
		Panels:      []store.PanelInput{},
	}
	for _, tag := range d.Tags {
		if tag = truncateRunes(tag, 50); tag != "" {
			input.Tags = append(input.Tags, tag)
		}
	}
	for _, v := range d.Templating.List {
		converted, ok, note := convertVariable(v)
		if note != "" {
			notes = append(notes, note)
		}
		if ok {
			input.Variables = append(input.Variables, converted)
		}
	}
	cursorY := 0
	var walk func(panels []rawPanel, section string)
	walk = func(panels []rawPanel, section string) {
		for _, rp := range panels {
			if strings.EqualFold(rp.Type, "row") {
				y := cursorY
				if rp.GridPos != nil {
					y = max(0, rp.GridPos.Y)
				}
				input.Panels = append(input.Panels, store.PanelInput{
					Title: nonEmptyTitle(rp.Title, "Section"), Kind: "section",
					X: 0, Y: y, W: 12, H: 2, Options: json.RawMessage(`{}`),
				})
				cursorY = y + 2
				if len(rp.Panels) > 0 {
					walk(rp.Panels, truncateRunes(rp.Title, 120))
				}
				continue
			}
			panel, note := convertPanel(rp, section, &cursorY)
			if note != "" {
				notes = append(notes, note)
			}
			input.Panels = append(input.Panels, panel)
		}
	}
	walk(d.Panels, "")
	if len(input.Panels) == 0 {
		return store.DashboardInput{}, notes, errors.New("grafana: dashboard has no panels")
	}
	normalized, err := store.ValidateDashboardInput(input)
	if err != nil {
		return store.DashboardInput{}, notes, fmt.Errorf("grafana: dashboard %q did not validate: %w", name, err)
	}
	return normalized, notes, nil
}

func convertVariable(v rawVariable) (store.DashboardVariable, bool, string) {
	name := strings.TrimSpace(v.Name)
	if name == "" {
		return store.DashboardVariable{}, false, "Skipped a Grafana variable without a name."
	}
	label := truncateRunes(v.Label, 100)
	switch strings.ToLower(strings.TrimSpace(v.Type)) {
	case "query":
		q := variableQueryText(v.Query)
		if q == "" || !strings.HasPrefix(q, "label_values(") {
			return store.DashboardVariable{}, false, fmt.Sprintf("Variable %s: unsupported query type, skipped.", name)
		}
		return store.DashboardVariable{Name: name, Type: "query", Label: label, Query: q, Default: variableCurrentString(v.Current.Value)}, true, ""
	case "custom":
		opts := variableOptions(v.Options)
		if len(opts) == 0 {
			for _, part := range strings.Split(variableQueryText(v.Query), ",") {
				if part = strings.TrimSpace(part); part != "" {
					opts = append(opts, part)
				}
			}
		}
		if len(opts) == 0 {
			return store.DashboardVariable{}, false, fmt.Sprintf("Variable %s: no options found, skipped.", name)
		}
		return store.DashboardVariable{Name: name, Type: "custom", Label: label, Options: opts, Default: variableCurrentString(v.Current.Value)}, true, ""
	case "interval":
		opts := []string{}
		for _, part := range strings.Split(variableQueryText(v.Query), ",") {
			if part = strings.TrimSpace(part); part != "" {
				opts = append(opts, part)
			}
		}
		if len(opts) == 0 {
			opts = variableOptions(v.Options)
		}
		if len(opts) == 0 {
			opts = []string{"1m", "5m", "10m", "30m"}
		}
		return store.DashboardVariable{Name: name, Type: "interval", Label: label, Options: opts, Default: variableCurrentString(v.Current.Value)}, true, ""
	case "constant":
		value := variableCurrentString(v.Current.Value)
		if value == "" {
			value = variableQueryText(v.Query)
		}
		if value == "" {
			return store.DashboardVariable{}, false, fmt.Sprintf("Variable %s: constant has no value, skipped.", name)
		}
		return store.DashboardVariable{Name: name, Type: "constant", Label: label, Default: value}, true, ""
	default:
		return store.DashboardVariable{}, false, fmt.Sprintf("Variable %s: Grafana type %q is not supported, skipped.", name, v.Type)
	}
}

func variableCurrentString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return truncateRunes(s, 200)
	}
	var arr []any
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return truncateRunes(fmt.Sprint(arr[0]), 200)
	}
	return ""
}

func variableQueryText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.Query)
	}
	return ""
}

func variableOptions(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var items []struct {
		Value any `json:"value"`
		Text  any `json:"text"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	out := []string{}
	for _, item := range items {
		v := item.Value
		if v == nil {
			v = item.Text
		}
		if s := truncateRunes(fmt.Sprint(v), 100); s != "" && s != "<nil>" {
			out = append(out, s)
		}
	}
	return out
}

func nonEmptyTitle(title, fallback string) string {
	title = truncateRunes(title, 200)
	if title == "" {
		return fallback
	}
	return title
}

func convertPanel(rp rawPanel, section string, cursorY *int) (store.PanelInput, string) {
	title := nonEmptyTitle(rp.Title, "Panel")
	if section != "" {
		title = truncateRunes(section+": "+title, 200)
	}
	x, y, w, h := 0, *cursorY, 12, 6
	if rp.GridPos != nil {
		gx, gy, gw, gh := rp.GridPos.X, rp.GridPos.Y, rp.GridPos.W, rp.GridPos.H
		if gx < 0 {
			gx = 0
		}
		if gx > 23 {
			gx = 23
		}
		if gw < 1 {
			gw = 1
		}
		if gw > 24 {
			gw = 24
		}
		x = gx / 2
		w = (gw + 1) / 2
		y = max(0, gy)
		h = gh
	}
	if x > 11 {
		x = 11
	}
	if w < 1 {
		w = 1
	}
	if x+w > 12 {
		w = 12 - x
	}
	if h < 1 {
		h = 1
	}
	if h > 48 {
		h = 48
	}
	if y+h > *cursorY {
		*cursorY = y + h
	}

	options := map[string]any{}
	if len(rp.FieldConfig.Defaults.Thresholds.Steps) > 0 {
		thresholds := []map[string]any{}
		for _, step := range rp.FieldConfig.Defaults.Thresholds.Steps {
			if step.Value == nil {
				continue
			}
			thresholds = append(thresholds, map[string]any{"value": *step.Value, "color": step.Color})
		}
		if len(thresholds) > 0 {
			options["thresholds"] = thresholds
		}
	}
	unit := strings.TrimSpace(rp.FieldConfig.Defaults.Unit)
	if unit == "none" {
		unit = ""
	}

	panelType := strings.ToLower(strings.TrimSpace(rp.Type))
	if panelType == "text" {
		text := ""
		if len(rp.Options) > 0 {
			var opts struct {
				Content string `json:"content"`
				Text    string `json:"text"`
				Mode    string `json:"mode"`
			}
			_ = json.Unmarshal(rp.Options, &opts)
			text = opts.Content
			if text == "" {
				text = opts.Text
			}
		}
		options["text"] = text
		raw, _ := json.Marshal(options)
		return store.PanelInput{
			Title: title, Kind: "text", Description: truncateRunes(rp.Description, 500),
			X: x, Y: y, W: w, H: h, Options: raw,
		}, ""
	}

	kind, supported := supportedKinds[panelType]
	expr := ""
	for _, target := range rp.Targets {
		if strings.TrimSpace(target.Expr) != "" {
			expr = strings.TrimSpace(target.Expr)
			break
		}
	}
	note := ""
	if supported && expr != "" {
		if _, err := parser.NewParser(parser.Options{}).ParseExpr(expr); err != nil {
			supported = false
			note = fmt.Sprintf("Panel %q: PromQL did not parse, imported as a note with the original JSON.", title)
		}
	}
	if supported && expr != "" {
		if kind == "line" {
			if len(rp.Options) > 0 {
				var opts struct {
					FillOpacity float64 `json:"fillOpacity"`
					DrawStyle   string  `json:"drawStyle"`
				}
				_ = json.Unmarshal(rp.Options, &opts)
				if opts.DrawStyle == "bars" {
					kind = "bars"
				} else if opts.FillOpacity > 0 {
					kind = "area"
				}
			}
		}
		raw, _ := json.Marshal(options)
		return store.PanelInput{
			Title: title, Kind: kind, Query: expr, Unit: truncateRunes(unit, 40),
			Description: truncateRunes(rp.Description, 500),
			X:           x, Y: y, W: w, H: h, Options: raw,
		}, ""
	}
	original := map[string]any{}
	rawPanel, _ := json.Marshal(rp)
	_ = json.Unmarshal(rawPanel, &original)
	options["original"] = original
	if note == "" {
		if supported {
			note = fmt.Sprintf("Panel %q: no Prometheus query target, imported as a note with the original JSON.", title)
		} else {
			note = fmt.Sprintf("Panel %q: unsupported Grafana panel type %q, imported as a note with the original JSON.", title, rp.Type)
		}
	}
	raw, _ := json.Marshal(options)
	return store.PanelInput{
		Title: title, Kind: "note", Description: truncateRunes(rp.Description, 500),
		X: x, Y: y, W: w, H: h, Options: raw,
	}, note
}
