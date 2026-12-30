package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type hostSeriesPoint struct {
	Timestamp int64    `json:"timestamp"`
	Value     *float64 `json:"value"`
}

// Host history spans two storage layouts. Prefer the whole-host gauge over
// per-core or per-filesystem series and keep old LXC rows keyed by connection
// and VMID until the corresponding host is resolved in this project.
func hostMetricExpr(metric string, host *store.Host) string {
	id := `host_id!=""`
	guest := `{kind="lxc"}`
	if host != nil {
		id = "host_id=" + strconv.Quote(host.ID)
		guest = ""
		if connection, vmid, ok := strings.Cut(host.SourceID, ":lxc:"); host.Source == "proxmox" && ok {
			guest = fmt.Sprintf(`{kind="lxc",connection_id=%q,vmid=%q}`, connection, vmid)
		}
	}
	gauge := func(name, extra string) string {
		return "max by (host_id) (" + name + "{" + id + extra + "})"
	}
	legacy := func(name string) string {
		return "max by (connection_id, vmid) (crowsnest_proxmox_guest_" + name + guest + ")"
	}
	var current, previous string
	switch metric {
	case "cpu":
		current = gauge("crowsnest_host_cpu_percent", "") + " or " + gauge("node_cpu_usage_percent", `,cpu=""`)
		previous = "100 * " + legacy("cpu_usage_ratio")
	case "mem":
		current = gauge("crowsnest_host_memory_percent", "")
		previous = "100 * " + legacy("memory_used_bytes") + " / " + legacy("memory_limit_bytes")
	case "disk":
		current = gauge("crowsnest_host_disk_percent", "") + " or " + gauge("node_filesystem_usage_percent", `,mountpoint=""`)
		previous = "100 * " + legacy("disk_used_bytes") + " / " + legacy("disk_limit_bytes")
	case "io":
		return gauge("crowsnest_host_cpu_iowait_percent", "")
	default:
		return ""
	}
	if guest != "" {
		return current + " or (" + previous + ")"
	}
	return current
}

func parseSeriesGrid(result any, startUnix int64, stepSec, buckets int) map[string][]*float64 {
	out := map[string][]*float64{}
	if buckets <= 0 || stepSec <= 0 {
		return out
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return out
	}
	var rows []struct {
		Metric map[string]string `json:"metric"`
		Values [][]any           `json:"values"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return out
	}
	for _, row := range rows {
		key := row.Metric["host_id"]
		if key == "" {
			if conn, vmid := row.Metric["connection_id"], row.Metric["vmid"]; conn != "" && vmid != "" {
				key = conn + ":lxc:" + vmid
			}
		}
		if key == "" {
			continue
		}
		values := out[key]
		if values == nil {
			values = make([]*float64, buckets)
			out[key] = values
		}
		for _, pair := range row.Values {
			if len(pair) < 2 {
				continue
			}
			ts, ok := pair[0].(float64)
			if !ok {
				continue
			}
			rawValue, ok := pair[1].(string)
			if !ok {
				continue
			}
			v, err := strconv.ParseFloat(rawValue, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			idx := int((int64(ts) - startUnix) / int64(stepSec))
			if int64(ts) < startUnix || idx >= buckets {
				continue
			}
			vv := v
			values[idx] = &vv
		}
	}
	return out
}

func hostValues(grid map[string][]*float64, host *store.Host) []*float64 {
	values := grid[host.ID]
	if host.Source != "proxmox" || !strings.Contains(host.SourceID, ":lxc:") {
		return values
	}
	legacy := grid[host.SourceID]
	if values == nil {
		return legacy
	}
	for i, v := range legacy {
		if values[i] == nil {
			values[i] = v
		}
	}
	return values
}

const hostSeriesStep = 5 * time.Minute

func (h *handlers) hostGrid(ctx context.Context, projectID, metric string, host *store.Host, start, end time.Time) map[string][]*float64 {
	if h.metrics == nil {
		return nil
	}
	payload, err := h.metrics.RangeQueryPayload(ctx, projectID, hostMetricExpr(metric, host), start, end, hostSeriesStep)
	if err != nil {
		return nil
	}
	return parseSeriesGrid(payload.Result, start.Unix(), int(hostSeriesStep/time.Second), int(end.Sub(start)/hostSeriesStep)+1)
}

func (h *handlers) hostDetailSeries(ctx context.Context, host *store.Host) map[string][]hostSeriesPoint {
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-6 * time.Hour)
	metrics := []string{"cpu", "mem", "disk", "io"}
	results := make([][]hostSeriesPoint, len(metrics))
	var wg sync.WaitGroup
	for i, metric := range metrics {
		results[i] = []hostSeriesPoint{}
		if h.metrics == nil || (metric == "io" && host.Source == "proxmox") {
			continue
		}
		wg.Go(func() {
			values := hostValues(h.hostGrid(ctx, host.ProjectID, metric, host, start, end), host)
			points := make([]hostSeriesPoint, len(values))
			for j, v := range values {
				points[j] = hostSeriesPoint{Timestamp: start.Add(time.Duration(j) * hostSeriesStep).Unix(), Value: v}
			}
			results[i] = points
		})
	}
	wg.Wait()
	series := make(map[string][]hostSeriesPoint, len(metrics))
	for i, metric := range metrics {
		series[metric] = results[i]
	}
	return series
}
