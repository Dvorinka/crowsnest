package work

import (
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var sampleTimeNow = func() int64 { return time.Now().UnixMilli() }

func hostLbls(name string, extra ...[2]string) []metrics.Label {
	out := []metrics.Label{
		{Name: "__name__", Value: name},
		{Name: "job", Value: "hosts"},
	}
	for _, kv := range extra {
		if kv[0] != "" && kv[1] != "" {
			out = append(out, metrics.Label{Name: kv[0], Value: kv[1]})
		}
	}
	return out
}

func hostSample(tsMS int64, name string, value float64, extra ...[2]string) metrics.Sample {
	return metrics.Sample{Labels: hostLbls(name, extra...), TimestampMS: tsMS, Value: value}
}

// HostSampleMetrics converts one agent sample into Prometheus/TSDB series.
// Known node-exporter names are used where a standard exists; crowsnest_host_*
// carries the rest. Hardware arrays are only emitted when reported, so absent
// GPU, SMART or battery hardware stays missing rather than reading as zero.
func HostSampleMetrics(host store.Host, sample *proto.HostSample) []metrics.Sample {
	if sample == nil {
		return nil
	}
	ts := sample.TimestampMS
	if ts <= 0 {
		ts = sampleTimeNow()
	}
	hostName := host.Name
	if hostName == "" {
		hostName = sample.Hostname
	}
	if hostName == "" {
		hostName = host.ID
	}
	key := fmtKV("host", hostName)
	hostID := fmtKV("host_id", host.ID)
	base := [][2]string{key, hostID}
	var out []metrics.Sample
	add := func(name string, value float64, extra ...[2]string) {
		kv := make([][2]string, 0, len(base)+len(extra))
		kv = append(kv, base...)
		kv = append(kv, extra...)
		out = append(out, hostSample(ts, name, value, kv...))
	}

	add("up", 1)
	source := host.Source
	if source == "" {
		source = "agent"
	}
	node := sample.Hostname
	if node == "" {
		node = hostName
	}
	origin := [][2]string{{"source", source}, {"node", node}}
	add("crowsnest_host_cpu_percent", sample.CPUPct, origin...)
	add("crowsnest_host_memory_percent", sample.MemPct, origin...)
	add("crowsnest_host_disk_percent", sample.DiskPct, origin...)
	// Both native and Beszel agents report rates, so this gauge is bytes/s.
	add("crowsnest_host_net_bytes", sample.NetRxBPS+sample.NetTxBPS, origin...)
	for i, pct := range sample.CPUPerCore {
		add("node_cpu_usage_percent", pct, [2]string{"cpu", strconv.Itoa(i)})
	}
	add("node_cpu_usage_percent", sample.CPUPct)
	add("crowsnest_host_cpu_steal_percent", sample.CPUStealPct)
	add("crowsnest_host_cpu_iowait_percent", sample.CPUIOWaitPct)
	add("node_load1", sample.Load1)
	add("node_load5", sample.Load5)
	add("node_load15", sample.Load15)
	add("node_memory_MemTotal_bytes", float64(sample.MemTotalBytes))
	add("node_memory_MemAvailable_bytes", float64(sample.MemAvailBytes))
	add("crowsnest_host_memory_used_bytes", float64(sample.MemUsedBytes))
	add("node_memory_SwapTotal_bytes", float64(sample.SwapTotalBytes))
	add("crowsnest_host_swap_used_bytes", float64(sample.SwapUsedBytes))
	add("crowsnest_host_swap_percent", sample.SwapPct)
	add("node_filesystem_usage_percent", sample.DiskPct)
	add("crowsnest_host_network_receive_bytes_per_second", sample.NetRxBPS)
	add("crowsnest_host_network_transmit_bytes_per_second", sample.NetTxBPS)
	add("crowsnest_host_disk_read_bytes_per_second", sample.DiskReadBPS)
	add("crowsnest_host_disk_write_bytes_per_second", sample.DiskWriteBPS)
	add("crowsnest_host_uptime_seconds", float64(sample.UptimeSeconds))

	for _, disk := range sample.Disks {
		extras := [][2]string{{"device", disk.Device}, {"mountpoint", disk.Mountpoint}, {"fstype", disk.FSType}}
		add("node_filesystem_size_bytes", float64(disk.TotalBytes), extras...)
		add("node_filesystem_avail_bytes", float64(disk.AvailBytes), extras...)
		add("node_filesystem_usage_percent", disk.Pct, extras...)
		add("crowsnest_host_disk_read_iops", disk.ReadIOPS, extras...)
		add("crowsnest_host_disk_write_iops", disk.WriteIOPS, extras...)
		add("crowsnest_host_disk_latency_ms", disk.LatencyMS, extras...)
	}
	for _, net := range sample.Net {
		extras := [][2]string{{"device", net.Iface}}
		add("crowsnest_host_network_receive_bytes_per_second", net.RxBPS, extras...)
		add("crowsnest_host_network_transmit_bytes_per_second", net.TxBPS, extras...)
	}
	for _, temp := range sample.Temps {
		add("crowsnest_host_temperature_celsius", temp.Celsius, [2]string{"sensor", temp.Sensor})
	}
	for _, gpu := range sample.GPUs {
		extras := [][2]string{{"gpu", strconv.Itoa(gpu.Index)}, {"vendor", gpu.Vendor}, {"model", gpu.Name}}
		add("crowsnest_host_gpu_util_percent", gpu.UtilPct, extras...)
		add("crowsnest_host_gpu_memory_used_bytes", float64(gpu.MemUsedBytes), extras...)
		add("crowsnest_host_gpu_memory_total_bytes", float64(gpu.MemTotalBytes), extras...)
		add("crowsnest_host_gpu_temperature_celsius", gpu.TempC, extras...)
		add("crowsnest_host_gpu_power_watts", gpu.PowerW, extras...)
	}
	for _, smart := range sample.SMART {
		extras := [][2]string{{"device", smart.Device}, {"model", smart.Model}}
		health := 0.0
		if smart.Healthy {
			health = 1
		}
		add("node_disk_smart_healthy", health, extras...)
		add("node_disk_smart_temperature_celsius", smart.TempC, extras...)
		add("node_disk_smart_power_on_hours", float64(smart.PowerOnHours), extras...)
		add("node_disk_smart_wear_percent", smart.WearPct, extras...)
	}
	if sample.Battery != nil {
		present := 0.0
		if sample.Battery.Present {
			present = 1
		}
		extras := [][2]string{{"status", sample.Battery.Status}}
		add("crowsnest_host_battery_present", present)
		add("crowsnest_host_battery_percent", sample.Battery.Pct)
		add("crowsnest_host_battery_power_watts", sample.Battery.PowerW, extras...)
	}
	for _, c := range sample.Containers {
		extras := [][2]string{
			{"container", c.Name},
			{"container_id", c.ID},
			{"image", c.Image},
			{"runtime", c.Runtime},
		}
		out = append(out,
			hostSample(ts, "crowsnest_container_cpu_percent", c.CPUPct,
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_memory_bytes", float64(c.MemBytes),
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_memory_limit_bytes", float64(c.MemLimit),
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_network_receive_bytes_per_second", c.NetRxBPS,
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_network_transmit_bytes_per_second", c.NetTxBPS,
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_block_read_bytes_per_second", c.BlockRdBPS,
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_block_write_bytes_per_second", c.BlockWrBPS,
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
			hostSample(ts, "crowsnest_container_restarts_total", float64(c.Restarts),
				append([][2]string{{"host", hostName}, {"host_id", host.ID}}, extras...)...),
		)
	}
	return out
}

// RemoteWriteFrameSamples converts forwarded agent samples (StatsD and local
// scrape targets) into project-scoped TSDB samples. Missing metric names and
// reserved internal labels are dropped; project scope is attached by
// WriteSamples, matching the remote-write API path and series caps.
func RemoteWriteFrameSamples(samples []proto.MetricSample) []metrics.Sample {
	out := make([]metrics.Sample, 0, len(samples))
	for _, s := range samples {
		labels := make([]metrics.Label, 0, len(s.Labels))
		hasName := false
		for _, l := range s.Labels {
			if l.Name == "" || l.Name == metrics.ProjectLabel {
				continue
			}
			if l.Name == "__name__" && strings.TrimSpace(l.Value) != "" {
				hasName = true
			}
			labels = append(labels, metrics.Label{Name: l.Name, Value: l.Value})
		}
		if !hasName {
			continue
		}
		out = append(out, metrics.Sample{Labels: labels, TimestampMS: s.TimestampMS, Value: s.Value})
	}
	return out
}

func fmtKV(k, v string) [2]string {
	if v == "" {
		return [2]string{"", ""}
	}
	return [2]string{k, v}
}
