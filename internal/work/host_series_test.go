package work

import (
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestHostSampleMetricsUsesStandardNamesAndOmitsMissingHardware(t *testing.T) {
	ts := int64(1_700_000_000_000)
	host := store.Host{ID: "host_1", Name: "web-1"}
	sample := &proto.HostSample{
		TimestampMS: ts, Hostname: "web-1", CPUPct: 12.5, CPUPerCore: []float64{10, 15},
		CPUStealPct: 1, CPUIOWaitPct: 2, Load1: 1.5, Load5: 1.2, Load15: 1.0,
		MemTotalBytes: 1000, MemUsedBytes: 400, MemAvailBytes: 600, MemPct: 40,
		SwapTotalBytes: 200, SwapUsedBytes: 50, SwapPct: 25, DiskPct: 33,
		NetRxBPS: 10, NetTxBPS: 20, DiskReadBPS: 30, DiskWriteBPS: 40, UptimeSeconds: 3600,
		Disks:      []proto.DiskSample{{Device: "/dev/sda", Mountpoint: "/", FSType: "ext4", TotalBytes: 100, AvailBytes: 60, Pct: 40}},
		GPUs:       []proto.GPUSample{{Index: 0, Vendor: "nvidia", Name: "GPU", UtilPct: 55, MemUsedBytes: 1, MemTotalBytes: 2, TempC: 60, PowerW: 100}},
		SMART:      []proto.SMARTSample{{Device: "/dev/sda", Healthy: true, TempC: 35, PowerOnHours: 100, WearPct: 2}},
		Containers: []proto.ContainerSample{{ID: "c1", Name: "api", Image: "api:1", Runtime: "docker", CPUPct: 3.5, MemBytes: 128, MemLimit: 256, Restarts: 2, NetRxBPS: 5}},
	}
	series := HostSampleMetrics(host, sample)
	byName := map[string][]string{}
	for _, s := range series {
		if s.TimestampMS != ts {
			t.Fatalf("sample timestamp = %d, want %d", s.TimestampMS, ts)
		}
		name := ""
		labels := map[string]string{}
		for _, l := range s.Labels {
			if l.Name == "__name__" {
				name = l.Value
			} else {
				labels[l.Name] = l.Value
			}
		}
		byName[name] = append(byName[name], labels["host"])
		if name == "crowsnest_container_cpu_percent" {
			if labels["container"] != "api" || labels["image"] != "api:1" || labels["host"] != "web-1" {
				t.Fatalf("container labels = %#v", labels)
			}
		}
		if name == "node_filesystem_size_bytes" && labels["mountpoint"] != "/" {
			t.Fatalf("filesystem labels = %#v", labels)
		}
	}
	for _, want := range []string{"node_load1", "node_memory_MemTotal_bytes", "node_memory_MemAvailable_bytes", "node_filesystem_size_bytes", "node_cpu_usage_percent", "node_disk_smart_healthy", "crowsnest_host_gpu_util_percent", "crowsnest_container_cpu_percent", "crowsnest_host_cpu_iowait_percent"} {
		if len(byName[want]) == 0 {
			t.Errorf("missing series %s", want)
		}
	}
	empty := HostSampleMetrics(host, &proto.HostSample{TimestampMS: ts, Hostname: "web-1"})
	names := map[string]bool{}
	for _, s := range empty {
		for _, l := range s.Labels {
			if l.Name == "__name__" {
				names[l.Value] = true
			}
		}
	}
	for _, absent := range []string{"crowsnest_host_gpu_util_percent", "node_disk_smart_healthy", "crowsnest_host_battery_percent"} {
		if names[absent] {
			t.Errorf("absent hardware emitted series %s", absent)
		}
	}
}

func TestRemoteWriteFrameSamplesDropsMissingNamesAndProjectLabel(t *testing.T) {
	in := []proto.MetricSample{
		{Labels: []proto.MetricLabel{{Name: "__name__", Value: "local_up"}, {Name: "__crowsnest_project__", Value: "proj_other"}, {Name: "host", Value: "web-1"}}, TimestampMS: 123, Value: 1},
		{Labels: []proto.MetricLabel{{Name: "host", Value: "web-1"}}, TimestampMS: 123, Value: 2},
	}
	out := RemoteWriteFrameSamples(in)
	if len(out) != 1 || out[0].TimestampMS != 123 || out[0].Value != 1 {
		t.Fatalf("converted samples = %+v", out)
	}
	for _, l := range out[0].Labels {
		if l.Name == "__crowsnest_project__" {
			t.Fatalf("project label leaked in %+v", out[0].Labels)
		}
	}
	if !strings.Contains(out[0].Labels[0].Value, "local_up") && !strings.Contains(out[0].Labels[1].Value, "local_up") {
		t.Fatalf("labels = %+v", out[0].Labels)
	}
}
