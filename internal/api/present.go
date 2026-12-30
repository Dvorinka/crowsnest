package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var intelSections = []string{"registration", "dns", "tls", "hosting", "headers", "seo"}

func domainJSON(d store.Domain) gin.H {
	return gin.H{
		"id": d.ID, "name": d.Name, "unicodeName": d.UnicodeName, "registrable": d.Registrable,
		"tags": d.Tags, "verificationToken": d.VerificationToken, "verificationMethod": d.VerificationMethod,
		"verified": d.VerifiedAt != nil, "verifiedAt": d.VerifiedAt, "archived": d.ArchivedAt != nil,
		"domainThresholds": d.DomainThresholds, "certThresholds": d.CertThresholds,
		"createdAt": d.CreatedAt, "updatedAt": d.UpdatedAt,
	}
}

func snapshotJSON(s store.Snapshot) gin.H {
	var data any
	if len(s.Data) > 0 {
		_ = json.Unmarshal(s.Data, &data)
	}
	if data == nil {
		data = map[string]any{}
	}
	return gin.H{"section": s.Section, "state": s.State, "data": data, "hash": s.Hash, "error": s.Error, "fetchedAt": s.FetchedAt}
}

func snapshotTime(snap store.Snapshot, keys ...string) *time.Time {
	var v any
	if err := json.Unmarshal(snap.Data, &v); err != nil {
		return nil
	}
	for _, key := range keys {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	s, ok := v.(string)
	if !ok {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

func (h *handlers) snapshots(ctx context.Context, domainID string) (map[string]store.Snapshot, error) {
	out := map[string]store.Snapshot{}
	for _, section := range intelSections {
		snap, err := h.store.LatestSnapshotState(ctx, domainID, section, "confirmed")
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[section] = snap
	}
	return out, nil
}

func snapshotJSONMap(in map[string]store.Snapshot) gin.H {
	out := gin.H{}
	for section, snap := range in {
		out[section] = snapshotJSON(snap)
	}
	return out
}

func decodeSnapshot[T any](snaps map[string]store.Snapshot, section string) T {
	var out T
	if snap, ok := snaps[section]; ok {
		_ = json.Unmarshal(snap.Data, &out)
	}
	return out
}

func providersJSON(snaps map[string]store.Snapshot) intel.Providers {
	reg := decodeSnapshot[intel.Registration](snaps, "registration")
	dnsData := decodeSnapshot[intel.DNSData](snaps, "dns")
	tlsData := decodeSnapshot[intel.TLSData](snaps, "tls")
	hosting := decodeSnapshot[intel.HostingData](snaps, "hosting")
	headers := decodeSnapshot[intel.HeadersData](snaps, "headers")
	return intel.DetectProviders(reg, dnsData, tlsData, hosting, headers)
}

func healthOf(d store.Domain, expiry, certExpiry *time.Time) string {
	if d.VerifiedAt == nil {
		return "unverified"
	}
	if expiry == nil && certExpiry == nil {
		return "unknown"
	}
	minDays := math.MaxInt
	for _, at := range []*time.Time{expiry, certExpiry} {
		if at == nil {
			continue
		}
		days := int(math.Ceil(time.Until(*at).Hours() / 24))
		if days < minDays {
			minDays = days
		}
	}
	switch {
	case minDays < 0:
		return "expired"
	case minDays <= 14:
		return "critical"
	case minDays <= 45:
		return "soon"
	default:
		return "healthy"
	}
}

func (h *handlers) buildDomainSummary(d store.Domain, snaps, errSnaps map[string]store.Snapshot, subs []store.Subdomain) gin.H {
	var expiry, certExpiry *time.Time
	if snap, ok := snaps["registration"]; ok {
		expiry = snapshotTime(snap, "expiresAt")
	}
	if snap, ok := snaps["tls"]; ok {
		certExpiry = snapshotTime(snap, "notAfter")
	}
	presented := make(map[string]store.Snapshot, len(snaps))
	for section, snap := range snaps {
		presented[section] = snap
	}
	// Sections whose latest lookup failed keep their error snapshot visible, so
	// the report can say why data is missing instead of rendering blanks.
	// Expiry and provider detection above still only use confirmed snapshots.
	for _, section := range intelSections {
		if _, ok := presented[section]; ok {
			continue
		}
		if snap, ok := errSnaps[section]; ok {
			presented[section] = snap
		}
	}
	if snap, ok := errSnaps["subdomains"]; ok {
		presented["subdomains"] = snap
	}
	return gin.H{
		"domain": domainJSON(d), "expiry": expiry, "certExpiry": certExpiry,
		"health": healthOf(d, expiry, certExpiry), "providers": providersJSON(snaps),
		"snapshots": snapshotJSONMap(presented), "subdomains": formatSubdomains(subs),
		"screenshotCaptureEnabled": h.settingString("CROWSNEST_CHROMIUM_PATH", h.chromiumPath) != "",
	}
}

func (h *handlers) domainSummary(ctx context.Context, d store.Domain) (gin.H, error) {
	snaps, err := h.snapshots(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	errSnaps := map[string]store.Snapshot{}
	for _, section := range intelSections {
		if _, ok := snaps[section]; ok {
			continue
		}
		if snap, err := h.store.LatestSnapshot(ctx, d.ID, section); err == nil && snap.State == "error" {
			errSnaps[section] = snap
		}
	}
	if snap, err := h.store.LatestSnapshot(ctx, d.ID, "subdomains"); err == nil {
		// Source status for subdomain discovery rides alongside the intel
		// snapshots so the report can show unavailable sources.
		errSnaps["subdomains"] = snap
	}
	subs, _ := h.store.ListSubdomains(ctx, d.ID)
	return h.buildDomainSummary(d, snaps, errSnaps, subs), nil
}

func (h *handlers) domainSummaries(ctx context.Context, domains []store.Domain) ([]gin.H, error) {
	out := make([]gin.H, 0, len(domains))
	if len(domains) == 0 {
		return out, nil
	}
	ids := make([]string, len(domains))
	for i, d := range domains {
		ids[i] = d.ID
	}
	confirmed, latestErr, err := h.store.LatestSnapshotsForDomains(ctx, ids, intelSections)
	if err != nil {
		return nil, err
	}
	subsByDomain, err := h.store.ListSubdomainsForDomains(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, d := range domains {
		out = append(out, h.buildDomainSummary(d, confirmed[d.ID], latestErr[d.ID], subsByDomain[d.ID]))
	}
	return out, nil
}

// percent returns nil when there are no checks in the window: a monitor that
// has never run has no uptime, and reporting 100 would be a lie.
func percent(up, degraded, down int) *float64 {
	total := up + degraded + down
	if total == 0 {
		return nil
	}
	v := math.Round(((float64(up)+float64(degraded)*0.5)/float64(total))*10000) / 100
	return &v
}

func dayKey(t time.Time) string { return t.UTC().Format("2006-01-02") }

func rollupUptime(rollups []store.Rollup, since time.Time) *float64 {
	up, degraded, down := 0, 0, 0
	for _, r := range rollups {
		if r.Day.Before(since) {
			continue
		}
		up += r.Up
		degraded += r.Degraded
		down += r.Down
	}
	return percent(up, degraded, down)
}

func buildMonitorJSON(m store.Monitor, recent []string, latency []int, rollups []store.Rollup, domainName *string, now time.Time) gin.H {
	if recent == nil {
		recent = []string{}
	}
	if latency == nil {
		latency = []int{}
	}
	sum := 0
	for _, ms := range latency {
		sum += ms
	}
	avg := 0
	if len(latency) > 0 {
		avg = sum / len(latency)
	}
	byDay := make(map[string]store.Rollup, len(rollups))
	for _, r := range rollups {
		byDay[dayKey(r.Day)] = r
	}
	history := make([]string, 0, 90)
	today := now.UTC()
	for i := 89; i >= 0; i-- {
		day := today.AddDate(0, 0, -i)
		r, ok := byDay[dayKey(day)]
		if !ok || r.Total == 0 {
			history = append(history, "none")
		} else if r.Down > 0 {
			history = append(history, "down")
		} else if r.Degraded > 0 {
			history = append(history, "degraded")
		} else {
			history = append(history, "up")
		}
	}
	var config any
	_ = json.Unmarshal(m.Config, &config)
	if config == nil {
		config = map[string]any{}
	}
	regions := []string{}
	if m.Region != "" {
		regions = strings.Split(m.Region, ",")
	}
	return gin.H{
		"id": m.ID, "name": m.Name, "type": m.Type, "target": m.Target, "domainName": domainName,
		"regions": regions, "minRegions": m.MinRegions, "requiredRegions": m.RequiredRegions,
		"status": m.Status, "intervalSeconds": m.IntervalSeconds, "timeoutSeconds": m.TimeoutSeconds,
		"retries": m.Retries, "config": config, "lastCheckAt": m.LastCheckAt,
		"createdAt": m.CreatedAt, "updatedAt": m.UpdatedAt,
		"uptime": gin.H{
			"d1":  rollupUptime(rollups, now.Add(-24*time.Hour)),
			"d7":  rollupUptime(rollups, now.Add(-7*24*time.Hour)),
			"d30": rollupUptime(rollups, now.Add(-30*24*time.Hour)),
			"d90": rollupUptime(rollups, now.Add(-90*24*time.Hour)),
		},
		"recent": recent, "history": history, "latency": latency, "avgMs": avg,
	}
}

func (h *handlers) monitorJSON(ctx context.Context, m store.Monitor) (gin.H, error) {
	items, err := h.monitorsJSON(ctx, []store.Monitor{m})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

func (h *handlers) monitorsJSON(ctx context.Context, monitors []store.Monitor) ([]gin.H, error) {
	out := make([]gin.H, 0, len(monitors))
	if len(monitors) == 0 {
		return out, nil
	}
	now := time.Now()
	ids := make([]string, len(monitors))
	domainIDSet := make(map[string]struct{})
	for i, m := range monitors {
		ids[i] = m.ID
		if m.DomainID != nil && *m.DomainID != "" {
			domainIDSet[*m.DomainID] = struct{}{}
		}
	}
	recentByMonitor, err := h.store.RecentCheckStatusesForMonitors(ctx, ids, 60)
	if err != nil {
		return nil, err
	}
	latencyByMonitor, err := h.store.RecentLatenciesForMonitors(ctx, ids, now.Add(-24*time.Hour), 96)
	if err != nil {
		return nil, err
	}
	rollupsByMonitor, err := h.store.RollupsSinceForMonitors(ctx, ids, now.Add(-90*24*time.Hour))
	if err != nil {
		return nil, err
	}
	var domainNames map[string]string
	if len(domainIDSet) > 0 {
		domainIDs := make([]string, 0, len(domainIDSet))
		for id := range domainIDSet {
			domainIDs = append(domainIDs, id)
		}
		domainNames, err = h.store.DomainNamesByIDs(ctx, domainIDs)
		if err != nil {
			return nil, err
		}
	}
	for _, m := range monitors {
		var domainName *string
		if m.DomainID != nil {
			if name, ok := domainNames[*m.DomainID]; ok {
				n := name
				domainName = &n
			}
		}
		out = append(out, buildMonitorJSON(m, recentByMonitor[m.ID], latencyByMonitor[m.ID], rollupsByMonitor[m.ID], domainName, now))
	}
	return out, nil
}

func checkResultJSON(r store.CheckResult) gin.H {
	var details any
	_ = json.Unmarshal(r.Details, &details)
	if details == nil {
		details = map[string]any{}
	}
	return gin.H{"id": r.ID, "status": r.Status, "latencyMs": r.LatencyMS, "error": r.Error, "details": details, "createdAt": r.CreatedAt, "probeRegion": r.ProbeRegion}
}

func incidentJSON(i store.Incident, monitorName string) gin.H {
	end := time.Now()
	if i.ResolvedAt != nil {
		end = *i.ResolvedAt
	}
	return gin.H{
		"id": i.ID, "monitorId": i.MonitorID, "monitorName": monitorName, "title": i.Title,
		"state": i.State, "startedAt": i.StartedAt, "resolvedAt": i.ResolvedAt,
		"durationSeconds": int(end.Sub(i.StartedAt).Seconds()),
	}
}

func formatSubdomains(items []store.Subdomain) []gin.H {
	out := make([]gin.H, 0, len(items))
	for _, sub := range items {
		out = append(out, gin.H{
			"id": sub.ID, "domainId": sub.DomainID, "subdomain": sub.Subdomain,
			"source": sub.Source, "ip": sub.IP,
			"firstSeen": sub.FirstSeen, "lastSeen": sub.LastSeen,
		})
	}
	return out
}

func subdomainsJSON(ctx context.Context, s *store.Store, domainID string) []gin.H {
	items, err := s.ListSubdomains(ctx, domainID)
	if err != nil {
		return nil
	}
	return formatSubdomains(items)
}
