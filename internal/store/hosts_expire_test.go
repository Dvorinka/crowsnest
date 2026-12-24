package store

import (
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestExpireHostContainersRemovesStaleRowsAndEntities(t *testing.T) {
	pool := testdb.New(t)
	st := New(pool)
	ctx := t.Context()
	host, _, err := st.CreateHost(ctx, "", HostInput{Name: "web-1"})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Minute)
	fresh := time.Now()
	for _, c := range []struct {
		id string
		at time.Time
	}{{"old", old}, {"fresh", fresh}} {
		hc, err := st.UpsertHostContainer(ctx, host.ID, HostContainerInput{ContainerID: c.id, Name: c.id})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE host_containers SET last_seen_at = $1 WHERE id = $2`, c.at, hc.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO entities (id, project_id, kind, key, name) VALUES ($1, $2, 'container', $3, $3) ON CONFLICT DO NOTHING`,
			hc.EntityID, host.ProjectID, c.id); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := st.ExpireHostContainers(ctx, host.ID, time.Now().Add(-5*time.Minute))
	if err != nil || removed != 1 {
		t.Fatalf("expire removed=%d err=%v, want 1", removed, err)
	}
	list, err := st.ListHostContainers(ctx, host.ID)
	if err != nil || len(list) != 1 || list[0].ContainerID != "fresh" {
		t.Fatalf("containers after expiry = %+v err=%v", list, err)
	}
	var oldEntity int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entities WHERE id = $1`, "ent_ctr_"+host.ID+"_old").Scan(&oldEntity); err != nil {
		t.Fatal(err)
	}
	if oldEntity != 0 {
		t.Fatalf("stale container entity count = %d, want 0", oldEntity)
	}
}
