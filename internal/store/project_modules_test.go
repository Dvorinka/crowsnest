package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestProjectModulesCRUD(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.New(t))

	modules, err := s.ListProjectModules(ctx)
	if err != nil {
		t.Fatalf("list modules: %v", err)
	}
	if len(modules) != 11 {
		t.Fatalf("expected 11 modules, got %d", len(modules))
	}
	byModule := map[string]ProjectModule{}
	for _, m := range modules {
		byModule[m.Module] = m
	}
	if byModule["domains"].Enabled {
		t.Error("domains module should be disabled by default on empty DB")
	}
	if byModule["uptime"].Enabled {
		t.Error("uptime module should be disabled by default on empty DB")
	}
	if byModule["hosts"].Enabled {
		t.Error("hosts module should be disabled by default")
	}
	for mod, m := range byModule {
		if m.ProjectID != DefaultProjectID {
			t.Errorf("%s project_id = %q, want %q", mod, m.ProjectID, DefaultProjectID)
		}
		if m.RetentionDays == nil || *m.RetentionDays < 1 || *m.RetentionDays > 3650 {
			t.Errorf("%s retention_days = %v, want 1..3650", mod, m.RetentionDays)
		}
		settings := map[string]any{}
		if err := json.Unmarshal(m.Settings, &settings); err != nil {
			t.Errorf("%s settings not valid JSON object: %v", mod, err)
		}
	}

	m, err := s.ProjectModuleByModule(ctx, "uptime")
	if err != nil {
		t.Fatalf("get uptime module: %v", err)
	}
	if m.Module != "uptime" {
		t.Errorf("module = %q, want uptime", m.Module)
	}

	enabled := true
	settings := json.RawMessage(`{"probeRegions":["eu-west"]}`)
	retention := 30
	updated, err := s.UpdateProjectModule(ctx, "uptime", &enabled, settings, &retention)
	if err != nil {
		t.Fatalf("update uptime module: %v", err)
	}
	if !updated.Enabled {
		t.Error("uptime module should be enabled after update")
	}
	if updated.RetentionDays == nil || *updated.RetentionDays != 30 {
		t.Errorf("retention_days = %v, want 30", updated.RetentionDays)
	}
	settingsOut := map[string]any{}
	if err := json.Unmarshal(updated.Settings, &settingsOut); err != nil {
		t.Fatalf("settings not valid JSON: %v", err)
	}
	regions, ok := settingsOut["probeRegions"].([]any)
	if !ok || len(regions) != 1 || regions[0] != "eu-west" {
		t.Errorf("settings probeRegions = %v, want [eu-west]", settingsOut["probeRegions"])
	}

	got, err := s.ProjectModuleByModule(ctx, "uptime")
	if err != nil {
		t.Fatalf("get uptime after update: %v", err)
	}
	if !got.Enabled || got.RetentionDays == nil || *got.RetentionDays != 30 {
		t.Error("uptime module update not persisted")
	}
}

func TestProjectModuleByModuleNotFound(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.New(t))
	_, err := s.ProjectModuleByModule(ctx, "nonexistent")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestProjectsWithModuleEnabled(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.New(t))

	projects, err := s.ProjectsWithModuleEnabled(ctx, "traces")
	if err != nil {
		t.Fatalf("list disabled trace projects: %v", err)
	}
	if len(projects) != 0 {
		t.Fatalf("expected 0 projects with traces enabled, got %d", len(projects))
	}

	on := true
	if _, err := s.UpdateProjectModule(ctx, "traces", &on, nil, nil); err != nil {
		t.Fatalf("enable traces: %v", err)
	}
	projects, err = s.ProjectsWithModuleEnabled(ctx, "traces")
	if err != nil {
		t.Fatalf("list enabled trace projects: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != DefaultProjectID {
		t.Fatalf("expected [%s], got %+v", DefaultProjectID, projects)
	}
}
