package api

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/intel"
)

// exportData dumps domains and monitors for backup/migration. JSON is the
// full machine shape; CSV is one row per domain for spreadsheets.
func (h *handlers) exportData(c *gin.Context) {
	ctx := c.Request.Context()
	format := c.DefaultQuery("format", "json")
	if format != "json" && format != "csv" {
		fail(c, http.StatusBadRequest, "invalid_format", "Use format=json or format=csv.")
		return
	}
	if format == "json" {
		if key, ok := apiKeyOf(c); ok && !scopeAllowed(key.Scopes, "monitors:read") {
			fail(c, http.StatusForbidden, "missing_scope", "This API key lacks the monitors:read scope.")
			return
		}
	}
	domains, err := h.store.ListDomains(ctx, true)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load domains for export.")
		return
	}
	summaries := make([]gin.H, 0, len(domains))
	for _, d := range domains {
		summary, err := h.domainSummary(ctx, d)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble the export.")
			return
		}
		summaries = append(summaries, summary)
	}
	switch format {
	case "csv":
		var b strings.Builder
		w := csv.NewWriter(&b)
		_ = w.Write([]string{"name", "registrable", "unicodeName", "verified", "archived", "expiry", "certExpiry", "health", "registrar", "hosting", "dnsProvider", "emailProvider", "ca", "tags"})
		for _, s := range summaries {
			domain, _ := s["domain"].(gin.H)
			providers, _ := s["providers"].(intel.Providers)
			_ = w.Write([]string{
				strValue(domain["name"]), strValue(domain["registrable"]), strValue(domain["unicodeName"]),
				strconv.FormatBool(boolValue(domain["verified"])), strconv.FormatBool(boolValue(domain["archived"])),
				timeValue(s["expiry"]), timeValue(s["certExpiry"]), strValue(s["health"]),
				providers.Registrar, providers.Hosting, providers.DNS,
				providers.Email, providers.CA, strings.Join(stringList(domain["tags"]), ";"),
			})
		}
		w.Flush()
		c.Header("Content-Disposition", `attachment; filename="crowsnest-domains.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", []byte(b.String()))
	case "json":
		monitors, err := h.store.ListMonitors(ctx)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load monitors for export.")
			return
		}
		monitorOut := []gin.H{}
		for _, m := range monitors {
			item, err := h.monitorJSON(ctx, m)
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble the export.")
				return
			}
			monitorOut = append(monitorOut, item)
		}
		var userPrefs any
		if userID := userOf(c).ID; userID != "" {
			if resp, err := h.loadPreferences(ctx, userID); err == nil {
				userPrefs = resp
			}
		}
		c.Header("Content-Disposition", `attachment; filename="crowsnest-export.json"`)
		c.JSON(http.StatusOK, gin.H{"exportedAt": time.Now().UTC(), "version": h.version, "domains": summaries, "monitors": monitorOut, "preferences": userPrefs})
	default:
		fail(c, http.StatusBadRequest, "invalid_format", "Use format=json or format=csv.")
	}
}

func strValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

func timeValue(v any) string {
	if t, ok := v.(*time.Time); ok && t != nil {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

func stringList(v any) []string {
	list, _ := v.([]string)
	return list
}
