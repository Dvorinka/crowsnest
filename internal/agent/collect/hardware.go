// Ported from henrygd/beszel agent/gpu.go, smart.go, and battery.go (MIT, henrygd).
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

func CollectGPUs(ctx context.Context) []proto.GPUSample {
	var out []proto.GPUSample
	out = append(out, collectNvidiaGPUs(ctx)...)
	out = append(out, collectSysfsGPUs()...)
	return out
}

func collectNvidiaGPUs(ctx context.Context) []proto.GPUSample {
	bin, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin,
		"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
		"--format=csv,noheader,nounits")
	raw, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []proto.GPUSample
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(line, ",")
		if len(parts) < 7 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		util, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		memUsedMiB, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
		memTotalMiB, _ := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64)
		tempC, _ := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64)
		powerW, _ := strconv.ParseFloat(strings.TrimSpace(parts[6]), 64)
		out = append(out, proto.GPUSample{
			Vendor:        "nvidia",
			Name:          strings.TrimSpace(parts[1]),
			Index:         idx,
			UtilPct:       round2(util),
			MemUsedBytes:  uint64(memUsedMiB * 1024 * 1024),
			MemTotalBytes: uint64(memTotalMiB * 1024 * 1024),
			TempC:         round2(tempC),
			PowerW:        round2(powerW),
		})
	}
	return out
}

func collectSysfsGPUs() []proto.GPUSample {
	cards, err := filepath.Glob("/sys/class/drm/card[0-9]*/device")
	if err != nil || len(cards) == 0 {
		return nil
	}
	var out []proto.GPUSample
	for i, dev := range cards {
		vendorHex := strings.ToLower(readTrimmed(filepath.Join(dev, "vendor")))
		switch vendorHex {
		case "0x1002": // AMD
			busy, ok := readFloat(filepath.Join(dev, "gpu_busy_percent"))
			memUsed, _ := readUint(filepath.Join(dev, "mem_info_vram_used"))
			memTotal, _ := readUint(filepath.Join(dev, "mem_info_vram_total"))
			if !ok && memTotal == 0 {
				continue
			}
			temp := readHwmonTemp(dev)
			out = append(out, proto.GPUSample{
				Vendor:        "amd",
				Name:          "AMD GPU " + strconv.Itoa(i),
				Index:         i,
				UtilPct:       round2(busy),
				MemUsedBytes:  memUsed,
				MemTotalBytes: memTotal,
				TempC:         round2(temp),
			})
		case "0x8086": // Intel
			curFreq, ok1 := readFloat(filepath.Join(filepath.Dir(dev), "gt_cur_freq_mhz"))
			maxFreq, ok2 := readFloat(filepath.Join(filepath.Dir(dev), "gt_max_freq_mhz"))
			if !ok1 || !ok2 || maxFreq <= 0 {
				continue
			}
			out = append(out, proto.GPUSample{
				Vendor:  "intel",
				Name:    "Intel GPU " + strconv.Itoa(i),
				Index:   i,
				UtilPct: round2(clampPct(curFreq / maxFreq * 100)),
				TempC:   round2(readHwmonTemp(dev)),
			})
		}
	}
	return out
}

func readHwmonTemp(devDir string) float64 {
	matches, err := filepath.Glob(filepath.Join(devDir, "hwmon", "hwmon*", "temp1_input"))
	if err != nil || len(matches) == 0 {
		return 0
	}
	v, ok := readFloat(matches[0])
	if !ok {
		return 0
	}
	return v / 1000.0
}

type smartctlJSON struct {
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
	NVMeHealth struct {
		PercentageUsed float64 `json:"percentage_used"`
	} `json:"nvme_smart_health_information_log"`
}

func CollectSMART(ctx context.Context, disks []proto.DiskSample) []proto.SMARTSample {
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []proto.SMARTSample
	for _, d := range disks {
		dev := strings.TrimSpace(d.Device)
		if !strings.HasPrefix(dev, "/dev/") || seen[dev] {
			continue
		}
		seen[dev] = true
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		cmd := exec.CommandContext(runCtx, bin, "--json=c", "-H", "-A", dev)
		raw, _ := cmd.Output()
		cancel()
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var parsed smartctlJSON
		if json.Unmarshal(raw, &parsed) != nil || parsed.ModelName == "" {
			continue
		}
		out = append(out, proto.SMARTSample{
			Device:       dev,
			Model:        parsed.ModelName,
			Healthy:      parsed.SmartStatus.Passed,
			TempC:        round2(parsed.Temperature.Current),
			PowerOnHours: parsed.PowerOnTime.Hours,
			WearPct:      round2(parsed.NVMeHealth.PercentageUsed),
		})
	}
	return out
}

func CollectBattery() *proto.BatterySample {
	matches, err := filepath.Glob("/sys/class/power_supply/BAT*")
	if err != nil || len(matches) == 0 {
		return nil
	}
	dir := matches[0]
	pct, ok := readFloat(filepath.Join(dir, "capacity"))
	if !ok {
		return nil
	}
	status := readTrimmed(filepath.Join(dir, "status"))
	powerUW, _ := readFloat(filepath.Join(dir, "power_now"))
	return &proto.BatterySample{
		Present: true,
		Pct:     round2(pct),
		Status:  strings.ToLower(status),
		PowerW:  round2(powerUW / 1e6),
	}
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readFloat(path string) (float64, bool) {
	s := readTrimmed(path)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func readUint(path string) (uint64, bool) {
	s := readTrimmed(path)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 64)
	return v, err == nil
}
