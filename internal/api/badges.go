package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// Public SVG badges (shields.io style). They carry no secrets: status and
// uptime aggregates only, cacheable for five minutes.

func svgTextWidth(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case strings.ContainsRune(" ilj.,:;'!|", r):
			w += 4
		case strings.ContainsRune("mwMW", r):
			w += 10
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			w += 7
		default:
			w += 6
		}
	}
	return w
}

func svgEscape(s string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return replacer.Replace(s)
}

// renderBadge draws a two-segment flat badge. The geometry and accessible
// fields stay stable; the palette and font follow Pennant.
func renderBadge(label, value, color string) string {
	lw := svgTextWidth(label) + 10
	vw := svgTextWidth(value) + 10
	total := lw + vw
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s"><title>%s: %s</title><rect width="%d" height="20" rx="3" fill="%s"/><rect x="%d" width="%d" height="20" rx="3" fill="%s"/><rect x="%d" width="4" height="20" fill="%s"/><text x="%d" y="14" text-anchor="middle" fill="%s" font-family="Geist,Verdana,Geneva,sans-serif" font-size="11" font-weight="500">%s</text><text x="%d" y="14" text-anchor="middle" fill="%s" font-family="Geist,Verdana,Geneva,sans-serif" font-size="11" font-weight="500">%s</text></svg>`,
		total, svgEscape(label), svgEscape(value), svgEscape(label), svgEscape(value),
		lw, badgeGround, lw, vw, color, lw, color, lw/2, badgeText, svgEscape(label), lw+vw/2, badgeText, svgEscape(value))
}

func serveBadge(c *gin.Context, label, value, color string) {
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", []byte(renderBadge(label, value, color)))
}

// badgeParam strips the ".svg" suffix from a route parameter.
func badgeParam(c *gin.Context, name string) string {
	return strings.TrimSuffix(c.Param(name), ".svg")
}

const (
	badgeGreen  = "#22c55e" // Pennant --green, dark theme
	badgeAmber  = "#f7b32b" // Pennant --amber, dark theme
	badgeRed    = "#ff5a52" // Pennant --red, dark theme
	badgeGrey   = "#8a958d" // Pennant --text-3, dark theme
	badgeBlue   = badgeGrey // Maintenance uses the lowered/text-3 state
	badgeGround = "#0a0d0b" // Pennant --bg, dark theme
	badgeText   = "#eef3ef" // Pennant --text, dark theme
)

func statusBadgeState(down, degraded, maintenance, any bool) (string, string) {
	if !any {
		return "no data", badgeGrey
	}
	switch {
	case down:
		return "outage", badgeRed
	case maintenance:
		return "maintenance", badgeBlue
	case degraded:
		return "degraded", badgeAmber
	default:
		return "operational", badgeGreen
	}
}

func responseBadgeColor(avg int) string {
	if avg > 1000 {
		return badgeRed
	}
	if avg > 400 {
		return badgeAmber
	}
	return badgeGreen
}

func uptimeBadgeColor(pct float64) string {
	if pct < 95 {
		return badgeRed
	}
	if pct < 99.9 {
		return badgeAmber
	}
	return badgeGreen
}

func expiryBadgeColor(days int) string {
	if days <= 14 {
		return badgeRed
	}
	if days <= 45 {
		return badgeAmber
	}
	return badgeGreen
}

func (h *handlers) statusBadge(c *gin.Context) {
	slug := badgeParam(c, "slug")
	projectID, err := h.store.ProjectIDForStatusPage(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, "status", "not found", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, "status", "unavailable", badgeGrey)
		return
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		serveBadge(c, "status", "unavailable", badgeGrey)
		return
	}
	if enabled, err := h.moduleEnabled(c.Request.Context(), "status_pages"); err != nil || !enabled {
		serveBadge(c, "status", "not found", badgeGrey)
		return
	}
	p, err := h.store.StatusPageBySlug(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, "status", "not found", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, "status", "unavailable", badgeGrey)
		return
	}
	if !p.Published {
		serveBadge(c, "status", "not found", badgeGrey)
		return
	}
	var groups []struct {
		MonitorIDs []string `json:"monitorIds"`
	}
	_ = json.Unmarshal(p.Groups, &groups)
	maintenance, down, degraded, any := false, false, false, false
	ctx := c.Request.Context()
	for _, group := range groups {
		for _, monitorID := range group.MonitorIDs {
			m, err := h.store.MonitorByID(ctx, monitorID)
			if err != nil {
				continue
			}
			any = true
			switch m.Status {
			case "down":
				down = true
			case "degraded":
				degraded = true
			}
			if active, _ := h.store.MonitorInMaintenanceForStatusPage(ctx, m.ID, p.ID, time.Now()); active {
				maintenance = true
			}
		}
	}
	value, color := statusBadgeState(down, degraded, maintenance, any)
	serveBadge(c, "status", value, color)
}

func (h *handlers) monitorBadge(c *gin.Context) {
	monitorID := badgeParam(c, "id")
	projectID, err := h.store.ProjectIDForMonitorID(c.Request.Context(), monitorID)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, "uptime", "not found", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, "uptime", "unavailable", badgeGrey)
		return
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		serveBadge(c, "uptime", "unavailable", badgeGrey)
		return
	}
	if enabled, err := h.moduleEnabled(c.Request.Context(), "uptime"); err != nil || !enabled {
		serveBadge(c, "uptime", "not found", badgeGrey)
		return
	}
	m, err := h.store.MonitorByID(c.Request.Context(), monitorID)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, "uptime", "not found", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, "uptime", "unavailable", badgeGrey)
		return
	}
	if c.Query("metric") == "response" {
		item, err := h.monitorJSON(c.Request.Context(), m)
		if err != nil {
			serveBadge(c, "response", "unavailable", badgeGrey)
			return
		}
		avg, _ := item["avgMs"].(int)
		if avg == 0 {
			serveBadge(c, "response", "no data", badgeGrey)
			return
		}
		serveBadge(c, "response", fmt.Sprintf("%d ms", avg), responseBadgeColor(avg))
		return
	}
	window := c.DefaultQuery("window", "90d")
	since, label := time.Now().Add(-90*24*time.Hour), "uptime 90d"
	switch window {
	case "24h":
		since, label = time.Now().Add(-24*time.Hour), "uptime 24h"
	case "7d":
		since, label = time.Now().Add(-7*24*time.Hour), "uptime 7d"
	case "30d":
		since, label = time.Now().Add(-30*24*time.Hour), "uptime 30d"
	case "90d":
	default:
		serveBadge(c, "uptime", "bad window", badgeGrey)
		return
	}
	rollups, err := h.store.RollupsSince(c.Request.Context(), m.ID, time.Now().Add(-90*24*time.Hour))
	if err != nil {
		serveBadge(c, label, "unavailable", badgeGrey)
		return
	}
	pct := rollupUptime(rollups, since)
	if pct == nil {
		serveBadge(c, label, "no data", badgeGrey)
		return
	}
	serveBadge(c, label, formatPct(*pct), uptimeBadgeColor(*pct))
}

func (h *handlers) domainExpiryBadge(c *gin.Context) {
	normalized, err := intel.NormalizeDomain(strings.TrimSuffix(badgeParam(c, "name"), "/expiry"))
	if err != nil {
		serveBadge(c, "expiry", "bad domain", badgeGrey)
		return
	}
	name := normalized.Name
	projectID, err := h.store.ProjectIDForDomainName(c.Request.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, name, "not tracked", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, name, "unavailable", badgeGrey)
		return
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		serveBadge(c, name, "unavailable", badgeGrey)
		return
	}
	if enabled, err := h.moduleEnabled(c.Request.Context(), "domains"); err != nil || !enabled {
		serveBadge(c, name, "not tracked", badgeGrey)
		return
	}
	d, err := h.store.DomainByName(c.Request.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, name, "not tracked", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, name, "unavailable", badgeGrey)
		return
	}
	snaps, err := h.snapshots(c.Request.Context(), d.ID)
	if err != nil {
		serveBadge(c, name, "unavailable", badgeGrey)
		return
	}
	var expiry *time.Time
	if snap, ok := snaps["registration"]; ok {
		expiry = snapshotTime(snap, "expiresAt")
	}
	if expiry == nil {
		serveBadge(c, name, "unknown", badgeGrey)
		return
	}
	days := int(time.Until(*expiry).Hours() / 24)
	value := fmt.Sprintf("%d d left", days)
	if days < 0 {
		value = "expired"
	}
	serveBadge(c, name, value, expiryBadgeColor(days))
}

func formatPct(v float64) string {
	if v >= 99.995 {
		return "100%"
	}
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".") + "%"
}
