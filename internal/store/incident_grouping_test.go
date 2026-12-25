package store

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestOpenIncidentGroupsViaDomainEntityGraphWithinTenMinutes(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	domain, err := st.CreateDomain(ctx, "group.example.test", "group.example.test", "group.example.test", "token", nil)
	if err != nil {
		t.Fatalf("create domain: %v", err)
	}
	api, err := st.CreateMonitor(ctx, Monitor{
		Name: "API", Type: "http", Target: "https://api.group.example.test",
		DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("create api monitor: %v", err)
	}
	web, err := st.CreateMonitor(ctx, Monitor{
		Name: "Web", Type: "http", Target: "https://web.group.example.test",
		DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("create web monitor: %v", err)
	}

	apiIncident, err := st.OpenIncident(ctx, api.ID, "API is down", "Check failed: timeout")
	if err != nil {
		t.Fatalf("open api incident: %v", err)
	}
	if apiIncident.Title != "API is down" || apiIncident.State != "open" || apiIncident.MonitorID != api.ID {
		t.Fatalf("opened incident = %+v", apiIncident)
	}
	var entityCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM entities
		WHERE id = $1 AND project_id = 'proj_default' AND kind = 'monitor' AND key = $2`,
		"ent_mon_"+api.ID, api.ID).Scan(&entityCount); err != nil {
		t.Fatalf("check monitor entity: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("monitor entity count = %d, want 1", entityCount)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM entities
		WHERE id = $1 AND project_id = 'proj_default' AND kind = 'domain' AND key = $2`,
		"ent_dom_"+domain.ID, domain.Name).Scan(&entityCount); err != nil {
		t.Fatalf("check domain entity: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("domain entity count = %d, want 1", entityCount)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM entity_links
		WHERE project_id = 'proj_default' AND from_id = $1 AND to_id = $2 AND kind = 'checks'`,
		"ent_mon_"+api.ID, "ent_dom_"+domain.ID).Scan(&entityCount); err != nil {
		t.Fatalf("check monitor domain link: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("checks link count = %d, want 1", entityCount)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM incident_entities
		WHERE incident_id = $1 AND project_id = 'proj_default' AND entity_id = $2`,
		apiIncident.ID, "ent_mon_"+api.ID).Scan(&entityCount); err != nil {
		t.Fatalf("check incident entity: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("incident entity count = %d, want 1", entityCount)
	}

	webIncident, err := st.OpenIncident(ctx, web.ID, "Web is down", "Check failed: 502")
	if err != nil {
		t.Fatalf("open web incident: %v", err)
	}
	if webIncident.ID != apiIncident.ID || webIncident.Title != apiIncident.Title || webIncident.MonitorID != api.ID {
		t.Fatalf("correlated incident = %+v, want existing %s", webIncident, apiIncident.ID)
	}
	var incidentCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE project_id = 'proj_default'`).Scan(&incidentCount); err != nil {
		t.Fatalf("count incidents: %v", err)
	}
	if incidentCount != 1 {
		t.Fatalf("incident count = %d, want 1", incidentCount)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM incident_entities
		WHERE incident_id = $1 AND project_id = 'proj_default' AND entity_id = $2`,
		apiIncident.ID, "ent_mon_"+web.ID).Scan(&entityCount); err != nil {
		t.Fatalf("check correlated incident entity: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("correlated incident entity count = %d, want 1", entityCount)
	}
	var note string
	if err := pool.QueryRow(ctx, `
		SELECT text FROM incident_events
		WHERE incident_id = $1 AND project_id = 'proj_default' AND text LIKE 'Correlated monitor%'
		ORDER BY id DESC LIMIT 1`, apiIncident.ID).Scan(&note); err != nil {
		t.Fatalf("read correlation note: %v", err)
	}
	if !strings.Contains(note, "Web") || !strings.Contains(note, "Web is down") {
		t.Fatalf("correlation note = %q, want monitor name and title", note)
	}

	again, err := st.OpenIncident(ctx, web.ID, "Web is down", "Check failed: 502")
	if err != nil {
		t.Fatalf("repeat open web incident: %v", err)
	}
	if again.ID != apiIncident.ID {
		t.Fatalf("repeat incident = %q, want %q", again.ID, apiIncident.ID)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE project_id = 'proj_default'`).Scan(&incidentCount); err != nil {
		t.Fatalf("count incidents after repeat: %v", err)
	}
	if incidentCount != 1 {
		t.Fatalf("incident count after repeat = %d, want 1", incidentCount)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM incident_events
		WHERE incident_id = $1 AND project_id = 'proj_default' AND text LIKE 'Correlated monitor%'`,
		apiIncident.ID).Scan(&entityCount); err != nil {
		t.Fatalf("count correlation notes: %v", err)
	}
	if entityCount != 1 {
		t.Fatalf("correlation note count = %d, want 1", entityCount)
	}
}

func TestOpenIncidentEntityGraphTwoHopsGroupsAndThreeHopsDoesNot(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	one, err := st.CreateMonitor(ctx, Monitor{Name: "One", Type: "http", Target: "https://one.example.test", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create monitor one: %v", err)
	}
	two, err := st.CreateMonitor(ctx, Monitor{Name: "Two", Type: "http", Target: "https://two.example.test", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create monitor two: %v", err)
	}
	three, err := st.CreateMonitor(ctx, Monitor{Name: "Three", Type: "http", Target: "https://three.example.test", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create monitor three: %v", err)
	}
	first, err := st.OpenIncident(ctx, one.ID, "One is down", "check failed")
	if err != nil {
		t.Fatalf("open first incident: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO entities (id, project_id, kind, key, name, attrs) VALUES
			('ent_mon_' || $1::text, 'proj_default', 'monitor', $1, 'Two', '{}'::jsonb),
			('ent_mon_' || $2::text, 'proj_default', 'monitor', $2, 'Three', '{}'::jsonb),
			('ent_mid', 'proj_default', 'service', 'mid', 'Mid', '{}'::jsonb),
			('ent_b', 'proj_default', 'service', 'b', 'B', '{}'::jsonb)`,
		two.ID, three.ID); err != nil {
		t.Fatalf("seed graph entities: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO entity_links (project_id, from_id, to_id, kind, source) VALUES
			('proj_default', 'ent_mon_' || $3::text, 'ent_mid', 'calls', 'test'),
			('proj_default', 'ent_mon_' || $1::text, 'ent_mid', 'calls', 'test'),
			('proj_default', 'ent_mon_' || $2::text, 'ent_b', 'calls', 'test'),
			('proj_default', 'ent_b', 'ent_mid', 'calls', 'test')`,
		two.ID, three.ID, one.ID); err != nil {
		t.Fatalf("seed graph links: %v", err)
	}

	grouped, err := st.OpenIncident(ctx, two.ID, "Two is down", "check failed")
	if err != nil {
		t.Fatalf("open two incident: %v", err)
	}
	if grouped.ID != first.ID {
		t.Fatalf("two-hop monitor grouped incident = %q, want %q", grouped.ID, first.ID)
	}
	separate, err := st.OpenIncident(ctx, three.ID, "Three is down", "check failed")
	if err != nil {
		t.Fatalf("open three incident: %v", err)
	}
	if separate.ID == first.ID {
		t.Fatalf("three-hop monitor must not group into %q", first.ID)
	}
	var incidents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE project_id = 'proj_default'`).Scan(&incidents); err != nil {
		t.Fatalf("count incidents: %v", err)
	}
	if incidents != 2 {
		t.Fatalf("incident count = %d, want 2", incidents)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM incident_entities
		WHERE incident_id = $1 AND entity_id = 'ent_mon_' || $2`, first.ID, two.ID).Scan(&incidents); err != nil {
		t.Fatalf("check two-hop link: %v", err)
	}
	if incidents != 1 {
		t.Fatalf("two-hop incident entity link = %d, want 1", incidents)
	}
}

func TestOpenIncidentGroupingRespectsTenMinuteWindow(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	oldDomain, err := st.CreateDomain(ctx, "old.example.test", "old.example.test", "old.example.test", "token-old", nil)
	if err != nil {
		t.Fatalf("create old domain: %v", err)
	}
	oldOne, err := st.CreateMonitor(ctx, Monitor{Name: "Old One", Type: "http", Target: "https://old-one.example.test", DomainID: &oldDomain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create old monitor one: %v", err)
	}
	oldTwo, err := st.CreateMonitor(ctx, Monitor{Name: "Old Two", Type: "http", Target: "https://old-two.example.test", DomainID: &oldDomain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create old monitor two: %v", err)
	}
	oldIncident, err := st.OpenIncident(ctx, oldOne.ID, "Old One is down", "check failed")
	if err != nil {
		t.Fatalf("open old incident: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '11 minutes' WHERE id = $1`, oldIncident.ID); err != nil {
		t.Fatalf("age old incident: %v", err)
	}
	oldSecond, err := st.OpenIncident(ctx, oldTwo.ID, "Old Two is down", "check failed")
	if err != nil {
		t.Fatalf("open old two incident: %v", err)
	}
	if oldSecond.ID == oldIncident.ID {
		t.Fatalf("incident older than 10 minutes must not group")
	}

	freshDomain, err := st.CreateDomain(ctx, "fresh.example.test", "fresh.example.test", "fresh.example.test", "token-fresh", nil)
	if err != nil {
		t.Fatalf("create fresh domain: %v", err)
	}
	freshOne, err := st.CreateMonitor(ctx, Monitor{Name: "Fresh One", Type: "http", Target: "https://fresh-one.example.test", DomainID: &freshDomain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create fresh monitor one: %v", err)
	}
	freshTwo, err := st.CreateMonitor(ctx, Monitor{Name: "Fresh Two", Type: "http", Target: "https://fresh-two.example.test", DomainID: &freshDomain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create fresh monitor two: %v", err)
	}
	freshIncident, err := st.OpenIncident(ctx, freshOne.ID, "Fresh One is down", "check failed")
	if err != nil {
		t.Fatalf("open fresh incident: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '9 minutes' WHERE id = $1`, freshIncident.ID); err != nil {
		t.Fatalf("age fresh incident: %v", err)
	}
	freshSecond, err := st.OpenIncident(ctx, freshTwo.ID, "Fresh Two is down", "check failed")
	if err != nil {
		t.Fatalf("open fresh two incident: %v", err)
	}
	if freshSecond.ID != freshIncident.ID {
		t.Fatalf("incident within 10 minutes grouped into %q, want %q", freshSecond.ID, freshIncident.ID)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE project_id = 'proj_default'`).Scan(&count); err != nil {
		t.Fatalf("count incidents: %v", err)
	}
	if count != 3 {
		t.Fatalf("incident count = %d, want 3", count)
	}
}

func TestOpenIncidentConcurrentGroupingOpensOneIncident(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	domain, err := st.CreateDomain(ctx, "race.example.test", "race.example.test", "race.example.test", "token-race", nil)
	if err != nil {
		t.Fatalf("create domain: %v", err)
	}
	one, err := st.CreateMonitor(ctx, Monitor{Name: "Race One", Type: "http", Target: "https://race-one.example.test", DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create monitor one: %v", err)
	}
	two, err := st.CreateMonitor(ctx, Monitor{Name: "Race Two", Type: "http", Target: "https://race-two.example.test", DomainID: &domain.ID, IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("create monitor two: %v", err)
	}
	start := make(chan struct{})
	type result struct {
		inc     Incident
		created bool
		err     error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i, monitorID := range []string{one.ID, two.ID} {
		wg.Add(1)
		go func(idx int, mid string) {
			defer wg.Done()
			<-start
			inc, created, err := New(pool).OpenIncidentCreated(ctx, mid, "Race down "+mid, "check failed")
			results <- result{inc: inc, created: created, err: err}
		}(i, monitorID)
	}
	close(start)
	wg.Wait()
	close(results)
	var firstID string
	createdCount := 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent open incident: %v", res.err)
		}
		if res.created {
			createdCount++
		}
		if firstID == "" {
			firstID = res.inc.ID
		} else if res.inc.ID != firstID {
			t.Fatalf("concurrent opens produced different incidents %q and %q", firstID, res.inc.ID)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created incidents = %d, want 1", createdCount)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE project_id = 'proj_default'`).Scan(&count); err != nil {
		t.Fatalf("count incidents: %v", err)
	}
	if count != 1 {
		t.Fatalf("incident count = %d, want 1", count)
	}
}
