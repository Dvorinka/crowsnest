package proxmox

import (
	"fmt"
	"math"
	"sync"
	"testing"
	"time"
)

func TestCPUUsage(t *testing.T) {
	used, util, ok := CPUUsage(0.25, 4)
	if !ok || used != 1.0 || util != 0.25 {
		t.Errorf("CPUUsage(0.25, 4) = %v, %v, %v", used, util, ok)
	}
	used, util, ok = CPUUsage(1.5, 2)
	if !ok || used != 3.0 || util != 1.5 {
		t.Errorf("CPUUsage(1.5, 2) = %v, %v, %v", used, util, ok)
	}
	used, _, ok = CPUUsage(0, 2)
	if !ok || used != 0 {
		t.Errorf("CPUUsage(0, 2) = %v, %v", used, ok)
	}
	for _, tc := range []struct {
		fraction float64
		cpus     int
	}{
		{0.5, 0},
		{0.5, -2},
		{-0.1, 2},
		{math.NaN(), 2},
		{math.Inf(1), 2},
	} {
		if _, _, ok := CPUUsage(tc.fraction, tc.cpus); ok {
			t.Errorf("CPUUsage(%v, %d) should not be ok", tc.fraction, tc.cpus)
		}
	}
}

// sampleAt builds a running sample with valid counters at ts.
func sampleAt(ts time.Time, uptime int64, netin, netout, diskread, diskwrite int64) Sample {
	return Sample{
		Key:            "conn/lxc/100",
		Timestamp:      ts,
		Status:         "running",
		NetInBytes:     netin,
		NetOutBytes:    netout,
		DiskReadBytes:  diskread,
		DiskWriteBytes: diskwrite,
		CountersValid:  true,
		UptimeSeconds:  uptime,
	}
}

func TestCounterRates(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prev := sampleAt(t0, 100, 1000, 500, 100, 50)
	cur := sampleAt(t0.Add(10*time.Second), 110, 2000, 1500, 300, 50)

	r := CounterRates(prev, cur)
	if r.Elapsed != 10*time.Second || !r.AnyOK() {
		t.Fatalf("rates = %+v", r)
	}
	if !r.NetInOK || r.NetInBps != 100 ||
		!r.NetOutOK || r.NetOutBps != 100 ||
		!r.DiskReadOK || r.DiskReadBps != 20 ||
		!r.DiskWriteOK || r.DiskWriteBps != 0 {
		t.Errorf("rates = %+v", r)
	}

	t.Run("counter reset", func(t *testing.T) {
		reset := sampleAt(t0.Add(10*time.Second), 110, 500, 1500, 300, 60)
		r := CounterRates(prev, reset)
		if r.NetInOK || r.NetInBps != 0 {
			t.Errorf("reset netin should be unavailable, never negative: %+v", r)
		}
		if !r.NetOutOK || r.NetOutBps != 100 ||
			!r.DiskReadOK || r.DiskReadBps != 20 ||
			!r.DiskWriteOK || r.DiskWriteBps != 1 {
			t.Errorf("other counters should survive the reset: %+v", r)
		}
	})

	t.Run("uptime regression resets all", func(t *testing.T) {
		restarted := sampleAt(t0.Add(10*time.Second), 5, 2000, 1500, 300, 60)
		r := CounterRates(prev, restarted)
		if r.AnyOK() {
			t.Errorf("restart should invalidate all rates: %+v", r)
		}
		if r.Elapsed != 10*time.Second {
			t.Errorf("elapsed = %v", r.Elapsed)
		}
	})

	t.Run("zero elapsed", func(t *testing.T) {
		same := sampleAt(t0, 100, 2000, 1500, 300, 60)
		if r := CounterRates(prev, same); r.AnyOK() || r.Elapsed != 0 {
			t.Errorf("zero elapsed = %+v", r)
		}
	})

	t.Run("negative elapsed", func(t *testing.T) {
		earlier := sampleAt(t0.Add(-time.Second), 100, 2000, 1500, 300, 60)
		if r := CounterRates(prev, earlier); r.AnyOK() {
			t.Errorf("negative elapsed = %+v", r)
		}
	})

	t.Run("counters absent", func(t *testing.T) {
		blank := sampleAt(t0.Add(10*time.Second), 110, 0, 0, 0, 0)
		blank.CountersValid = false
		if r := CounterRates(prev, blank); r.AnyOK() {
			t.Errorf("absent current counters = %+v", r)
		}
		if r := CounterRates(blank, cur); r.AnyOK() {
			t.Errorf("absent previous counters = %+v", r)
		}
	})
}

func TestDeltaTracker(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var tr DeltaTracker // the zero value must be usable

	first := sampleAt(t0, 100, 1000, 500, 100, 50)
	if r := tr.Observe("conn/lxc/100", first); r.AnyOK() || r.Elapsed != 0 {
		t.Errorf("first observation = %+v, want no rates", r)
	}
	second := sampleAt(t0.Add(10*time.Second), 110, 2000, 1500, 300, 50)
	r := tr.Observe("conn/lxc/100", second)
	if !r.NetInOK || r.NetInBps != 100 || !r.NetOutOK || r.NetOutBps != 100 {
		t.Errorf("second observation = %+v", r)
	}
	// A different key has no history.
	if r := tr.Observe("conn/lxc/101", second); r.AnyOK() {
		t.Errorf("unknown key = %+v", r)
	}
	tr.Forget("conn/lxc/100")
	if r := tr.Observe("conn/lxc/100", second); r.AnyOK() {
		t.Errorf("after Forget = %+v", r)
	}
}

func TestDeltaTrackerConcurrent(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tr := NewDeltaTracker()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			key := fmt.Sprintf("conn/lxc/%d", 100+g)
			for i := 0; i < 100; i++ {
				s := sampleAt(t0.Add(time.Duration(i)*time.Second), int64(100+i), int64(1000+i*10), 0, 0, 0)
				tr.Observe(key, s)
			}
		}(g)
	}
	wg.Wait()
}

func TestSampleFromStatus(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	running := GuestStatus{
		Node: "pve1", VMID: 100, Status: "running", CPUs: 2, CPU: 0.25,
		MemoryUsedBytes: 100, MemoryMaxBytes: 200,
		SwapUsedBytes: 1, SwapMaxBytes: 2,
		DiskUsedBytes: 300, DiskMaxBytes: 400,
		NetInBytes: 1000, NetOutBytes: 2000, DiskReadBytes: 3000, DiskWriteBytes: 4000,
		CountersValid: true, UptimeSeconds: 60, Timestamp: ts,
	}
	s := SampleFromStatus("conn/lxc/100", running)
	if s.Key != "conn/lxc/100" || !s.Timestamp.Equal(ts) || s.Status != "running" {
		t.Errorf("identity = %+v", s)
	}
	if DiskScopeRootfs != "rootfs" {
		t.Errorf("DiskScopeRootfs = %q", DiskScopeRootfs)
	}
	if s.DiskScope != "rootfs" {
		t.Errorf("disk scope = %q", s.DiskScope)
	}
	if !s.CPUOK || s.CPUUsedCores != 0.5 || s.CPUUtilization != 0.25 {
		t.Errorf("cpu = %+v", s)
	}
	if !s.CountersValid || s.NetInBytes != 1000 || s.NetOutBytes != 2000 ||
		s.DiskReadBytes != 3000 || s.DiskWriteBytes != 4000 {
		t.Errorf("counters = %+v", s)
	}
	if s.MemoryUsedBytes != 100 || s.MemoryMaxBytes != 200 ||
		s.SwapUsedBytes != 1 || s.SwapMaxBytes != 2 ||
		s.DiskUsedBytes != 300 || s.DiskMaxBytes != 400 || s.UptimeSeconds != 60 {
		t.Errorf("gauges = %+v", s)
	}

	// A stopped guest keeps its gauges but carries no CPU or counter
	// validity, even when the response included counters.
	stopped := running
	stopped.Status = "stopped"
	stopped.CPU = 0
	s = SampleFromStatus("conn/lxc/100", stopped)
	if s.CPUOK || s.CountersValid {
		t.Errorf("stopped sample should not carry cpu or counter validity: %+v", s)
	}
	if s.DiskScope != "rootfs" || s.MemoryUsedBytes != 100 {
		t.Errorf("stopped gauges = %+v", s)
	}

	noCPUs := running
	noCPUs.CPUs = 0
	if s := SampleFromStatus("conn/lxc/100", noCPUs); s.CPUOK {
		t.Errorf("zero CPUs should not be ok: %+v", s)
	}
}
