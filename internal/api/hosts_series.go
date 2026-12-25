package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type hostSeriesPoint struct {
	Timestamp int64    `json:"timestamp"`
	Value     *float64 `json:"value"`
}

func hostMetricExpr(metric, hostID string) (string, bool) {
	selector := ""
	if hostID != "" {
		selector = `{host_id="` + strings.ReplaceAll(strings.ReplaceAll(hostID, `\`, `\\`), `"`, `\"`) + `"}`
	}
	switch metric {
	case "cpu":
		return "max by (host, host_id) (node_cpu_usage_percent" + selector + ")", true
	case "mem":
		return "max by (host, host_id) (crowsnest_host_memory_percent" + selector + ")", true
	case "io":
		return "max by (host, host_id) (crowsnest_host_cpu_iowait_percent" + selector + ")", true
	case "disk":
		return "max by (host, host_id) (node_filesystem_usage_percent" + selector + ")", true
	default:
		return "", false
	}
}

func parseSeriesValues(result any, start, end time.Time, step time.Duration, keyFilter string) map[string][]*float64 {
	buckets := int(end.Sub(start)/step) + 1
	if buckets < 1 {
		buckets = 1
	}
	out := map[string][]*float64{}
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
			key = row.Metric["host"]
		}
		if key == "" {
			key = "series"
		}
		if keyFilter != "" && key != keyFilter {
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
			idx := int((int64(ts) - start.Unix()) / int64(step/time.Second))
			if idx < 0 || idx >= buckets {
				continue
			}
			vv := v
			values[idx] = &vv
		}
	}
	return out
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
			key = row.Metric["host"]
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
			if idx < 0 {
				continue
			}
			if idx >= buckets {
				idx = buckets - 1
			}
			vv := v
			values[idx] = &vv
		}
	}
	return out
}

func (h *handlers) queryHostSeries(ctx context.Context, projectID, hostID, metric string, span, step time.Duration) []hostSeriesPoint {
	expr, ok := hostMetricExpr(metric, hostID)
	if !ok {
		return nil
	}
	return h.queryExprSeries(ctx, projectID, expr, hostID, span, step)
}

// proxmoxGuestMetricExpr builds a PromQL expression over the project-scoped
// crowsnest_proxmox_guest_* series for one connection guest.
func proxmoxGuestMetricExpr(metric, connectionID string, vmid int) (string, bool) {
	sel := fmt.Sprintf(`{connection_id=%s,vmid=%q}`, strconv.Quote(connectionID), strconv.Itoa(vmid))
	switch metric {
	case "cpu":
		return `100 * max(crowsnest_proxmox_guest_cpu_usage_ratio` + sel + `)`, true
	case "mem":
		return `100 * max(crowsnest_proxmox_guest_memory_used_bytes` + sel + `) / max(crowsnest_proxmox_guest_memory_limit_bytes` + sel + `)`, true
	case "disk":
		return `100 * max(crowsnest_proxmox_guest_disk_used_bytes` + sel + `) / max(crowsnest_proxmox_guest_disk_limit_bytes` + sel + `)`, true
	default:
		return "", false
	}
}

func (h *handlers) queryExprSeries(ctx context.Context, projectID, expr, keyFilter string, span, step time.Duration) []hostSeriesPoint {
	if expr == "" || h.metrics == nil {
		return nil
	}
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-span)
	payload, err := h.metrics.RangeQueryPayload(ctx, projectID, expr, start, end, step)
	if err != nil {
		return nil
	}
	series := parseSeriesValues(payload.Result, start, end, step, keyFilter)
	values := series[keyFilter]
	if values == nil {
		for _, v := range series {
			values = v
			break
		}
	}
	if values == nil {
		return []hostSeriesPoint{}
	}
	points := make([]hostSeriesPoint, 0, len(values))
	for i, v := range values {
		points = append(points, hostSeriesPoint{Timestamp: start.Unix() + int64(i)*int64(step/time.Second), Value: v})
	}
	return points
}
