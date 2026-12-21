package store

import (
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestMonitorSourcePersistence(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := t.Context()
	created, err := st.CreateMonitor(ctx, Monitor{
		Name: "Imported", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5,
		Source: "uptime-kuma", SourceID: "42", Status: "down",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.MonitorBySourceID(ctx, "uptime-kuma", "42")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Source != "uptime-kuma" || got.SourceID != "42" {
		t.Fatalf("source lookup: %+v", got)
	}
	legacy, err := st.CreateMonitor(ctx, Monitor{
		Name: "Legacy", Type: "http", Target: "https://legacy.example.com", IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Source != "" || legacy.SourceID != "" {
		t.Fatalf("legacy row did not receive empty provenance defaults: %+v", legacy)
	}
	created.Name = "Renamed"
	created.Status = "up"
	updated, err := st.UpdateMonitorImport(ctx, created)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Renamed" || updated.Status != "down" || updated.SourceID != "42" {
		t.Fatalf("import update did not preserve runtime state: %+v", updated)
	}
}
