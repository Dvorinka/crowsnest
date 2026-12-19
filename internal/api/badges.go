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

// renderBadge draws a two-segment flat badge. Colors follow the status
// palette used by the dashboard.
func renderBadge(label, value, color string) string {
	lw := svgTextWidth(label) + 10
	vw := svgTextWidth(value) + 10
	total := lw + vw
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s"><title>%s: %s</title><rect width="%d" height="20" rx="3" fill="#2f3337"/><rect x="%d" width="%d" height="20" rx="3" fill="%s"/><rect x="%d" width="4" height="20" fill="%s"/><text x="%d" y="14" text-anchor="middle" fill="#fff" font-family="Verdana,Geneva,sans-serif" font-size="11">%s</text><text x="%d" y="14" text-anchor="middle" fill="#fff" font-family="Verdana,Geneva,sans-serif" font-size="11">%s</text></svg>`,
		total, svgEscape(label), svgEscape(value), svgEscape(label), svgEscape(value),
		lw, lw, vw, color, lw, color, lw/2, svgEscape(label), lw+vw/2, svgEscape(value))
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
	badgeGreen = "#16a34a"
	badgeAmber = "#d97706"
	badgeRed   = "#dc2626"
	badgeBlue  = "#2563eb"
	badgeGrey  = "#6b7280"
)

func (h *handlers) statusBadge(c *gin.Context) {
	p, err := h.store.StatusPageBySlug(c.Request.Context(), badgeParam(c, "slug"))
	if errors.Is(err, store.ErrNotFound) {
		serveBadge(c, "status", "not found", badgeGrey)
		return
	}
	if err != nil {
		serveBadge(c, "status", "unavailable", badgeGrey)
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
			if active, _ := h.store.MonitorInMaintenance(ctx, m.ID, time.Now()); active {
				maintenance = true
			}
		}
	}
	if !any {
		serveBadge(c, "status", "no data", badgeGrey)
		return
	}
	switch {
	case down:
		serveBadge(c, "status", "outage", badgeRed)
	case maintenance:
		serveBadge(c, "status", "maintenance", badgeBlue)
	case degraded:
		serveBadge(c, "status", "degraded", badgeAmber)
	default:
		serveBadge(c, "status", "operational", badgeGreen)
	}
}

func (h *handlers) monitorBadge(c *gin.Context) {
	m, err := h.store.MonitorByID(c.Request.Context(), badgeParam(c, "id"))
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
		color := badgeGreen
		if avg > 1000 {
			color = badgeRed
		} else if avg > 400 {
			color = badgeAmber
		}
		serveBadge(c, "response", fmt.Sprintf("%d ms", avg), color)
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
	color := badgeGreen
	switch {
	case *pct < 95:
		color = badgeRed
	case *pct < 99.9:
		color = badgeAmber
	}
	serveBadge(c, label, formatPct(*pct), color)
}

func (h *handlers) domainExpiryBadge(c *gin.Context) {
	normalized, err := intel.NormalizeDomain(strings.TrimSuffix(badgeParam(c, "name"), "/expiry"))
	if err != nil {
		serveBadge(c, "expiry", "bad domain", badgeGrey)
		return
	}
	name := normalized.Name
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
	switch {
	case days < 0:
		serveBadge(c, name, "expired", badgeRed)
	case days <= 14:
		serveBadge(c, name, fmt.Sprintf("%d d left", days), badgeRed)
	case days <= 45:
		serveBadge(c, name, fmt.Sprintf("%d d left", days), badgeAmber)
	default:
		serveBadge(c, name, fmt.Sprintf("%d d left", days), badgeGreen)
	}
}

func formatPct(v float64) string {
	if v >= 99.995 {
		return "100%"
	}
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".") + "%"
}
