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

// Collector captures host, disk, network, temperature and container samples.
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

func round2(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return math.Round(value*100) / 100
}

func subtractClamped(current, previous uint64) uint64 {
	if current < previous {
		return 0
	}
	return current - previous
}

func totalCPUTicks(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal + t.Guest + t.GuestNice
}

// cpuPercentages derives total busy, steal and iowait percentages from two
// cumulative CPU times snapshots.
func cpuPercentages(previous, current cpu.TimesStat) (busyPct, stealPct, ioWaitPct float64) {
	delta := totalCPUTicks(current) - totalCPUTicks(previous)
	if delta <= 0 {
		return 0, 0, 0
	}
	idle := (current.Idle - previous.Idle) + (current.Iowait - previous.Iowait)
	busy := delta - idle
	if busy < 0 {
		busy = 0
	}
	steal := current.Steal - previous.Steal
	if steal < 0 {
		steal = 0
	}
	ioWait := current.Iowait - previous.Iowait
	if ioWait < 0 {
		ioWait = 0
	}
	return round2(clampPct(busy / delta * 100)),
		round2(clampPct(steal / delta * 100)),
		round2(clampPct(ioWait / delta * 100))
}

func clampPct(value float64) float64 {
	switch {
	case value < 0:
		return 0
	case value > 100:
		return 100
	default:
		return value
	}
}

func isVirtualFilesystem(fstype, mountpoint string) bool {
	switch strings.ToLower(fstype) {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "proc", "sysfs", "cgroup", "cgroup2", "devpts", "mqueue", "hugetlbfs", "debugfs", "tracefs", "fusectl", "configfs", "pstore", "bpf", "securityfs", "ramfs", "autofs":
		return true
	}
	for _, prefix := range []string{"/proc", "/sys", "/dev", "/run/docker", "/snap/"} {
		if strings.HasPrefix(mountpoint, prefix) {
			return true
		}
	}
	return false
}

func isVirtualInterface(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"lo", "veth", "br-", "docker", "cni", "flannel", "cali", "tunl"} {
		if lower == prefix || strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func deviceBaseName(device string) string {
	return strings.TrimPrefix(device, "/dev/")
}

// Sample captures one complete host snapshot in a single pass.
func (c *Collector) Sample(ctx context.Context) proto.HostSample {
	now := time.Now()
	sample := proto.HostSample{
		TimestampMS:  now.UnixMilli(),
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		AgentVersion: c.Version,
	}
	if hostname, err := os.Hostname(); err == nil {
		sample.Hostname = hostname
	}
	if info, err := host.InfoWithContext(ctx); err == nil && info != nil {
		if info.Hostname != "" {
			sample.Hostname = info.Hostname
		}
		if info.OS != "" {
			sample.OS = info.OS
		}
		if info.KernelVersion != "" {
			sample.Kernel = info.KernelVersion
		}
		sample.UptimeSeconds = info.Uptime
	}
	if cores, err := cpu.CountsWithContext(ctx, true); err == nil && cores > 0 {
		sample.Cores = cores
	} else {
		sample.Cores = runtime.NumCPU()
	}

	c.mu.Lock()
	elapsed := 0.0
	if !c.prevAt.IsZero() {
		elapsed = now.Sub(c.prevAt).Seconds()
	}
	c.prevAt = now

	if totals, err := cpu.TimesWithContext(ctx, false); err == nil && len(totals) > 0 {
		current := totals[0]
		if totalCPUTicks(c.prevTotal) > 0 {
			sample.CPUPct, sample.CPUStealPct, sample.CPUIOWaitPct = cpuPercentages(c.prevTotal, current)
		}
		c.prevTotal = current
	}
	if perCore, err := cpu.TimesWithContext(ctx, true); err == nil && len(perCore) > 0 {
		if len(c.prevPerCPU) == len(perCore) {
			sample.CPUPerCore = make([]float64, len(perCore))
			for i := range perCore {
				busy, _, _ := cpuPercentages(c.prevPerCPU[i], perCore[i])
				sample.CPUPerCore[i] = busy
			}
		}
		c.prevPerCPU = perCore
	}

	if average, err := load.AvgWithContext(ctx); err == nil && average != nil {
		sample.Load1 = round2(average.Load1)
		sample.Load5 = round2(average.Load5)
		sample.Load15 = round2(average.Load15)
	}
	if memory, err := mem.VirtualMemoryWithContext(ctx); err == nil && memory != nil {
		sample.MemoryBytes = memory.Total
		sample.MemTotalBytes = memory.Total
		sample.MemUsedBytes = memory.Used
		sample.MemAvailBytes = memory.Available
		sample.MemPct = round2(memory.UsedPercent)
	}
	if swap, err := mem.SwapMemoryWithContext(ctx); err == nil && swap != nil {
		sample.SwapTotalBytes = swap.Total
		sample.SwapUsedBytes = swap.Used
		sample.SwapPct = round2(swap.UsedPercent)
	}

	diskCounters, _ := disk.IOCountersWithContext(ctx)
	ioByBase := map[string]disk.IOCountersStat{}
	for name, counters := range diskCounters {
		ioByBase[deviceBaseName(name)] = counters
	}
	if partitions, err := disk.PartitionsWithContext(ctx, false); err == nil {
		seenMounts := map[string]bool{}
		maxUsage := 0.0
		var totalRead, totalWrite float64
		for _, partition := range partitions {
			if isVirtualFilesystem(partition.Fstype, partition.Mountpoint) || seenMounts[partition.Mountpoint] {
				continue
			}
			usage, err := disk.UsageWithContext(ctx, partition.Mountpoint)
			if err != nil || usage == nil || usage.Total == 0 {
				continue
			}
			seenMounts[partition.Mountpoint] = true
			diskSample := proto.DiskSample{
				Device:     partition.Device,
				Mountpoint: partition.Mountpoint,
				FSType:     partition.Fstype,
				TotalBytes: usage.Total,
				UsedBytes:  usage.Used,
				AvailBytes: usage.Free,
				Pct:        round2(usage.UsedPercent),
			}
			if usage.UsedPercent > maxUsage {
				maxUsage = usage.UsedPercent
			}
			base := deviceBaseName(partition.Device)
			if current, ok := ioByBase[base]; ok {
				if previous, had := c.prevDiskIO[base]; had && elapsed > 0 {
					readBytes := subtractClamped(current.ReadBytes, previous.ReadBytes)
					writeBytes := subtractClamped(current.WriteBytes, previous.WriteBytes)
					readOps := subtractClamped(current.ReadCount, previous.ReadCount)
					writeOps := subtractClamped(current.WriteCount, previous.WriteCount)
					readTime := subtractClamped(current.ReadTime, previous.ReadTime)
					writeTime := subtractClamped(current.WriteTime, previous.WriteTime)
					diskSample.ReadBPS = round2(float64(readBytes) / elapsed)
					diskSample.WriteBPS = round2(float64(writeBytes) / elapsed)
					diskSample.ReadIOPS = round2(float64(readOps) / elapsed)
					diskSample.WriteIOPS = round2(float64(writeOps) / elapsed)
					if ops := readOps + writeOps; ops > 0 {
						diskSample.LatencyMS = round2(float64(readTime+writeTime) / float64(ops))
					}
					totalRead += diskSample.ReadBPS
					totalWrite += diskSample.WriteBPS
				}
			}
			sample.Disks = append(sample.Disks, diskSample)
		}
		sort.Slice(sample.Disks, func(i, j int) bool {
			return sample.Disks[i].Mountpoint < sample.Disks[j].Mountpoint
		})
		sample.DiskPct = round2(maxUsage)
		sample.DiskReadBPS = round2(totalRead)
		sample.DiskWriteBPS = round2(totalWrite)
	}
	c.prevDiskIO = ioByBase

	if networkCounters, err := gnet.IOCountersWithContext(ctx, true); err == nil {
		nextNet := make(map[string]gnet.IOCountersStat, len(networkCounters))
		var totalRx, totalTx float64
		for _, counter := range networkCounters {
			if isVirtualInterface(counter.Name) {
				continue
			}
			nextNet[counter.Name] = counter
			netSample := proto.NetSample{Iface: counter.Name}
			if previous, had := c.prevNetIO[counter.Name]; had && elapsed > 0 {
				netSample.RxBPS = round2(float64(subtractClamped(counter.BytesRecv, previous.BytesRecv)) / elapsed)
				netSample.TxBPS = round2(float64(subtractClamped(counter.BytesSent, previous.BytesSent)) / elapsed)
				totalRx += netSample.RxBPS
				totalTx += netSample.TxBPS
			}
			sample.Net = append(sample.Net, netSample)
		}
		c.prevNetIO = nextNet
		sort.Slice(sample.Net, func(i, j int) bool {
			return sample.Net[i].Iface < sample.Net[j].Iface
		})
		sample.NetRxBPS = round2(totalRx)
		sample.NetTxBPS = round2(totalTx)
	}
	c.mu.Unlock()

	if temperatures, err := sensors.TemperaturesWithContext(ctx); err == nil {
		for _, reading := range temperatures {
			if reading.Temperature <= 0 || math.IsNaN(reading.Temperature) {
				continue
			}
			sensor := strings.TrimSpace(reading.SensorKey)
			if sensor == "" {
				continue
			}
			sample.Temps = append(sample.Temps, proto.TempSample{Sensor: sensor, Celsius: round2(reading.Temperature)})
			if len(sample.Temps) >= 32 {
				break
			}
		}
	}

	sample.GPUs = CollectGPUs(ctx)
	if !c.SkipSMART {
		sample.SMART = CollectSMART(ctx, sample.Disks)
	}
	sample.Battery = CollectBattery()
	if c.docker != nil {
		sample.Containers = c.docker.Collect(ctx)
	}
	return sample
}
