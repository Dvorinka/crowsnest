package configfile

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func sameDashboardVariables(a, b []store.DashboardVariable) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func samePanel(a store.Panel, b store.PanelInput) bool {
	return a.Title == b.Title && a.Kind == b.Kind && a.Query == b.Query &&
		a.Unit == b.Unit && a.Description == b.Description &&
		a.X == b.X && a.Y == b.Y && a.W == b.W && a.H == b.H &&
		jsonEqual(a.Options, b.Options)
}

func sameDashboardPanels(existing []store.Panel, desired []store.PanelInput) bool {
	if len(existing) != len(desired) {
		return false
	}
	byTitle := map[string]store.Panel{}
	for _, p := range existing {
		if _, dup := byTitle[p.Title]; dup {
			return false
		}
		byTitle[p.Title] = p
	}
	for _, d := range desired {
		cur, ok := byTitle[d.Title]
		if !ok || !samePanel(cur, d) {
			return false
		}
	}
	return true
}

func validateUniquePanelTitles(panels []store.PanelInput) error {
	seen := map[string]bool{}
	for _, p := range panels {
		if seen[p.Title] {
			return fmt.Errorf("panel title %q is duplicated", p.Title)
		}
		seen[p.Title] = true
	}
	return nil
}

func (p *planner) planDashboards(ctx context.Context, specs []DashboardSpec, st *store.Store, summary *Summary) error {
	if len(specs) == 0 {
		return nil
	}
	existing, err := st.ListDashboards(ctx)
	if err != nil {
		return fmt.Errorf("load dashboards: %w", err)
	}
	byName := map[string]store.Dashboard{}
	counts := map[string]int{}
	for _, d := range existing {
		if counts[d.Name] == 0 {
			byName[d.Name] = d
		}
		counts[d.Name]++
	}
	for _, spec := range specs {
		desired, err := dashboardInputFromSpec(spec)
		if err != nil {
			return fmt.Errorf("dashboard %s: %w", spec.Name, err)
		}
		if err := validateUniquePanelTitles(desired.Panels); err != nil {
			return fmt.Errorf("dashboard %s: %w", desired.Name, err)
		}
		if counts[desired.Name] > 1 {
			return fmt.Errorf("dashboard name %q is ambiguous: %d existing dashboards use it", desired.Name, counts[desired.Name])
		}
		current, ok := byName[desired.Name]
		if !ok {
			summary.record("create", "dashboard", desired.Name)
			input := desired
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				if _, err := st.CreateDashboard(ctx, input); err != nil {
					return fmt.Errorf("create dashboard %s: %w", input.Name, err)
				}
				return nil
			}})
			continue
		}
		fieldsSame := current.Description == desired.Description &&
			slices.Equal(current.Tags, desired.Tags) &&
			sameDashboardVariables(current.Variables, desired.Variables)
		panelsSame := sameDashboardPanels(current.Panels, desired.Panels)
		if fieldsSame && panelsSame {
			summary.record("unchanged", "dashboard", desired.Name)
			continue
		}
		summary.record("update", "dashboard", desired.Name)
		dashboardID := current.ID
		oldPanels := append([]store.Panel{}, current.Panels...)
		desc := desired.Description
		tags := append([]string{}, desired.Tags...)
		vars := append([]store.DashboardVariable{}, desired.Variables...)
		panels := append([]store.PanelInput{}, desired.Panels...)
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			name := desired.Name
			if _, err := st.UpdateDashboard(ctx, dashboardID, store.DashboardPatch{
				Name: &name, Description: &desc, Tags: &tags, Variables: &vars,
			}); err != nil {
				return fmt.Errorf("update dashboard %s: %w", desired.Name, err)
			}
			if panelsSame {
				return nil
			}
			for _, panel := range oldPanels {
				if err := st.DeletePanel(ctx, panel.ID); err != nil {
					return fmt.Errorf("replace panel %s on dashboard %s: %w", panel.Title, desired.Name, err)
				}
			}
			for _, panel := range panels {
				if _, err := st.CreatePanel(ctx, dashboardID, panel); err != nil {
					return fmt.Errorf("create panel %s on dashboard %s: %w", panel.Title, desired.Name, err)
				}
			}
			return nil
		}})
	}
	return nil
}

// DashboardSpecFromJSON converts one raw dashboard input into a config spec so
// imported boards can pass through the same validation and apply path.
func DashboardSpecFromJSON(raw []byte) (DashboardSpec, error) {
	var spec DashboardSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return DashboardSpec{}, err
	}
	spec.Name = strings.TrimSpace(spec.Name)
	return spec, nil
}
