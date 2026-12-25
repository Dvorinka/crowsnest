package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

// CollectGPUs probes NVIDIA through nvidia-smi and AMD/Intel through DRM sysfs.
func CollectGPUs(ctx context.Context) []proto.GPUSample {
	var samples []proto.GPUSample
	samples = append(samples, nvidiaGPUs(ctx)...)
	samples = append(samples, drmGPUs()...)
	return samples
}

func nvidiaGPUs(ctx context.Context) []proto.GPUSample {
	binary, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(runCtx, binary,
		"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	var samples []proto.GPUSample
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 7 {
			continue
		}
		index, _ := strconv.Atoi(strings.TrimSpace(fields[0]))
		utilization, _ := strconv.ParseFloat(strings.TrimSpace(fields[2]), 64)
		usedMiB, _ := strconv.ParseFloat(strings.TrimSpace(fields[3]), 64)
		totalMiB, _ := strconv.ParseFloat(strings.TrimSpace(fields[4]), 64)
		tempC, _ := strconv.ParseFloat(strings.TrimSpace(fields[5]), 64)
		powerW, _ := strconv.ParseFloat(strings.TrimSpace(fields[6]), 64)
		samples = append(samples, proto.GPUSample{
			Vendor:        "nvidia",
			Name:          strings.TrimSpace(fields[1]),
			Index:         index,
			UtilPct:       round2(utilization),
			MemUsedBytes:  uint64(usedMiB * 1024 * 1024),
			MemTotalBytes: uint64(totalMiB * 1024 * 1024),
			TempC:         round2(tempC),
			PowerW:        round2(powerW),
		})
	}
	return samples
}

func drmGPUs() []proto.GPUSample {
	devices, err := filepath.Glob("/sys/class/drm/card[0-9]*/device")
	if err != nil || len(devices) == 0 {
		return nil
	}
	var samples []proto.GPUSample
	for index, device := range devices {
		switch strings.ToLower(readTrimmed(filepath.Join(device, "vendor"))) {
		case "0x1002":
			busy, hasBusy := readFloat(filepath.Join(device, "gpu_busy_percent"))
			used, _ := readUint(filepath.Join(device, "mem_info_vram_used"))
			total, _ := readUint(filepath.Join(device, "mem_info_vram_total"))
			if !hasBusy && total == 0 {
				continue
			}
			samples = append(samples, proto.GPUSample{
				Vendor:        "amd",
				Name:          "AMD GPU " + strconv.Itoa(index),
				Index:         index,
				UtilPct:       round2(busy),
				MemUsedBytes:  used,
				MemTotalBytes: total,
				TempC:         round2(hwmonTemp(device)),
			})
		case "0x8086":
			current, hasCurrent := readFloat(filepath.Join(filepath.Dir(device), "gt_cur_freq_mhz"))
			maximum, hasMax := readFloat(filepath.Join(filepath.Dir(device), "gt_max_freq_mhz"))
			if !hasCurrent || !hasMax || maximum <= 0 {
				continue
			}
			samples = append(samples, proto.GPUSample{
				Vendor:  "intel",
				Name:    "Intel GPU " + strconv.Itoa(index),
				Index:   index,
				UtilPct: round2(clampPct(current / maximum * 100)),
				TempC:   round2(hwmonTemp(device)),
			})
		}
	}
	return samples
}

func hwmonTemp(device string) float64 {
	probes, err := filepath.Glob(filepath.Join(device, "hwmon", "hwmon*", "temp1_input"))
	if err != nil || len(probes) == 0 {
		return 0
	}
	milliC, ok := readFloat(probes[0])
	if !ok {
		return 0
	}
	return milliC / 1000.0
}

type smartReport struct {
	ModelName   string `json:"model_name"`
	SmartStatus struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature struct {
		Current float64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime struct {
		Hours uint64 `json:"hours"`
	} `json:"power_on_time"`
	NVMe struct {
		PercentageUsed float64 `json:"percentage_used"`
	} `json:"nvme_smart_health_information_log"`
}

// CollectSMART reports SMART health for the unique real block devices in disks.
func CollectSMART(ctx context.Context, disks []proto.DiskSample) []proto.SMARTSample {
	binary, err := exec.LookPath("smartctl")
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var samples []proto.SMARTSample
	for _, disk := range disks {
		device := strings.TrimSpace(disk.Device)
		if !strings.HasPrefix(device, "/dev/") || seen[device] {
			continue
		}
		seen[device] = true
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		output, _ := exec.CommandContext(runCtx, binary, "--json=c", "-H", "-A", device).Output()
		cancel()
		if len(bytes.TrimSpace(output)) == 0 {
			continue
		}
		var report smartReport
		if json.Unmarshal(output, &report) != nil || report.ModelName == "" {
			continue
		}
		samples = append(samples, proto.SMARTSample{
			Device:       device,
			Model:        report.ModelName,
			Healthy:      report.SmartStatus.Passed,
			TempC:        round2(report.Temperature.Current),
			PowerOnHours: report.PowerOnTime.Hours,
			WearPct:      round2(report.NVMe.PercentageUsed),
		})
	}
	return samples
}

// CollectBattery reads the first sysfs battery.
func CollectBattery() *proto.BatterySample {
	matches, err := filepath.Glob("/sys/class/power_supply/BAT*")
	if err != nil || len(matches) == 0 {
		return nil
	}
	dir := matches[0]
	capacity, ok := readFloat(filepath.Join(dir, "capacity"))
	if !ok {
		return nil
	}
	powerMicroW, _ := readFloat(filepath.Join(dir, "power_now"))
	return &proto.BatterySample{
		Present: true,
		Pct:     round2(capacity),
		Status:  strings.ToLower(readTrimmed(filepath.Join(dir, "status"))),
		PowerW:  round2(powerMicroW / 1e6),
	}
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readFloat(path string) (float64, bool) {
	text := readTrimmed(path)
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil
}

func readUint(path string) (uint64, bool) {
	text := readTrimmed(path)
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseUint(text, 10, 64)
	return value, err == nil
}
