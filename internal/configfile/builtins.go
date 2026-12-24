package configfile

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
)

//go:embed builtin/*.yaml
var builtinFS embed.FS

// BuiltinDashboard describes one embedded dashboard shipped with crowsnest.
type BuiltinDashboard struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PanelCount  int    `json:"panelCount"`
}

func builtinDashboardIDs() []string {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil
	}
	ids := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".yaml"))
		}
	}
	sort.Strings(ids)
	return ids
}

// BuiltinDashboardYAML reads one embedded dashboard YAML by id.
func BuiltinDashboardYAML(id string) ([]byte, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, "/\\.") {
		return nil, fmt.Errorf("unknown built-in dashboard %q", id)
	}
	raw, err := builtinFS.ReadFile(path.Join("builtin", id+".yaml"))
	if err != nil {
		return nil, fmt.Errorf("unknown built-in dashboard %q", id)
	}
	return raw, nil
}

// BuiltinFile parses one embedded dashboard YAML through the same validation
// as `crowsnest apply`.
func BuiltinFile(id string) (*File, error) {
	raw, err := BuiltinDashboardYAML(id)
	if err != nil {
		return nil, err
	}
	f, err := Parse(raw, func(string) string { return "" })
	if err != nil {
		return nil, fmt.Errorf("built-in dashboard %s: %w", id, err)
	}
	return f, nil
}

// AllBuiltinDashboardsFile builds one File with every embedded dashboard for
// the apply path.
func AllBuiltinDashboardsFile() (*File, error) {
	out := &File{Version: 1}
	for _, id := range builtinDashboardIDs() {
		f, err := BuiltinFile(id)
		if err != nil {
			return nil, err
		}
		out.Dashboards = append(out.Dashboards, f.Dashboards...)
	}
	if err := validateStatic(out); err != nil {
		return nil, err
	}
	return out, nil
}

// BuiltinDashboardList lists embedded dashboards with panel counts.
func BuiltinDashboardList() ([]BuiltinDashboard, error) {
	ids := builtinDashboardIDs()
	out := make([]BuiltinDashboard, 0, len(ids))
	for _, id := range ids {
		f, err := BuiltinFile(id)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Dashboards {
			out = append(out, BuiltinDashboard{
				ID: id, Name: d.Name, Description: d.Description, PanelCount: len(d.Panels),
			})
		}
	}
	return out, nil
}
