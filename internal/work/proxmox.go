package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/proxmox"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	proxmoxStatusConcurrency = 4
	proxmoxPollMaxBackoff    = 15 * time.Minute
	proxmoxMinPollInterval   = 10 * time.Second
)

// ProxmoxPoller schedules project Proxmox connections in the worker loop. It
// tracks in-flight connections, applies jitter and failure backoff, and keeps
// one counter delta tracker per guest key across polls.
type ProxmoxPoller struct {
	mu       sync.Mutex
	tracker  *proxmox.DeltaTracker
	next     map[string]time.Time
	failures map[string]int
	inflight map[string]bool
	seen     map[string]time.Time
}

// NewProxmoxPoller returns a poller with an empty schedule.
func NewProxmoxPoller() *ProxmoxPoller {
	return &ProxmoxPoller{
		tracker:  proxmox.NewDeltaTracker(),
		next:     map[string]time.Time{},
		failures: map[string]int{},
		inflight: map[string]bool{},
		seen:     map[string]time.Time{},
	}
}

// noteConfigLocked clears failure backoff when a connection's configuration
// changes, so an edited origin or token is retried on the next tick instead of
// waiting out the old failure delay. The caller must hold p.mu.
func (p *ProxmoxPoller) noteConfigLocked(conn store.ProxmoxConnection) {
	if prev, ok := p.seen[conn.ID]; ok && prev.Equal(conn.UpdatedAt) {
		return
	}
	p.seen[conn.ID] = conn.UpdatedAt
	delete(p.next, conn.ID)
	p.failures[conn.ID] = 0
}

// Tick starts due connections asynchronously, bounded by each connection's
// inflight guard. It never blocks the metrics ticker on remote API calls.
func (p *ProxmoxPoller) Tick(ctx context.Context, d Deps, now time.Time) {
	if d.Store == nil {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	resolvedConnections, err := PollProxmoxTasks(ctx, d, now)
	if err != nil && !errors.Is(err, context.Canceled) {
		d.logWarn("poll proxmox tasks", "error", err)
	}
	if len(resolvedConnections) > 0 {
		p.mu.Lock()
		for connID := range resolvedConnections {
			// Reconcile guest state on this tick rather than waiting out the
			// connection interval after a terminal provider task.
			delete(p.next, connID)
		}
		p.mu.Unlock()
	}
	connections, err := d.Store.ListAllProxmoxConnections(ctx)
	if err != nil {
		d.logWarn("list proxmox connections", "error", err)
		return
	}
	for _, conn := range connections {
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.noteConfigLocked(conn)
		due := !p.inflight[conn.ID]
		if due {
			if at, ok := p.next[conn.ID]; ok && now.Before(at) {
				due = false
			}
		}
		if due {
			p.inflight[conn.ID] = true
		}
		p.mu.Unlock()
		if !due {
			continue
		}
		go func(conn store.ProxmoxConnection) {
			err := PollProxmoxConnection(ctx, d, conn, now, p.tracker)
			p.mu.Lock()
			p.inflight[conn.ID] = false
			interval := time.Duration(conn.PollIntervalSeconds) * time.Second
			if interval < proxmoxMinPollInterval {
				interval = 30 * time.Second
			}
			failures := p.failures[conn.ID]
			if err != nil {
				failures++
				p.failures[conn.ID] = failures
			} else {
				failures = 0
				p.failures[conn.ID] = 0
			}
			p.next[conn.ID] = now.Add(proxmoxPollDelay(interval, failures, rand.Float64()))
			p.mu.Unlock()
		}(conn)
	}
}

// proxmoxPollDelay returns interval plus up to 10% jitter on success, or
// exponential backoff capped at 15 minutes after failures.
func proxmoxPollDelay(interval time.Duration, failures int, jitterFraction float64) time.Duration {
	if interval < proxmoxMinPollInterval {
		interval = 30 * time.Second
	}
	if failures > 0 {
		shift := failures
		if shift > 8 {
			shift = 8
		}
		delay := interval * time.Duration(1<<shift)
		if delay > proxmoxPollMaxBackoff {
			delay = proxmoxPollMaxBackoff
		}
		return delay
	}
	if jitterFraction < 0 {
		jitterFraction = 0
	}
	if jitterFraction > 1 {
		jitterFraction = 1
	}
	return interval + time.Duration(float64(interval)*0.1*jitterFraction)
}

// ParseProxmoxTokenRef resolves a tokenid=secret reference from a server-side
// environment variable. Errors name the variable, never its value.
func ParseProxmoxTokenRef(envName string) (string, string, error) {
	return parseProxmoxTokenRef(envName)
}

// parseProxmoxTokenRef reads a tokenid=secret reference from the named
// server-side environment variable. Errors name the variable, never its value.
func parseProxmoxTokenRef(envName string) (string, string, error) {
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return "", "", fmt.Errorf("proxmox: token environment variable %s is not set", envName)
	}
	id, secret, ok := strings.Cut(raw, "=")
	id = strings.TrimSpace(id)
	secret = strings.TrimSpace(secret)
	if !ok || id == "" || secret == "" {
		return "", "", fmt.Errorf("proxmox: token environment variable %s must contain tokenid=secret", envName)
	}
	return id, secret, nil
}

func proxmoxBaseLabels(connectionID string, vmid int, kind string) []metrics.Label {
	return []metrics.Label{
		{Name: "connection_id", Value: connectionID},
		{Name: "vmid", Value: strconv.Itoa(vmid)},
		{Name: "kind", Value: kind},
	}
}

func proxmoxMetric(tsMS int64, name string, value float64, base []metrics.Label, extra ...[2]string) metrics.Sample {
	labels := make([]metrics.Label, 0, 1+len(base)+len(extra))
	labels = append(labels, metrics.Label{Name: "__name__", Value: name})
	labels = append(labels, base...)
	for _, kv := range extra {
		if kv[0] != "" && kv[1] != "" {
			labels = append(labels, metrics.Label{Name: kv[0], Value: kv[1]})
		}
	}
	return metrics.Sample{Labels: labels, TimestampMS: tsMS, Value: value}
}

func proxmoxGuestMetricSamples(connID, hostID string, g store.ProxmoxGuest, sample proxmox.Sample, rates proxmox.Rates, tsMS int64) []metrics.Sample {
	base := proxmoxBaseLabels(connID, g.VMID, "lxc")
	up := 0.0
	if sample.Status == "running" {
		up = 1.0
	}
	out := []metrics.Sample{proxmoxMetric(tsMS, "crowsnest_proxmox_guest_up", up, base)}
	if sample.Status != "running" {
		return out
	}
	if hostID != "" {
		labels := [][2]string{{"host", g.Name}, {"host_id", hostID}, {"source", "proxmox"}, {"node", g.Node}}
		if sample.CPUOK {
			out = append(out, hostSample(tsMS, "crowsnest_host_cpu_percent", sample.CPUUtilization*100, labels...))
		}
		if sample.MemoryMaxBytes > 0 {
			out = append(out, hostSample(tsMS, "crowsnest_host_memory_percent", percentOf(sample.MemoryUsedBytes, sample.MemoryMaxBytes), labels...))
		}
		if sample.DiskMaxBytes > 0 {
			out = append(out, hostSample(tsMS, "crowsnest_host_disk_percent", percentOf(sample.DiskUsedBytes, sample.DiskMaxBytes), labels...))
		}
		if rates.NetInOK && rates.NetOutOK {
			out = append(out, hostSample(tsMS, "crowsnest_host_net_bytes", rates.NetInBps+rates.NetOutBps, labels...))
		}
	}
	if sample.CPUOK {
		out = append(out,
			proxmoxMetric(tsMS, "crowsnest_proxmox_guest_cpu_usage_ratio", sample.CPUUtilization, base),
			proxmoxMetric(tsMS, "crowsnest_proxmox_guest_cpu_used_cores", sample.CPUUsedCores, base),
		)
	}
	out = append(out,
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_memory_used_bytes", float64(sample.MemoryUsedBytes), base),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_memory_limit_bytes", float64(sample.MemoryMaxBytes), base),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_swap_used_bytes", float64(sample.SwapUsedBytes), base),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_swap_limit_bytes", float64(sample.SwapMaxBytes), base),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_disk_used_bytes", float64(sample.DiskUsedBytes), base, [2]string{"disk_scope", sample.DiskScope}),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_disk_limit_bytes", float64(sample.DiskMaxBytes), base, [2]string{"disk_scope", sample.DiskScope}),
		proxmoxMetric(tsMS, "crowsnest_proxmox_guest_uptime_seconds", float64(sample.UptimeSeconds), base),
	)
	if rates.NetInOK {
		out = append(out, proxmoxMetric(tsMS, "crowsnest_proxmox_guest_network_receive_bytes_per_second", rates.NetInBps, base))
	}
	if rates.NetOutOK {
		out = append(out, proxmoxMetric(tsMS, "crowsnest_proxmox_guest_network_transmit_bytes_per_second", rates.NetOutBps, base))
	}
	if rates.DiskReadOK {
		out = append(out, proxmoxMetric(tsMS, "crowsnest_proxmox_guest_disk_read_bytes_per_second", rates.DiskReadBps, base))
	}
	if rates.DiskWriteOK {
		out = append(out, proxmoxMetric(tsMS, "crowsnest_proxmox_guest_disk_write_bytes_per_second", rates.DiskWriteBps, base))
	}
	return out
}

func (d Deps) logWarn(msg string, args ...any) {
	if d.Log != nil {
		d.Log.Warn(msg, args...)
		return
	}
	slog.Default().Warn(msg, args...)
}

// PollProxmoxConnection performs one discovery + status poll for a connection.
// Connection-level API/token failures keep the last inventory, mark active
// guests stale/unavailable without dropping last samples, and store a safe
// last_error. A successful discovery saves the new inventory, samples each
// guest with bounded concurrency, updates rows and writes TSDB series.
func PollProxmoxConnection(ctx context.Context, d Deps, conn store.ProxmoxConnection, now time.Time, tracker *proxmox.DeltaTracker) error {
	if d.Store == nil {
		return store.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if tracker == nil {
		tracker = proxmox.NewDeltaTracker()
	}
	scoped := d.Store.ForProject(conn.ProjectID)
	writeCtx := store.WithProject(ctx, conn.ProjectID)
	if conn.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(conn.WorkspaceID)
		writeCtx = store.WithWorkspace(writeCtx, conn.WorkspaceID)
	}
	fail := func(err error) error {
		_ = scoped.UpdateProxmoxPollResult(writeCtx, conn.ID, now, err.Error())
		state := "stale"
		if kind := proxmox.KindOf(err); kind == proxmox.KindAuth || kind == proxmox.KindNotFound {
			state = "unavailable"
		}
		guests, _ := scoped.ListProxmoxGuests(writeCtx, conn.ID)
		for _, g := range guests {
			if g.Status == "retired" {
				continue
			}
			_ = scoped.MarkProxmoxGuestState(writeCtx, conn.ID, g.VMID, state)
		}
		mirrorProxmoxGuests(writeCtx, scoped, d, conn, now)
		return err
	}
	tokenID, tokenSecret, err := parseProxmoxTokenRef(conn.MonitorTokenEnv)
	if err != nil {
		return fail(err)
	}
	client, err := proxmox.NewClient(proxmox.Config{
		Origin: conn.Origin, TokenID: tokenID, TokenSecret: tokenSecret,
		ClusterCAPEM: []byte(conn.CACertPEM), Timeout: 10 * time.Second, AllowPrivate: d.AllowPrivate,
	})
	if err != nil {
		return fail(err)
	}
	items, err := client.DiscoverLXC(writeCtx, proxmox.Filter{AllowedVMIDs: conn.AllowedVMIDs, AllowedPool: conn.AllowedPool})
	if err != nil {
		return fail(err)
	}
	upserts := make([]store.ProxmoxGuestUpsert, 0, len(items))
	for _, item := range items {
		upserts = append(upserts, store.ProxmoxGuestUpsert{
			VMID: item.VMID, Name: item.Name, Node: item.Node, Status: item.Status,
			CPUs: item.CPUs, MaxMemoryBytes: item.MaxMemoryBytes, MaxDiskBytes: item.MaxDiskBytes,
		})
	}
	if _, _, _, err := scoped.SyncProxmoxGuests(writeCtx, conn.ID, upserts); err != nil {
		return fail(err)
	}

	type statusResult struct {
		ok     bool
		status proxmox.GuestStatus
		err    error
	}
	results := make([]statusResult, len(items))
	var wg sync.WaitGroup
	sem := make(chan struct{}, proxmoxStatusConcurrency)
	for i, item := range items {
		wg.Add(1)
		go func(i int, item proxmox.InventoryItem) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = statusResult{err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			st, err := client.Status(writeCtx, item.Node, item.VMID)
			results[i] = statusResult{ok: err == nil, status: st, err: err}
		}(i, item)
	}
	wg.Wait()

	metricsEnabled := false
	if d.Metrics != nil {
		if m, err := scoped.ProjectModuleByModule(writeCtx, "metrics"); err == nil && m.Enabled {
			metricsEnabled = true
		}
	}
	type observation struct {
		guest  store.ProxmoxGuest
		sample proxmox.Sample
		rates  proxmox.Rates
	}
	var observed []observation
	for i, item := range items {
		res := results[i]
		if !res.ok {
			state := "stale"
			if kind := proxmox.KindOf(res.err); kind == proxmox.KindAuth || kind == proxmox.KindNotFound {
				state = "unavailable"
			}
			_ = scoped.MarkProxmoxGuestState(writeCtx, conn.ID, item.VMID, state)
			d.logWarn("proxmox guest status failed", "connection", conn.ID, "vmid", item.VMID, "error", res.err)
			continue
		}
		st := res.status
		if st.Status != "running" && st.Status != "stopped" {
			st.Status = "unknown"
		}
		st.Timestamp = now
		key := conn.ID + ":lxc:" + strconv.Itoa(item.VMID)
		sample := proxmox.SampleFromStatus(key, st)
		rates := tracker.Observe(key, sample)
		update := store.ProxmoxGuestSampleUpdate{
			Status: st.Status, CPUs: float64(st.CPUs), CPURatio: sample.CPUUtilization,
			MemoryBytes: st.MemoryUsedBytes, MaxMemoryBytes: st.MemoryMaxBytes,
			SwapBytes: st.SwapUsedBytes, MaxSwapBytes: st.SwapMaxBytes,
			DiskBytes: st.DiskUsedBytes, MaxDiskBytes: st.DiskMaxBytes,
			DiskScope: proxmox.DiskScopeRootfs, UptimeSeconds: st.UptimeSeconds, LastSampleAt: now,
		}
		if rates.NetInOK {
			v := rates.NetInBps
			update.NetInRate = &v
		}
		if rates.NetOutOK {
			v := rates.NetOutBps
			update.NetOutRate = &v
		}
		if rates.DiskReadOK {
			v := rates.DiskReadBps
			update.DiskReadRate = &v
		}
		if rates.DiskWriteOK {
			v := rates.DiskWriteBps
			update.DiskWriteRate = &v
		}
		guest, err := scoped.UpdateProxmoxGuestSample(writeCtx, conn.ID, item.VMID, update)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			d.logWarn("proxmox guest sample store failed", "connection", conn.ID, "vmid", item.VMID, "error", err)
			continue
		}
		if metricsEnabled {
			observed = append(observed, observation{guest, sample, rates})
		}
	}
	// A new guest gets its host ID during mirroring. Write only observations
	// from this poll, never the saved last sample of a stale guest.
	hostIDs := mirrorProxmoxGuests(writeCtx, scoped, d, conn, now)
	if len(observed) > 0 {
		var samples []metrics.Sample
		for _, obs := range observed {
			samples = append(samples, proxmoxGuestMetricSamples(conn.ID, hostIDs[obs.guest.VMID], obs.guest, obs.sample, obs.rates, now.UnixMilli())...)
		}
		if _, err := d.Metrics.WriteSamples(writeCtx, conn.ProjectID, samples, proxmoxMetricMetadata); err != nil {
			d.logWarn("proxmox guest metrics write failed", "connection", conn.ID, "error", err)
		}
	}
	if err := scoped.UpdateProxmoxPollResult(writeCtx, conn.ID, now, ""); err != nil {
		return err
	}
	return nil
}

func mirrorProxmoxGuests(ctx context.Context, scoped *store.Store, d Deps, conn store.ProxmoxConnection, now time.Time) map[int]string {
	guests, err := scoped.ListProxmoxGuests(ctx, conn.ID)
	if err != nil {
		d.logWarn("list proxmox guests for host mirror", "connection", conn.ID, "error", err)
		return nil
	}
	hostIDs := make(map[int]string, len(guests))
	for _, g := range guests {
		if g.Status == "retired" {
			continue
		}
		lastSeen := now
		if g.LastSampleAt != nil {
			lastSeen = *g.LastSampleAt
		}
		metricsJSON, _ := json.Marshal(map[string]any{
			"cpuPct":  g.CPURatio * 100,
			"memPct":  percentOf(g.MemoryBytes, g.MaxMemoryBytes),
			"diskPct": percentOf(g.DiskBytes, g.MaxDiskBytes),
			"vmid":    g.VMID, "node": g.Node, "proxmoxStatus": g.Status,
			"netInRate": g.NetInRate, "netOutRate": g.NetOutRate,
			"diskReadRate": g.DiskReadRate, "diskWriteRate": g.DiskWriteRate,
		})
		hostID, err := scoped.MirrorProxmoxGuestHost(ctx, conn.ID, g, store.ProxmoxHostMirror{
			Name: g.Name, Node: g.Node, Status: proxmoxHostStatus(g.Status),
			CPUs: g.CPUs, MemoryBytes: g.MaxMemoryBytes, UptimeSeconds: g.UptimeSeconds,
			LatestMetrics: metricsJSON, LastSeenAt: lastSeen,
		})
		if err != nil {
			d.logWarn("mirror proxmox guest host failed", "connection", conn.ID, "vmid", g.VMID, "error", err)
			continue
		}
		hostIDs[g.VMID] = hostID
	}
	return hostIDs
}

func percentOf(used, limit int64) float64 {
	if limit <= 0 {
		return 0
	}
	return float64(used) * 100 / float64(limit)
}

func proxmoxHostStatus(guestStatus string) string {
	switch guestStatus {
	case "running":
		return "up"
	case "stopped":
		return "off"
	case "stale":
		return "warn"
	case "unavailable":
		return "down"
	default:
		return "off"
	}
}

var proxmoxMetricMetadata = []metrics.MetricMetadata{
	{MetricFamilyName: "crowsnest_proxmox_guest_up", Type: "gauge", Help: "Whether the Proxmox LXC guest is running (1) or not (0)."},
	{MetricFamilyName: "crowsnest_proxmox_guest_cpu_usage_ratio", Type: "gauge", Help: "Proxmox guest CPU utilization relative to allocated capacity."},
	{MetricFamilyName: "crowsnest_proxmox_guest_cpu_used_cores", Type: "gauge", Help: "Proxmox guest CPU cores used."},
	{MetricFamilyName: "crowsnest_proxmox_guest_memory_used_bytes", Type: "gauge", Help: "Proxmox guest memory used in bytes."},
	{MetricFamilyName: "crowsnest_proxmox_guest_memory_limit_bytes", Type: "gauge", Help: "Proxmox guest memory limit in bytes."},
	{MetricFamilyName: "crowsnest_proxmox_guest_swap_used_bytes", Type: "gauge", Help: "Proxmox guest swap used in bytes."},
	{MetricFamilyName: "crowsnest_proxmox_guest_swap_limit_bytes", Type: "gauge", Help: "Proxmox guest swap limit in bytes."},
	{MetricFamilyName: "crowsnest_proxmox_guest_disk_used_bytes", Type: "gauge", Help: "Proxmox guest disk used in bytes for the reported disk scope."},
	{MetricFamilyName: "crowsnest_proxmox_guest_disk_limit_bytes", Type: "gauge", Help: "Proxmox guest disk limit in bytes for the reported disk scope."},
	{MetricFamilyName: "crowsnest_proxmox_guest_uptime_seconds", Type: "gauge", Help: "Proxmox guest uptime in seconds."},
	{MetricFamilyName: "crowsnest_proxmox_guest_network_receive_bytes_per_second", Type: "gauge", Help: "Proxmox guest network receive rate."},
	{MetricFamilyName: "crowsnest_proxmox_guest_network_transmit_bytes_per_second", Type: "gauge", Help: "Proxmox guest network transmit rate."},
	{MetricFamilyName: "crowsnest_proxmox_guest_disk_read_bytes_per_second", Type: "gauge", Help: "Proxmox guest disk read rate."},
	{MetricFamilyName: "crowsnest_proxmox_guest_disk_write_bytes_per_second", Type: "gauge", Help: "Proxmox guest disk write rate."},
}
