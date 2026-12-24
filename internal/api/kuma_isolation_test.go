package api

import (
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestImportKumaSQLiteLeavesOtherProjectUnchanged(t *testing.T) {
	pool, base, _, _ := newTenancyIsolationServer(t)
	stB := base.ForProject("proj_b").ForWorkspace("ws_b")
	ctxB := store.WithProject(store.WithWorkspace(t.Context(), "ws_b"), "proj_b")
	queue := jobs.NewQueue(pool)

	// Project A's monitor and both projects' pre-import rows are the controls.
	var beforeName, beforeTarget, beforeStatus string
	if err := pool.QueryRow(t.Context(), `SELECT name, target, status FROM monitors WHERE id = 'mon_a'`).Scan(&beforeName, &beforeTarget, &beforeStatus); err != nil {
		t.Fatal(err)
	}
	var beforeBName, beforeBTarget, beforeBStatus string
	if err := pool.QueryRow(t.Context(), `SELECT name, target, status FROM monitors WHERE id = 'mon_b'`).Scan(&beforeBName, &beforeBTarget, &beforeBStatus); err != nil {
		t.Fatal(err)
	}
	scopedCounts := []struct {
		table, column, value string
	}{
		{"monitors", "project_id", "proj_default"},
		{"check_results", "project_id", "proj_default"},
		{"check_rollups", "project_id", "proj_default"},
		{"notification_channels", "workspace_id", "ws_default"},
		{"notification_rules", "workspace_id", "ws_default"},
	}
	beforeACounts := map[string]int{}
	for _, item := range scopedCounts {
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM `+item.table+` WHERE `+item.column+` = $1`, item.value).Scan(&count); err != nil {
			t.Fatalf("count %s in %s: %v", item.table, item.value, err)
		}
		beforeACounts[item.table] = count
	}

	result, err := ImportKumaSQLite(ctxB, stB, queue, makeKumaSQLite(t), false)
	if err != nil {
		t.Fatalf("import into project b: %v", err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 1 {
		t.Fatalf("import result = imported %d skipped %d, want 2 and 1", len(result.Imported), len(result.Skipped))
	}
	for _, item := range result.Imported {
		if item.Monitor.ProjectID != "proj_b" {
			t.Errorf("imported monitor %q project = %q, want proj_b", item.Monitor.Name, item.Monitor.ProjectID)
		}
	}

	// Project B gains the two monitors; its existing monitor stays.
	var monitorsB int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM monitors WHERE project_id = 'proj_b'`).Scan(&monitorsB); err != nil {
		t.Fatal(err)
	}
	if monitorsB != 3 {
		t.Errorf("project b monitor count = %d, want 3", monitorsB)
	}
	var nameB, targetB, statusB string
	if err := pool.QueryRow(t.Context(), `SELECT name, target, status FROM monitors WHERE id = 'mon_b'`).Scan(&nameB, &targetB, &statusB); err != nil {
		t.Fatal(err)
	}
	if nameB != beforeBName || targetB != beforeBTarget || statusB != beforeBStatus {
		t.Errorf("existing project b monitor changed: before=%s/%s/%s after=%s/%s/%s", beforeBName, beforeBTarget, beforeBStatus, nameB, targetB, statusB)
	}
	var jobsB int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM jobs WHERE workspace_id = 'ws_b' AND kind = 'monitor.check' AND payload->>'project_id' = 'proj_b'`).Scan(&jobsB); err != nil {
		t.Fatal(err)
	}
	if jobsB != 1 {
		t.Errorf("project b monitor.check jobs = %d, want 1", jobsB)
	}

	// Project A is untouched by the import into project B.
	var afterName, afterTarget, afterStatus string
	if err := pool.QueryRow(t.Context(), `SELECT name, target, status FROM monitors WHERE id = 'mon_a'`).Scan(&afterName, &afterTarget, &afterStatus); err != nil {
		t.Fatal(err)
	}
	if afterName != beforeName || afterTarget != beforeTarget || afterStatus != beforeStatus {
		t.Errorf("project a monitor changed: before=%s/%s/%s after=%s/%s/%s", beforeName, beforeTarget, beforeStatus, afterName, afterTarget, afterStatus)
	}
	for _, item := range scopedCounts {
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM `+item.table+` WHERE `+item.column+` = $1`, item.value).Scan(&count); err != nil {
			t.Fatalf("count %s in %s after import: %v", item.table, item.value, err)
		}
		if count != beforeACounts[item.table] {
			t.Errorf("%s count in %s = %d, want unchanged %d", item.table, item.value, count, beforeACounts[item.table])
		}
	}
	var jobsA int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM jobs WHERE workspace_id = 'ws_default'`).Scan(&jobsA); err != nil {
		t.Fatal(err)
	}
	if jobsA != 0 {
		t.Errorf("workspace a gained %d jobs from project b import", jobsA)
	}
}
