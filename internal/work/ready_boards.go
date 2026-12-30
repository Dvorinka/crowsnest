package work

import (
	"context"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// ReadyBoardInput describes what data exists in a project so ready boards only
// include panels that can have data.
type ReadyBoardInput struct {
	HasHosts        bool
	HasSites        bool
	HasLatencySites bool
	HasContainers   bool
}

// ReadyBoardSpecs returns the dashboards to create for the available data.
// Hosts and Sites always use the common crowsnest_host_* and uptime series
// written for every source, not node exporter names. A board with no possible
// data is omitted, and panels that could never fill are not added.
func ReadyBoardSpecs(in ReadyBoardInput) []store.DashboardInput {
	out := []store.DashboardInput{}
	if in.HasHosts {
		panels := []store.PanelInput{
			{Title: "Host CPU", Kind: "area", Query: "avg by (host) (crowsnest_host_cpu_percent)", Unit: "%", X: 0, Y: 0, W: 6, H: 7},
			{Title: "Host memory", Kind: "area", Query: "avg by (host) (crowsnest_host_memory_percent)", Unit: "%", X: 6, Y: 0, W: 6, H: 7},
			{Title: "Host disk", Kind: "line", Query: "avg by (host) (crowsnest_host_disk_percent)", Unit: "%", X: 0, Y: 7, W: 6, H: 7},
			{Title: "Host network", Kind: "line", Query: "avg by (host) (crowsnest_host_net_bytes)", Unit: "bytes/s", X: 6, Y: 7, W: 6, H: 7},
			{Title: "Hosts reporting", Kind: "stat", Query: "sum(crowsnest_host_up)", Unit: "", X: 0, Y: 14, W: 4, H: 5},
			{Title: "Disk usage table", Kind: "table", Query: "crowsnest_host_disk_percent", Unit: "%", X: 4, Y: 14, W: 8, H: 5},
		}
		out = append(out, store.DashboardInput{
			Name:        "Hosts",
			Description: "Host CPU, memory, disk, network and reporting, using the common crowsnest_host_* series.",
			Tags:        []string{"hosts"},
			Panels:      panels,
		})
	}
	if in.HasSites {
		panels := []store.PanelInput{
			{Title: "Sites up", Kind: "stat", Query: "sum(crowsnest_uptime_up)", Unit: "", X: 0, Y: 0, W: 3, H: 5},
		}
		if in.HasLatencySites {
			panels = append(panels, store.PanelInput{
				Title: "Response time", Kind: "line", Query: "avg by (monitor) (crowsnest_check_duration_seconds)", Unit: "s", X: 3, Y: 0, W: 9, H: 5,
			})
		}
		panels = append(panels, store.PanelInput{
			Title: "Sites table", Kind: "table", Query: "crowsnest_uptime_up", Unit: "", X: 0, Y: 5, W: 12, H: 6,
		})
		out = append(out, store.DashboardInput{
			Name:        "Sites",
			Description: "Site uptime and response time from check results.",
			Tags:        []string{"sites", "uptime"},
			Panels:      panels,
		})
	}
	if in.HasContainers {
		out = append(out, store.DashboardInput{
			Name:        "Containers",
			Description: "Container CPU, memory, network, block IO and restarts.",
			Tags:        []string{"containers"},
			Panels: []store.PanelInput{
				{Title: "Container CPU", Kind: "area", Query: "avg by (container) (crowsnest_container_cpu_percent)", Unit: "%", X: 0, Y: 0, W: 6, H: 7},
				{Title: "Container memory", Kind: "line", Query: "sum by (container) (crowsnest_container_memory_bytes)", Unit: "bytes", X: 6, Y: 0, W: 6, H: 7},
				{Title: "Restarts", Kind: "bars", Query: "sum by (container) (crowsnest_container_restarts_total)", Unit: "", X: 0, Y: 7, W: 6, H: 7},
				{Title: "Network receive", Kind: "line", Query: "sum by (container) (crowsnest_container_network_receive_bytes_per_second)", Unit: "bytes/s", X: 6, Y: 7, W: 6, H: 7},
				{Title: "Containers table", Kind: "table", Query: "crowsnest_container_memory_bytes", Unit: "bytes", X: 0, Y: 14, W: 12, H: 6},
			},
		})
	}
	return out
}

// EnsureReadyBoards creates missing ready boards for the project. It is
// idempotent: an existing dashboard with the same name is left untouched and
// returned in existing rather than duplicated or overwritten.
func EnsureReadyBoards(ctx context.Context, st *store.Store, in ReadyBoardInput) (created, existing []store.Dashboard, err error) {
	specs := ReadyBoardSpecs(in)
	if len(specs) == 0 {
		return nil, nil, nil
	}
	boards, err := st.ListDashboards(ctx)
	if err != nil {
		return nil, nil, err
	}
	byName := make(map[string]store.Dashboard, len(boards))
	for _, b := range boards {
		if _, seen := byName[b.Name]; !seen {
			byName[b.Name] = b
		}
	}
	for _, spec := range specs {
		if board, ok := byName[spec.Name]; ok {
			existing = append(existing, board)
			continue
		}
		board, err := st.CreateDashboard(ctx, spec)
		if err != nil {
			return created, existing, err
		}
		created = append(created, board)
	}
	return created, existing, nil
}
