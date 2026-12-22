// Ported from henrygd/beszel agent/system.go (MIT, henrygd).
package collect

import (
	"context"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

type Collector struct {
	Version      string
	DockerSocket string
	SkipSMART    bool

	mu         sync.Mutex
	prevAt     time.Time
	prevTotal  cpu.TimesStat
	prevPerCPU []cpu.TimesStat
	prevDiskIO map[string]disk.IOCountersStat
	prevNetIO  map[string]gnet.IOCountersStat
	docker     *DockerCollector
}

func New(version, dockerSocket string) *Collector {
	return &Collector{
		Version:      version,
		DockerSocket: dockerSocket,
		prevDiskIO:   map[string]disk.IOCountersStat{},
		prevNetIO:    map[string]gnet.IOCountersStat{},
		docker:       NewDockerCollector(dockerSocket),
	}
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func cpuTotalTicks(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal + t.Guest + t.GuestNice
}

func cpuUsagePct(prev, cur cpu.TimesStat) (total, steal, iowait float64) {
	dt := cpuTotalTicks(cur) - cpuTotalTicks(prev)
	if dt <= 0 {
		return 0, 0, 0
	}
	dIdle := (cur.Idle - prev.Idle) + (cur.Iowait - prev.Iowait)
	busy := dt - dIdle
	if busy < 0 {
		busy = 0
	}
	dSteal := cur.Steal - prev.Steal
	if dSteal < 0 {
		dSteal = 0
	}
	dIOWait := cur.Iowait - prev.Iowait
	if dIOWait < 0 {
		dIOWait = 0
	}
	return round2(clampPct(busy / dt * 100)), round2(clampPct(dSteal / dt * 100)), round2(clampPct(dIOWait / dt * 100))
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func skipMount(fstype, mount string) bool {
	fs := strings.ToLower(fstype)
	switch fs {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "proc", "sysfs", "cgroup", "cgroup2", "devpts", "mqueue", "hugetlbfs", "debugfs", "tracefs", "fusectl", "configfs", "pstore", "bpf", "securityfs", "ramfs", "autofs":
		return true
	}
	if strings.HasPrefix(mount, "/proc") || strings.HasPrefix(mount, "/sys") || strings.HasPrefix(mount, "/dev") || strings.HasPrefix(mount, "/run/docker") || strings.HasPrefix(mount, "/snap/") {
		return true
	}
	return false
}

func skipIface(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range []string{"lo", "veth", "br-", "docker", "cni", "flannel", "cali", "tunl"} {
		if lower == p || strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func baseDevice(dev string) string {
	dev = strings.TrimPrefix(dev, "/dev/")
	return dev
}

// Sample captures one full host snapshot (plus containers when a socket exists).
func (c *Collector) Sample(ctx context.Context) proto.HostSample {
	now := time.Now()
	s := proto.HostSample{
		TimestampMS:  now.UnixMilli(),
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		AgentVersion: c.Version,
	}
	if hn, err := os.Hostname(); err == nil {
		s.Hostname = hn
	}
	if hi, err := host.InfoWithContext(ctx); err == nil && hi != nil {
		if hi.Hostname != "" {
			s.Hostname = hi.Hostname
		}
		if hi.OS != "" {
			s.OS = hi.OS
		}
		if hi.KernelVersion != "" {
			s.Kernel = hi.KernelVersion
		}
		s.UptimeSeconds = hi.Uptime
	}
	if cores, err := cpu.CountsWithContext(ctx, true); err == nil && cores > 0 {
		s.Cores = cores
	} else {
		s.Cores = runtime.NumCPU()
	}

	c.mu.Lock()
	elapsed := 0.0
	if !c.prevAt.IsZero() {
		elapsed = now.Sub(c.prevAt).Seconds()
	}
	c.prevAt = now

	if totals, err := cpu.TimesWithContext(ctx, false); err == nil && len(totals) > 0 {
		cur := totals[0]
		if cpuTotalTicks(c.prevTotal) > 0 {
			s.CPUPct, s.CPUStealPct, s.CPUIOWaitPct = cpuUsagePct(c.prevTotal, cur)
		}
		c.prevTotal = cur
	}
	if per, err := cpu.TimesWithContext(ctx, true); err == nil && len(per) > 0 {
		if len(c.prevPerCPU) == len(per) {
			s.CPUPerCore = make([]float64, len(per))
			for i := range per {
				u, _, _ := cpuUsagePct(c.prevPerCPU[i], per[i])
				s.CPUPerCore[i] = u
			}
		}
		c.prevPerCPU = per
	}

	if avg, err := load.AvgWithContext(ctx); err == nil && avg != nil {
		s.Load1 = round2(avg.Load1)
		s.Load5 = round2(avg.Load5)
		s.Load15 = round2(avg.Load15)
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		s.MemoryBytes = vm.Total
		s.MemTotalBytes = vm.Total
		s.MemUsedBytes = vm.Used
		s.MemAvailBytes = vm.Available
		s.MemPct = round2(vm.UsedPercent)
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw != nil {
		s.SwapTotalBytes = sw.Total
		s.SwapUsedBytes = sw.Used
		s.SwapPct = round2(sw.UsedPercent)
	}

	diskIO, _ := disk.IOCountersWithContext(ctx)
	ioByBase := map[string]disk.IOCountersStat{}
	for name, st := range diskIO {
		ioByBase[baseDevice(name)] = st
	}
	if parts, err := disk.PartitionsWithContext(ctx, false); err == nil {
		seenMount := map[string]bool{}
		maxPct := 0.0
		var sumReadBPS, sumWriteBPS float64
		for _, p := range parts {
			if skipMount(p.Fstype, p.Mountpoint) || seenMount[p.Mountpoint] {
				continue
			}
			u, err := disk.UsageWithContext(ctx, p.Mountpoint)
			if err != nil || u == nil || u.Total == 0 {
				continue
			}
			seenMount[p.Mountpoint] = true
			ds := proto.DiskSample{
				Device:     p.Device,
				Mountpoint: p.Mountpoint,
				FSType:     p.Fstype,
				TotalBytes: u.Total,
				UsedBytes:  u.Used,
				AvailBytes: u.Free,
				Pct:        round2(u.UsedPercent),
			}
			if u.UsedPercent > maxPct {
				maxPct = u.UsedPercent
			}
			bdev := baseDevice(p.Device)
			if cur, ok := ioByBase[bdev]; ok {
				if prev, had := c.prevDiskIO[bdev]; had && elapsed > 0 {
					dReadBytes := deltaU64(cur.ReadBytes, prev.ReadBytes)
					dWriteBytes := deltaU64(cur.WriteBytes, prev.WriteBytes)
					dReadCnt := deltaU64(cur.ReadCount, prev.ReadCount)
					dWriteCnt := deltaU64(cur.WriteCount, prev.WriteCount)
					dReadTime := deltaU64(cur.ReadTime, prev.ReadTime)
					dWriteTime := deltaU64(cur.WriteTime, prev.WriteTime)
					ds.ReadBPS = round2(float64(dReadBytes) / elapsed)
					ds.WriteBPS = round2(float64(dWriteBytes) / elapsed)
					ds.ReadIOPS = round2(float64(dReadCnt) / elapsed)
					ds.WriteIOPS = round2(float64(dWriteCnt) / elapsed)
					if ops := dReadCnt + dWriteCnt; ops > 0 {
						ds.LatencyMS = round2(float64(dReadTime+dWriteTime) / float64(ops))
					}
					sumReadBPS += ds.ReadBPS
					sumWriteBPS += ds.WriteBPS
				}
			}
			s.Disks = append(s.Disks, ds)
		}
		sort.Slice(s.Disks, func(i, j int) bool { return s.Disks[i].Mountpoint < s.Disks[j].Mountpoint })
		s.DiskPct = round2(maxPct)
		s.DiskReadBPS = round2(sumReadBPS)
		s.DiskWriteBPS = round2(sumWriteBPS)
	}
	c.prevDiskIO = ioByBase

	if netIO, err := gnet.IOCountersWithContext(ctx, true); err == nil {
		nextNet := make(map[string]gnet.IOCountersStat, len(netIO))
		var sumRx, sumTx float64
		for _, n := range netIO {
			if skipIface(n.Name) {
				continue
			}
			nextNet[n.Name] = n
			ns := proto.NetSample{Iface: n.Name}
			if prev, had := c.prevNetIO[n.Name]; had && elapsed > 0 {
				ns.RxBPS = round2(float64(deltaU64(n.BytesRecv, prev.BytesRecv)) / elapsed)
				ns.TxBPS = round2(float64(deltaU64(n.BytesSent, prev.BytesSent)) / elapsed)
				sumRx += ns.RxBPS
				sumTx += ns.TxBPS
			}
			s.Net = append(s.Net, ns)
		}
		c.prevNetIO = nextNet
		sort.Slice(s.Net, func(i, j int) bool { return s.Net[i].Iface < s.Net[j].Iface })
		s.NetRxBPS = round2(sumRx)
		s.NetTxBPS = round2(sumTx)
	}
	c.mu.Unlock()

	if temps, err := sensors.TemperaturesWithContext(ctx); err == nil {
		for _, t := range temps {
			if t.Temperature <= 0 || math.IsNaN(t.Temperature) {
				continue
			}
			name := strings.TrimSpace(t.SensorKey)
			if name == "" {
				continue
			}
			s.Temps = append(s.Temps, proto.TempSample{Sensor: name, Celsius: round2(t.Temperature)})
			if len(s.Temps) >= 32 {
				break
			}
		}
	}

	s.GPUs = CollectGPUs(ctx)
	if !c.SkipSMART {
		s.SMART = CollectSMART(ctx, s.Disks)
	}
	s.Battery = CollectBattery()
	if c.docker != nil {
		s.Containers = c.docker.Collect(ctx)
	}
	return s
}

func deltaU64(cur, prev uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}
