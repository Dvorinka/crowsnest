package work

import (
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestReadyBoardSpecsUseCommonSeriesAndOmitEmptyData(t *testing.T) {
	if got := ReadyBoardSpecs(ReadyBoardInput{}); len(got) != 0 {
		t.Fatalf("empty input specs = %+v, want none", got)
	}
	hostsOnly := ReadyBoardSpecs(ReadyBoardInput{HasHosts: true})
	if len(hostsOnly) != 1 || hostsOnly[0].Name != "Hosts" {
		t.Fatalf("hosts-only specs = %+v", hostsOnly)
	}
	for _, panel := range hostsOnly[0].Panels {
		if strings.Contains(panel.Query, "node_") {
			t.Errorf("Hosts panel %q asks for node exporter series: %s", panel.Title, panel.Query)
		}
		if !strings.Contains(panel.Query, "crowsnest_host_") {
			t.Errorf("Hosts panel %q does not use the common crowsnest_host_* series: %s", panel.Title, panel.Query)
		}
	}

	sitesNoLatency := ReadyBoardSpecs(ReadyBoardInput{HasSites: true})
	if len(sitesNoLatency) != 1 || sitesNoLatency[0].Name != "Sites" {
		t.Fatalf("sites specs = %+v", sitesNoLatency)
	}
	for _, panel := range sitesNoLatency[0].Panels {
		if panel.Title == "Response time" {
			t.Errorf("Response time panel added without latency data: %+v", panel)
		}
		if !strings.Contains(panel.Query, "crowsnest_uptime_up") {
			t.Errorf("Sites panel %q does not use uptime series: %s", panel.Title, panel.Query)
		}
	}
	sitesLatency := ReadyBoardSpecs(ReadyBoardInput{HasSites: true, HasLatencySites: true})
	foundLatency := false
	for _, panel := range sitesLatency[0].Panels {
		if panel.Title == "Response time" {
			foundLatency = true
			if !strings.Contains(panel.Query, "crowsnest_check_duration_seconds") {
				t.Errorf("Response time query = %s", panel.Query)
			}
		}
	}
	if !foundLatency {
		t.Error("Response time panel missing when latency sites exist")
	}

	containers := ReadyBoardSpecs(ReadyBoardInput{HasContainers: true})
	if len(containers) != 1 || containers[0].Name != "Containers" {
		t.Fatalf("containers specs = %+v", containers)
	}
	for _, panel := range containers[0].Panels {
		if !strings.Contains(panel.Query, "crowsnest_container_") {
			t.Errorf("Containers panel %q does not use container series: %s", panel.Title, panel.Query)
		}
	}
}

func TestEnsureReadyBoardsCreatesOnceAndNeverOverwrites(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()

	created, existing, err := EnsureReadyBoards(ctx, st, ReadyBoardInput{HasHosts: true, HasSites: true, HasLatencySites: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 2 || len(existing) != 0 {
		t.Fatalf("first ensure created=%d existing=%d, want 2 and 0", len(created), len(existing))
	}
	names := map[string]bool{}
	for _, b := range created {
		names[b.Name] = true
	}
	if !names["Hosts"] || !names["Sites"] || names["Containers"] {
		t.Errorf("created boards = %v, want Hosts and Sites without Containers", names)
	}

	// A repeat creates nothing.
	created, existing, err = EnsureReadyBoards(ctx, st, ReadyBoardInput{HasHosts: true, HasSites: true, HasLatencySites: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 || len(existing) != 2 {
		t.Fatalf("repeat ensure created=%d existing=%d, want 0 and 2", len(created), len(existing))
	}

	// New container data adds only the missing Containers board.
	created, existing, err = EnsureReadyBoards(ctx, st, ReadyBoardInput{HasHosts: true, HasSites: true, HasLatencySites: true, HasContainers: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 1 || created[0].Name != "Containers" || len(existing) != 2 {
		t.Fatalf("containers ensure created=%+v existing=%d", created, len(existing))
	}
	boards, err := st.ListDashboards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(boards) != 3 {
		t.Errorf("dashboards = %d, want 3", len(boards))
	}
	for _, board := range boards {
		if board.Name == "Hosts" || board.Name == "Sites" {
			if len(board.Panels) < 2 {
				t.Errorf("board %s has %d panels, want filled panels", board.Name, len(board.Panels))
			}
		}
	}
}
