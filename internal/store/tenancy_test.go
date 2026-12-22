package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestRequireProjectDoesNotUseLegacyFallback(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_default', 'Other', 'other');
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id)
		VALUES
			('dom_default', 'default.example', 'default.example', 'default.example', 'token-a', 'proj_default'),
			('dom_other', 'other.example', 'other.example', 'other.example', 'token-b', 'proj_other')`); err != nil {
		t.Fatal(err)
	}

	legacy := New(pool)
	domains, err := legacy.ListDomains(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "dom_default" {
		t.Fatalf("legacy domains = %+v, want only the default project", domains)
	}

	scoped := New(pool).RequireProject()
	if _, err := scoped.ListDomains(context.Background(), false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing project error = %v, want ErrInvalid", err)
	}
	otherCtx := WithProject(context.Background(), "proj_other")
	domains, err = scoped.ListDomains(otherCtx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(domains) != 1 || domains[0].ID != "dom_other" {
		t.Fatalf("other-project domains = %+v, want only dom_other", domains)
	}
}

func TestProjectScopedChildWritesRejectOtherProject(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_default', 'Other', 'other');
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id)
		VALUES
			('dom_default', 'default.example', 'default.example', 'default.example', 'token-a', 'proj_default'),
			('dom_other', 'other.example', 'other.example', 'other.example', 'token-b', 'proj_other');
		INSERT INTO monitors (id, name, type, target, interval_seconds, timeout_seconds, project_id)
		VALUES ('mon_other', 'Other', 'http', 'https://other.example', 60, 5, 'proj_other')`); err != nil {
		t.Fatal(err)
	}
	st := New(pool).ForProject(DefaultProjectID)
	otherDomain := "dom_other"
	otherMonitor := "mon_other"
	checks := []struct {
		name string
		call func() error
	}{
		{"snapshot", func() error {
			_, err := st.InsertSnapshot(ctx, otherDomain, "dns", "confirmed", json.RawMessage(`{}`), "hash", "")
			return err
		}},
		{"change", func() error {
			return st.AddDomainChange(ctx, otherDomain, "dns", "records.A", nil, nil)
		}},
		{"subdomain", func() error {
			_, err := st.UpsertSubdomain(ctx, otherDomain, "www.other.example", "dns", "")
			return err
		}},
		{"screenshot", func() error {
			_, err := st.InsertScreenshot(ctx, otherDomain, "https://other.example", []byte{0}, 1, 1)
			return err
		}},
		{"schedule", func() error { return st.ScheduleDomainNow(ctx, otherDomain) }},
		{"monitor", func() error {
			_, err := st.CreateMonitor(ctx, Monitor{Name: "Bad", Type: "http", Target: "https://other.example", DomainID: &otherDomain, IntervalSeconds: 60, TimeoutSeconds: 5})
			return err
		}},
		{"check", func() error {
			_, err := st.InsertCheckResult(ctx, CheckResult{MonitorID: otherMonitor, Status: "up"})
			return err
		}},
		{"rollup", func() error {
			return st.AddCheckRollup(ctx, CheckResult{MonitorID: otherMonitor, Status: "up"})
		}},
		{"incident", func() error {
			_, err := st.OpenIncident(ctx, otherMonitor, "Bad", "Bad")
			return err
		}},
		{"resolve incident", func() error { return st.ResolveIncident(ctx, otherMonitor, "Bad") }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if err := check.call(); !errors.Is(err, ErrNotFound) {
				t.Fatalf("error = %v, want ErrNotFound", err)
			}
		})
	}
	for _, query := range []string{
		`SELECT count(*) FROM domain_snapshots WHERE domain_id = 'dom_other'`,
		`SELECT count(*) FROM domain_changes WHERE domain_id = 'dom_other'`,
		`SELECT count(*) FROM subdomains WHERE domain_id = 'dom_other'`,
		`SELECT count(*) FROM screenshots WHERE domain_id = 'dom_other'`,
		`SELECT count(*) FROM monitors WHERE name = 'Bad'`,
		`SELECT count(*) FROM check_results WHERE monitor_id = 'mon_other'`,
		`SELECT count(*) FROM check_rollups WHERE monitor_id = 'mon_other'`,
		`SELECT count(*) FROM incidents WHERE monitor_id = 'mon_other'`,
	} {
		var count int
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("%s returned %d rows, want zero", query, count)
		}
	}
}

func TestResolveProjectRequiresSelectionWhenAmbiguous(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES
			('ws_a', 'Workspace A', 'workspace-a'),
			('ws_b', 'Workspace B', 'workspace-b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES
			('proj_a', 'ws_a', 'Project A', 'project-a'),
			('proj_a_two', 'ws_a', 'Project A two', 'project-a-two'),
			('proj_b', 'ws_b', 'Project B', 'project-b');
		INSERT INTO users (id, email, name, password_hash, role) VALUES
			('usr_multi', 'multi@example.test', 'Multi', 'hash', 'viewer');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES
			('ws_a', 'usr_multi', 'member'),
			('ws_b', 'usr_multi', 'member')`); err != nil {
		t.Fatal(err)
	}
	st := New(pool)
	u := User{ID: "usr_multi"}
	if _, err := st.ResolveProject(ctx, u, "", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ambiguous selection error = %v, want ErrInvalid", err)
	}
	if _, err := st.ResolveProject(ctx, u, "", &APIKey{WorkspaceID: "ws_a", UserID: u.ID}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ambiguous workspace-key selection error = %v, want ErrInvalid", err)
	}
	project, err := st.ResolveProject(ctx, u, "proj_b", nil)
	if err != nil || project.ID != "proj_b" || project.WorkspaceID != "ws_b" {
		t.Fatalf("explicit selection = %+v, %v; want proj_b/ws_b", project, err)
	}
	if _, err := st.ResolveProject(ctx, u, "proj_b", &APIKey{WorkspaceID: "ws_a", UserID: u.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("workspace key crossed workspace: %v, want ErrNotFound", err)
	}
	u.LastProjectID = "proj_b"
	project, err = st.ResolveProject(ctx, u, "", nil)
	if err != nil || project.ID != "proj_b" {
		t.Fatalf("last-project selection = %+v, %v; want proj_b", project, err)
	}
}

func TestMonitorTagGroupCRUDIsProjectScoped(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES
			('proj_a', 'ws_default', 'Project A', 'project-a'),
			('proj_b', 'ws_default', 'Project B', 'project-b');
		INSERT INTO monitor_tags (id, source, source_id, name, color, project_id) VALUES
			('tag_a', 'uptime-kuma', '41', 'prod', 'blue', 'proj_a'),
			('tag_b', 'uptime-kuma', '42', 'prod', 'blue', 'proj_b');
		INSERT INTO monitor_groups (id, source, source_id, name, public, active, weight, status_page_id, project_id) VALUES
			('grp_a', 'uptime-kuma', 'g1', 'Core', true, true, 1, NULL, 'proj_a'),
			('grp_b', 'uptime-kuma', 'g2', 'Core', true, true, 1, NULL, 'proj_b');
		INSERT INTO monitors (id, name, type, target, interval_seconds, project_id) VALUES
			('mon_a', 'Monitor A', 'http', 'https://a.example', 60, 'proj_a')`); err != nil {
		t.Fatal(err)
	}

	storeA := New(pool).RequireProject()
	otherCtx := WithProject(context.Background(), "proj_a")
	if tag, err := storeA.MonitorTagByID(otherCtx, "tag_a"); err != nil || tag.ProjectID != "proj_a" {
		t.Fatalf("project A tag = %+v, %v; want proj_a", tag, err)
	}
	if _, err := storeA.MonitorTagByID(otherCtx, "tag_b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project tag read error = %v, want ErrNotFound", err)
	}

	storeB := New(pool).RequireProject()
	otherCtxB := WithProject(context.Background(), "proj_b")
	if tag, err := storeB.MonitorTagByID(otherCtxB, "tag_b"); err != nil || tag.ProjectID != "proj_b" {
		t.Fatalf("project B tag = %+v, %v; want proj_b", tag, err)
	}
	if _, err := storeB.MonitorTagByID(otherCtxB, "tag_a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project tag read error = %v, want ErrNotFound", err)
	}

	if _, err := storeA.CreateMonitorTag(context.Background(), MonitorTag{Name: "cross", Color: "red"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("create without project error = %v, want ErrInvalid", err)
	}
	requireProjCtx := WithProject(context.Background(), "proj_a")
	if _, err := storeA.CreateMonitorTag(requireProjCtx, MonitorTag{Name: "cross", Color: "red"}); err != nil {
		t.Fatalf("create project A tag: %v", err)
	}
	tags, err := storeA.ListMonitorTags(requireProjCtx)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tag := range tags {
		names[tag.Name] = true
	}
	if !names["prod"] || !names["cross"] {
		t.Fatalf("project A tags = %v, want prod and cross", names)
	}

	groupCtx := WithProject(context.Background(), "proj_a")
	if _, err := storeA.CreateMonitorGroup(groupCtx, MonitorGroup{Name: "Cross", Public: true, Active: true, Weight: 1}); err != nil {
		t.Fatalf("create project A group: %v", err)
	}
	groups, err := storeA.ListMonitorGroups(groupCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("project A groups = %d, want 2 (Core + Cross)", len(groups))
	}

	linkCtx := WithProject(context.Background(), "proj_a")
	link, err := storeA.UpsertMonitorTagLink(linkCtx, MonitorTagLink{MonitorID: "mon_a", TagID: "tag_a", Value: "yes"})
	if err != nil || link.ProjectID != "proj_a" {
		t.Fatalf("project A link = %+v, %v; want proj_a", link, err)
	}
	links, err := storeA.ListMonitorTagLinks(linkCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 {
		t.Fatalf("project A links = %d, want 1", len(links))
	}
	if err := storeA.DeleteMonitorTagLink(linkCtx, link.ID); err != nil {
		t.Fatal(err)
	}
	links, err = storeA.ListMonitorTagLinks(linkCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Fatalf("project A links after delete = %d, want 0", len(links))
	}
	if _, err := storeA.MonitorTagByID(linkCtx, "tag_a"); err != nil {
		t.Fatal("tag should still exist after link delete")
	}

	// Cross-project tag/group link writes must fail closed.
	if _, err := storeA.UpsertMonitorTagLink(linkCtx, MonitorTagLink{MonitorID: "mon_a", TagID: "tag_b", Value: "cross"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project tag link upsert = %v, want ErrNotFound", err)
	}
	if _, err := storeA.UpsertMonitorGroupLink(linkCtx, MonitorGroupLink{MonitorID: "mon_a", GroupID: "grp_b"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project group link upsert = %v, want ErrNotFound", err)
	}
}

func TestPruneCheckResultsHonorsModuleRetention(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_ret', 'WS Ret', 'ws-ret');
		INSERT INTO project (id, workspace_id, name, slug) VALUES
			('proj_short', 'ws_ret', 'Short', 'short'),
			('proj_long', 'ws_ret', 'Long', 'long');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES
			('proj_short', 'uptime', true, '{}'::jsonb, 5),
			('proj_long', 'uptime', true, '{}'::jsonb, 180);
		UPDATE project_module SET retention_days = 30 WHERE project_id = 'proj_default' AND module = 'uptime';
		INSERT INTO monitors (id, name, type, target, interval_seconds, project_id) VALUES
			('mon_def', 'Def', 'http', 'https://def.example', 60, 'proj_default'),
			('mon_short', 'Short', 'http', 'https://short.example', 60, 'proj_short'),
			('mon_long', 'Long', 'http', 'https://long.example', 60, 'proj_long');
		INSERT INTO check_results (monitor_id, status, created_at, project_id) VALUES
			('mon_def', 'up', now() - interval '10 days', 'proj_default'),
			('mon_short', 'up', now() - interval '10 days', 'proj_short'),
			('mon_long', 'up', now() - interval '100 days', 'proj_long')`); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).PruneCheckResultsByModule(ctx, 90); err != nil {
		t.Fatal(err)
	}
	var defCount, shortCount, longCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = 'mon_def'`).Scan(&defCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = 'mon_short'`).Scan(&shortCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = 'mon_long'`).Scan(&longCount); err != nil {
		t.Fatal(err)
	}
	if defCount != 1 || shortCount != 0 || longCount != 1 {
		t.Fatalf("retention prune kept def=%d short=%d long=%d, want def=1 short=0 long=1", defCount, shortCount, longCount)
	}
}

func TestProbesAreWorkspaceScoped(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES
			('ws_a', 'Workspace A', 'workspace-a'),
			('ws_b', 'Workspace B', 'workspace-b');
		INSERT INTO probes (id, region, workspace_id) VALUES
			('probe_a', 'eu-west', 'ws_a'),
			('probe_b', 'eu-central', 'ws_b')`); err != nil {
		t.Fatal(err)
	}

	wsA := New(pool).ForWorkspace("ws_a")
	wsACtx := WithWorkspace(context.Background(), "ws_a")
	probes, err := wsA.ListProbes(wsACtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(probes) != 1 || probes[0].ID != "probe_a" || probes[0].WorkspaceID != "ws_a" {
		t.Fatalf("workspace A probes = %+v, want probe_a/ws_a", probes)
	}
	if err := wsA.DeleteProbe(wsACtx, "probe_b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace probe delete error = %v, want ErrNotFound", err)
	}

	wsB := New(pool).ForWorkspace("ws_b")
	wsBCtx := WithWorkspace(context.Background(), "ws_b")
	probes, err = wsB.ListProbes(wsBCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(probes) != 1 || probes[0].ID != "probe_b" {
		t.Fatalf("workspace B probes = %+v, want probe_b", probes)
	}
	if _, err := wsB.UpsertProbe(context.Background(), "probe_new", "us-east"); err != nil {
		t.Fatalf("upsert probe without workspace: %v", err)
	}
}

func TestPruneEventsByModule(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_short', 'ws_default', 'Short', 'short'), ('proj_long', 'ws_default', 'Long', 'long');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_short', 'analytics', true, '{}', 7), ('proj_long', 'analytics', true, '{}', 30);
		INSERT INTO app_events (dedupe_scope, ts, name, distinct_id, props, source, project_id)
		VALUES
			('s1', now() - interval '10 days', 'ping', 'u1', '{}', 'http', 'proj_short'),
			('s2', now() - interval '10 days', 'ping', 'u2', '{}', 'http', 'proj_long');
	`); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).PruneEventsByModule(ctx, 14); err != nil {
		t.Fatal(err)
	}
	var shortLeft, longLeft int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_events WHERE project_id = 'proj_short'`).Scan(&shortLeft); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_events WHERE project_id = 'proj_long'`).Scan(&longLeft); err != nil {
		t.Fatal(err)
	}
	if shortLeft != 0 || longLeft != 1 {
		t.Fatalf("retention left short=%d long=%d, want 0/1", shortLeft, longLeft)
	}
}
