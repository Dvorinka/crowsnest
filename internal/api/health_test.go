package api

import (
	"net/http"
	"testing"
	"time"
)

func TestHealthEndpointProjectScopedAndComplete(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	// Resolve the default project's incident so its monitor is classified on
	// its own, and give both projects a live host and monitor.
	if _, err := pool.Exec(t.Context(), `
		UPDATE incidents SET state = 'resolved', resolved_at = now() WHERE id = 'inc_a';
		UPDATE monitors SET status = 'up', last_check_at = now() WHERE id = 'mon_a';
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES
			('host_health_a', 'proj_default', 'ent_health_a', 'node-a', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now()),
			('host_health_b', 'proj_b', 'ent_health_b', 'node-b', decode('bb', 'hex'), 'cht_bbbbbbbb', 'down', now());
		UPDATE domains SET verified_at = now() WHERE id = 'dom_a';
		INSERT INTO domain_snapshots (domain_id, section, state, data, hash, project_id, fetched_at)
		VALUES
			('dom_a', 'registration', 'confirmed', jsonb_build_object('expiresAt', to_char(now() + interval '60 days', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')), 'h-reg-a', 'proj_default', now()),
			('dom_a', 'tls', 'confirmed', jsonb_build_object('notAfter', to_char(now() + interval '90 days', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')), 'h-tls-a', 'proj_default', now())`); err != nil {
		t.Fatalf("seed health data: %v", err)
	}

	w, body := ts.do(http.MethodGet, "/api/v1/health", "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("default health: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["projectId"] != "proj_default" {
		t.Errorf("projectId = %v, want proj_default", body["projectId"])
	}
	if body["state"] != "calm" {
		t.Errorf("default state = %v (%#v), want calm", body["state"], body["counts"])
	}
	counts, _ := body["counts"].(map[string]any)
	if counts["calm"] != float64(4) || counts["watched"] != float64(4) || counts["unwatched"] != float64(0) {
		t.Errorf("default counts = %#v, want 4 calm and watched", counts)
	}
	for _, key := range []string{"needs", "soon", "stale", "unwatched"} {
		items, ok := body[key].([]any)
		if !ok || len(items) != 0 {
			t.Errorf("%s = %#v, want an empty array", key, body[key])
		}
	}

	// proj_b keeps its own open incident and down host; no default entity leaks.
	w, body = ts.do(http.MethodGet, "/api/v1/health", "", tenancyProjectHeader("proj_b"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("proj_b health: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["projectId"] != "proj_b" {
		t.Errorf("projectId = %v, want proj_b", body["projectId"])
	}
	if body["state"] != "needs" {
		t.Errorf("proj_b state = %v, want needs", body["state"])
	}
	needs, _ := body["needs"].([]any)
	if len(needs) != 2 {
		t.Fatalf("proj_b needs = %#v, want incident and down host", needs)
	}
	reasons := map[string]bool{}
	for _, raw := range needs {
		item := raw.(map[string]any)
		reasons[item["reason"].(string)] = true
		if item["id"] == "incident:inc_a" || item["id"] == "host:host_health_a" {
			t.Errorf("proj_b health leaked default project item %#v", item)
		}
	}
	if !reasons["incident_open"] || !reasons["host_down"] {
		t.Errorf("proj_b need reasons = %#v, want incident_open and host_down", reasons)
	}
	// The needs bucket is ranked: incident before down host.
	if first := needs[0].(map[string]any)["kind"]; first != "incident" {
		t.Errorf("first need kind = %v, want incident", first)
	}
}

func TestHealthEndpointDisabledModulesAreUnwatchedNotHealthy(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES ('host_health_off', 'proj_default', 'ent_health_off', 'node-off', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now());
		UPDATE project_module SET enabled = false
		WHERE project_id = 'proj_default' AND module IN ('uptime', 'domains', 'hosts')`); err != nil {
		t.Fatalf("disable modules: %v", err)
	}
	w, body := ts.do(http.MethodGet, "/api/v1/health", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("health with disabled modules: status = %d body = %s, want 200", w.Code, w.Body.String())
	}
	if body["state"] != "unwatched" {
		t.Errorf("state = %v, want unwatched", body["state"])
	}
	counts, _ := body["counts"].(map[string]any)
	for _, key := range []string{"needs", "soon", "stale", "unwatched", "calm", "watched", "total"} {
		if counts[key] != float64(0) {
			t.Errorf("counts.%s = %v, want 0; an empty disabled project is never calm", key, counts[key])
		}
	}
}

func TestHealthEndpointExpiryDaysAndHostState(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	expiry := time.Now().UTC().Add(10 * 24 * time.Hour).Format(time.RFC3339)
	cert := time.Now().UTC().Add(90 * 24 * time.Hour).Format(time.RFC3339)
	if _, err := pool.Exec(t.Context(), `
		UPDATE incidents SET state = 'resolved', resolved_at = now() WHERE id = 'inc_a';
		UPDATE monitors SET status = 'up', last_check_at = now() WHERE id = 'mon_a';
		UPDATE domains SET verified_at = now() WHERE id = 'dom_a';
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES ('host_health_exp', 'proj_default', 'ent_health_exp', 'node-exp', decode('aa', 'hex'), 'cht_aaaaaaaa', 'pending', NULL)`); err != nil {
		t.Fatalf("seed expiry base data: %v", err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO domain_snapshots (domain_id, section, state, data, hash, project_id, fetched_at)
		VALUES
			('dom_a', 'registration', 'confirmed', jsonb_build_object('expiresAt', $1::text), 'h-reg-a2', 'proj_default', now()),
			('dom_a', 'tls', 'confirmed', jsonb_build_object('notAfter', $2::text), 'h-tls-a2', 'proj_default', now())`, expiry, cert); err != nil {
		t.Fatalf("seed expiry snapshots: %v", err)
	}

	w, body := ts.do(http.MethodGet, "/api/v1/health", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("health: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["state"] != "needs" {
		t.Errorf("state = %v, want needs", body["state"])
	}
	needs := body["needs"].([]any)
	if len(needs) != 1 {
		t.Fatalf("needs = %#v, want one expiring domain", needs)
	}
	need := needs[0].(map[string]any)
	if need["reason"] != "domain_critical" || need["days"] != float64(10) {
		t.Errorf("need = %#v, want domain_critical with 10 days", need)
	}
	if calm := body["calm"].([]any); len(calm) != 2 {
		t.Errorf("calm = %#v, want check and cert", calm)
	}
	unwatched := body["unwatched"].([]any)
	if len(unwatched) != 1 {
		t.Fatalf("unwatched = %#v, want pending host", unwatched)
	}
	item := unwatched[0].(map[string]any)
	if item["reason"] != "host_pending" || item["kind"] != "host" {
		t.Errorf("unwatched item = %#v, want pending host", item)
	}
}
