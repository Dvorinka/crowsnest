package store

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func assertModuleDefaults(t *testing.T, modules []ProjectModule, wantRetention int) {
	t.Helper()
	if len(modules) != 12 {
		t.Fatalf("module rows = %d, want 12", len(modules))
	}
	enabled := map[string]bool{}
	for _, m := range modules {
		enabled[m.Module] = m.Enabled
		if m.RetentionDays == nil || *m.RetentionDays != wantRetention {
			t.Errorf("module %s retention = %v, want %d", m.Module, m.RetentionDays, wantRetention)
		}
	}
	for _, core := range []string{"uptime", "domains", "status_pages"} {
		if !enabled[core] {
			t.Errorf("core module %s is disabled by default", core)
		}
	}
	for _, optional := range []string{"hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"} {
		if enabled[optional] {
			t.Errorf("optional module %s is enabled by default", optional)
		}
	}
}

func TestModuleDefaultsFreshInstallAndNewProject(t *testing.T) {
	pool := testdb.New(t)
	t.Cleanup(func() { pool.Close() })
	s := New(pool)
	ctx := context.Background()

	fresh, err := s.ListProjectModules(ctx)
	if err != nil {
		t.Fatalf("list fresh modules: %v", err)
	}
	if len(fresh) != 12 {
		t.Fatalf("fresh module rows = %d, want 12", len(fresh))
	}
	for _, m := range fresh {
		if m.Enabled {
			t.Errorf("fresh install module %s is enabled before setup", m.Module)
		}
	}
	var settingRetention int
	if err := pool.QueryRow(ctx, `SELECT retention_days FROM settings WHERE id = 1`).Scan(&settingRetention); err != nil {
		t.Fatal(err)
	}

	owner, err := s.CreateOwner(ctx, "fresh-owner@example.test", "Fresh Owner", "hash")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	defaultModules, err := s.ForProject(DefaultProjectID).ListProjectModules(ctx)
	if err != nil {
		t.Fatalf("list default project modules: %v", err)
	}
	assertModuleDefaults(t, defaultModules, settingRetention)

	project, err := s.CreateProject(ctx, owner.ID, DefaultWorkspaceID, "Second Project", "second-project")
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	newModules, err := s.ForProject(project.ID).ListProjectModules(ctx)
	if err != nil {
		t.Fatalf("list new project modules: %v", err)
	}
	assertModuleDefaults(t, newModules, settingRetention)
}
