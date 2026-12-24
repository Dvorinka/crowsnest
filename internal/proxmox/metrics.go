package proxmox

import (
	"math"
	"sync"
	"time"
)

// DiskScopeRootfs labels the disk scope Proxmox reports for LXC guests:
// the container rootfs.
const DiskScopeRootfs = "rootfs"

// CPUUsage converts a Proxmox cpu fraction and an allocated core count into
// used cores and utilization relative to allocated capacity. ok is false
// when the inputs cannot describe a valid measurement.
func CPUUsage(cpuFraction float64, allocatedCPUs int) (usedCores, utilization float64, ok bool) {
	if allocatedCPUs <= 0 || cpuFraction < 0 || math.IsNaN(cpuFraction) || math.IsInf(cpuFraction, 0) {
		return 0, 0, false
	}
	return cpuFraction * float64(allocatedCPUs), cpuFraction, true
}

// Sample is one poll observation of a guest, ready for the metrics store.
type Sample struct {
	Key       string
	Timestamp time.Time
	Status    string

	CPUs           int
	CPUUsedCores   float64
	CPUUtilization float64 // fraction of allocated capacity
	CPUOK          bool

	MemoryUsedBytes int64
	MemoryMaxBytes  int64
	SwapUsedBytes   int64
	SwapMaxBytes    int64
	DiskUsedBytes   int64
	DiskMaxBytes    int64
	DiskScope       string // DiskScopeRootfs

	// Cumulative counters since boot; rates derive from their deltas.
	NetInBytes     int64
	NetOutBytes    int64
	DiskReadBytes  int64
	DiskWriteBytes int64
	// CountersValid reports whether the counters may be used for rates:
	// present in the response and the guest was running.
	CountersValid bool

	UptimeSeconds int64
}

// SampleFromStatus converts a direct guest measurement into a store-ready
// sample under the given identity key (connection + kind + VMID).
func SampleFromStatus(key string, st GuestStatus) Sample {
	used, utilization, cpuOK := CPUUsage(st.CPU, st.CPUs)
	running := st.Status == "running"
	return Sample{
		Key:             key,
		Timestamp:       st.Timestamp,
		Status:          st.Status,
		CPUs:            st.CPUs,
		CPUUsedCores:    used,
		CPUUtilization:  utilization,
		CPUOK:           cpuOK && running,
		MemoryUsedBytes: st.MemoryUsedBytes,
		MemoryMaxBytes:  st.MemoryMaxBytes,
		SwapUsedBytes:   st.SwapUsedBytes,
		SwapMaxBytes:    st.SwapMaxBytes,
		DiskUsedBytes:   st.DiskUsedBytes,
		DiskMaxBytes:    st.DiskMaxBytes,
		DiskScope:       DiskScopeRootfs,
		NetInBytes:      st.NetInBytes,
		NetOutBytes:     st.NetOutBytes,
		DiskReadBytes:   st.DiskReadBytes,
		DiskWriteBytes:  st.DiskWriteBytes,
		CountersValid:   st.CountersValid && running,
		UptimeSeconds:   st.UptimeSeconds,
	}
}

// Rates holds per-second counter rates between two samples. Each counter
// carries its own validity flag: a counter that reset or was absent reports
// false while the others still produce rates.
type Rates struct {
	Elapsed      time.Duration
	NetInBps     float64
	NetOutBps    float64
	DiskReadBps  float64
	DiskWriteBps float64
	NetInOK      bool
	NetOutOK     bool
	DiskReadOK   bool
	DiskWriteOK  bool
}

// AnyOK reports whether at least one counter produced a valid rate.
func (r Rates) AnyOK() bool {
	return r.NetInOK || r.NetOutOK || r.DiskReadOK || r.DiskWriteOK
}

// counterRate derives a per-second rate from a counter delta. A counter
// that went backwards reset and reports no rate, never a negative one.
func counterRate(prev, cur int64, seconds float64) (float64, bool) {
	if cur < prev {
		return 0, false
	}
	return float64(cur-prev) / seconds, true
}

// CounterRates computes per-second counter rates between two samples of the
// same guest. Rates are unavailable when either sample lacks valid
// counters, the elapsed time is not positive, or the guest uptime went
// backwards (a restart resets every counter).
func CounterRates(prev, cur Sample) Rates {
	var r Rates
	if !prev.CountersValid || !cur.CountersValid {
		return r
	}
	elapsed := cur.Timestamp.Sub(prev.Timestamp)
	if elapsed <= 0 {
		return r
	}
	r.Elapsed = elapsed
	if cur.UptimeSeconds < prev.UptimeSeconds {
		// The guest restarted between samples: every counter reset.
		return r
	}
	seconds := elapsed.Seconds()
	r.NetInBps, r.NetInOK = counterRate(prev.NetInBytes, cur.NetInBytes, seconds)
	r.NetOutBps, r.NetOutOK = counterRate(prev.NetOutBytes, cur.NetOutBytes, seconds)
	r.DiskReadBps, r.DiskReadOK = counterRate(prev.DiskReadBytes, cur.DiskReadBytes, seconds)
	r.DiskWriteBps, r.DiskWriteOK = counterRate(prev.DiskWriteBytes, cur.DiskWriteBytes, seconds)
	return r
}

// DeltaTracker remembers the previous sample per guest key so a poller can
// turn counter readings into rates. It is safe for concurrent use.
type DeltaTracker struct {
	mu   sync.Mutex
	prev map[string]Sample
}

// NewDeltaTracker returns an empty tracker.
func NewDeltaTracker() *DeltaTracker {
	return &DeltaTracker{prev: make(map[string]Sample)}
}

// Observe stores cur as the latest sample for key and returns the rates
// versus the previous sample. The first observation for a key returns zero
// Rates because no previous sample exists.
func (t *DeltaTracker) Observe(key string, cur Sample) Rates {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.prev == nil {
		t.prev = make(map[string]Sample)
	}
	prev, ok := t.prev[key]
	t.prev[key] = cur
	if !ok {
		return Rates{}
	}
	return CounterRates(prev, cur)
}

// Forget drops the stored sample for key, e.g. when a guest is retired or a
// stop/start transition was observed out of band.
func (t *DeltaTracker) Forget(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.prev, key)
}
