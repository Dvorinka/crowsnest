package grafana

import (
	"strings"
	"testing"
)

const fixture = `{
  "dashboard": {
    "title": "Node overview",
    "description": "Imported from Grafana",
    "tags": ["node", "prod"],
    "templating": {"list": [
      {"name": "instance", "type": "query", "label": "Instance", "query": {"query": "label_values(node_uname_info, instance)"}, "current": {"value": "web-1"}},
      {"name": "step", "type": "interval", "query": "1m,5m,15m", "current": {"value": "5m"}},
      {"name": "env", "type": "custom", "query": "prod,staging", "current": {"value": "prod"}},
      {"name": "cluster", "type": "constant", "query": "pve"},
      {"name": "ds", "type": "datasource", "query": "prometheus"}
    ]},
    "panels": [
      {"type": "row", "title": "CPU", "gridPos": {"x": 0, "y": 0, "w": 24, "h": 1}, "panels": [
        {"type": "timeseries", "title": "CPU", "gridPos": {"x": 0, "y": 1, "w": 12, "h": 8},
         "targets": [{"expr": "100 - avg(rate(node_cpu_seconds_total{mode=\"idle\", instance=\"$instance\"}[5m])) * 100"}],
         "fieldConfig": {"defaults": {"unit": "percent"}}},
        {"type": "stat", "title": "Cores", "gridPos": {"x": 12, "y": 1, "w": 12, "h": 8},
         "targets": [{"expr": "count(node_cpu_seconds_total{mode=\"idle\"})"}], "options": {"fillOpacity": 10},
         "fieldConfig": {"defaults": {"unit": "none", "thresholds": {"steps": [{"color": "green"}, {"value": 80, "color": "red"}]}}}}
      ]},
      {"type": "worldmap", "title": "Map", "gridPos": {"x": 0, "y": 9, "w": 24, "h": 8},
       "targets": [{"expr": "up"}], "options": {"geo": true}},
      {"type": "text", "title": "Note", "gridPos": {"x": 0, "y": 17, "w": 24, "h": 3}, "options": {"content": "Hello $instance"}},
      {"type": "timeseries", "title": "Broken", "gridPos": {"x": 0, "y": 20, "w": 24, "h": 6}, "targets": [{"expr": "rate("}]}
    ]
  }
}`

func TestParseConvertsSupportedAndNotesUnsupportedPanels(t *testing.T) {
	dashboards, notes, err := Parse([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(dashboards) != 1 {
		t.Fatalf("dashboards = %d", len(dashboards))
	}
	d := dashboards[0]
	if d.Name != "Node overview" || len(d.Variables) != 4 {
		t.Fatalf("dashboard = %+v", d)
	}
	if d.Variables[0].Name != "instance" || d.Variables[0].Type != "query" || d.Variables[0].Query != "label_values(node_uname_info, instance)" || d.Variables[0].Default != "web-1" {
		t.Fatalf("instance variable = %+v", d.Variables[0])
	}
	if d.Variables[1].Type != "interval" || len(d.Variables[1].Options) != 3 || d.Variables[1].Default != "5m" {
		t.Fatalf("interval variable = %+v", d.Variables[1])
	}
	if d.Variables[2].Type != "custom" || len(d.Variables[2].Options) != 2 || d.Variables[2].Default != "prod" {
		t.Fatalf("custom variable = %+v", d.Variables[2])
	}
	if d.Variables[3].Type != "constant" || d.Variables[3].Default != "pve" {
		t.Fatalf("constant variable = %+v", d.Variables[3])
	}
	if len(d.Panels) != 6 {
		t.Fatalf("panels = %d: %+v", len(d.Panels), d.Panels)
	}
	byTitle := map[string]int{}
	for i, p := range d.Panels {
		byTitle[p.Title] = i
		if p.X < 0 || p.X+p.W > 12 || p.Y < 0 || p.H < 1 || len(p.Options) == 0 {
			t.Errorf("panel %q has invalid grid/options: %+v", p.Title, p)
		}
	}
	cpu := d.Panels[byTitle["CPU: CPU"]]
	if cpu.Kind != "line" || cpu.Unit != "percent" || !strings.Contains(cpu.Query, "$instance") {
		t.Fatalf("cpu panel = %+v", cpu)
	}
	cores := d.Panels[byTitle["CPU: Cores"]]
	if cores.Kind != "stat" || cores.Unit != "" || !strings.Contains(string(cores.Options), `"thresholds"`) || strings.Contains(string(cores.Options), `"original"`) {
		t.Fatalf("cores panel = %+v options=%s", cores, cores.Options)
	}
	note := d.Panels[byTitle["Map"]]
	if note.Kind != "note" || note.Query != "" || !strings.Contains(string(note.Options), `"original"`) || !strings.Contains(string(note.Options), `"worldmap"`) {
		t.Fatalf("unsupported panel = %+v options=%s", note, note.Options)
	}
	text := d.Panels[byTitle["Note"]]
	if text.Kind != "text" || !strings.Contains(string(text.Options), "Hello $instance") {
		t.Fatalf("text panel = %+v", text)
	}
	broken := d.Panels[byTitle["Broken"]]
	if broken.Kind != "note" || !strings.Contains(string(broken.Options), `"original"`) {
		t.Fatalf("broken panel = %+v", broken)
	}
	if len(notes) != 3 {
		t.Fatalf("notes = %v", notes)
	}
	joined := strings.Join(notes, "\n")
	for _, want := range []string{"unsupported Grafana panel type", "worldmap", "did not parse", "Grafana type"} {
		if !strings.Contains(joined, want) {
			t.Errorf("notes missing %q: %s", want, joined)
		}
	}
}

func TestParseFolderExportArrayAndRejectsInvalid(t *testing.T) {
	array := `[{"title":"A","panels":[{"type":"stat","title":"One","gridPos":{"x":22,"y":0,"w":4,"h":4},"targets":[{"expr":"up"}]}]},{"title":"B","panels":[{"type":"gauge","title":"Two","targets":[{"expr":"up"}]}]}]`
	dashboards, _, err := Parse([]byte(array))
	if err != nil || len(dashboards) != 2 {
		t.Fatalf("array parse = %+v (%v)", dashboards, err)
	}
	if dashboards[0].Name != "A" || dashboards[0].Panels[0].X+dashboards[0].Panels[0].W > 12 || dashboards[0].Panels[0].X != 11 || dashboards[0].Panels[0].W != 1 {
		t.Fatalf("clamped panel = %+v", dashboards[0].Panels[0])
	}
	// Missing gridPos gets a sequential placement.
	if dashboards[1].Panels[0].X != 0 || dashboards[1].Panels[0].W != 12 || dashboards[1].Panels[0].Y != 0 {
		t.Fatalf("default grid = %+v", dashboards[1].Panels[0])
	}
	folder := `{"dash-one":{"title":"One","panels":[{"type":"table","title":"T","targets":[{"expr":"up"}]}]},"dash-two":{"title":"","panels":[{"type":"text","title":"T2"}]}}`
	dashboards, _, err = Parse([]byte(folder))
	if err != nil || len(dashboards) != 2 || dashboards[0].Name != "One" || dashboards[1].Name != "dash-two" {
		t.Fatalf("folder parse = %+v (%v)", dashboards, err)
	}
	for _, bad := range []string{``, `not json`, `{}`, `{"title":"No panels"}`, `{"panels":[{"type":"text","title":"T","gridPos":{"x":0,"y":0,"w":24,"h":4}}]}`} {
		if _, _, err := Parse([]byte(bad)); err == nil {
			// A text-only dashboard is valid; only the no-panels cases should fail.
			if strings.Contains(bad, `"panels"`) {
				continue
			}
			t.Errorf("invalid input %q accepted", bad)
		}
	}
}
