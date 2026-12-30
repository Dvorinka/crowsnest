package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func cloudflareConnectionJSON(cred store.CloudflareCredential) gin.H {
	return gin.H{
		"configured":     true,
		"hint":           cred.TokenHint,
		"apiBase":        cred.APIBase,
		"lastZoneSyncAt": cred.LastZoneSyncAt,
		"lastError":      cred.LastError,
		"updatedAt":      cred.UpdatedAt,
	}
}

func validCloudflareAPIBase(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if len(raw) > 500 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return strings.TrimRight(u.String(), "/"), true
}

func (h *handlers) cloudflareClient(ctx *gin.Context, cred store.CloudflareCredential) (*cloudflare.Client, error) {
	token, err := cloudflare.DecryptToken(h.secretKey, cred.TokenCipher)
	if err != nil {
		return nil, err
	}
	return cloudflare.NewClientWithConfig(token, cred.APIBase, safenet.HTTPClient(h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate), 15*time.Second))
}

func (h *handlers) getCloudflareConnection(c *gin.Context) {
	cred, err := h.store.GetCloudflareCredential(c.Request.Context())
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusOK, gin.H{"configured": false})
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Cloudflare connection.")
		return
	}
	c.JSON(http.StatusOK, cloudflareConnectionJSON(cred))
}

func (h *handlers) putCloudflareConnection(c *gin.Context) {
	if !requireProjectWrite(c) || !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req struct {
		Token   string `json:"token"`
		APIBase string `json:"apiBase"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send token and optional apiBase as JSON.")
		return
	}
	token := strings.TrimSpace(req.Token)
	if len(token) < 8 || len(token) > 4096 || utf8.RuneCountInString(token) > 4096 {
		fail(c, http.StatusBadRequest, "invalid_token", "Paste a read-only Cloudflare API token.")
		return
	}
	apiBase, ok := validCloudflareAPIBase(req.APIBase)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_api_base", "Use an http or https API base URL, or leave it empty.")
		return
	}
	cipher, hint, err := cloudflare.EncryptToken(h.secretKey, token)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "CROWSNEST_SECRET_KEY is required to store the Cloudflare token.")
		return
	}
	cred, err := h.store.UpsertCloudflareCredential(c.Request.Context(), cipher, hint, apiBase)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the Cloudflare connection.")
		return
	}
	c.JSON(http.StatusOK, cloudflareConnectionJSON(cred))
}

func (h *handlers) deleteCloudflareConnection(c *gin.Context) {
	if !requireProjectWrite(c) || !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	if err := h.store.DeleteCloudflareCredential(c.Request.Context()); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not remove the Cloudflare connection.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) listCloudflareZones(c *gin.Context) {
	ctx := c.Request.Context()
	cred, err := h.store.GetCloudflareCredential(ctx)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusServiceUnavailable, "cloudflare_not_configured", "Store a read-only Cloudflare token first.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Cloudflare connection.")
		return
	}
	cl, err := h.cloudflareClient(c, cred)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "cloudflare_unavailable", "Could not decrypt the stored Cloudflare token. Save it again.")
		return
	}
	zones, err := cl.ListZones(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "cloudflare_unavailable", "Could not list Cloudflare zones. Check the token has Zone Read permission.")
		return
	}
	recorded, _ := h.store.ListCloudflareZones(ctx)
	byID := map[string]store.CloudflareZone{}
	for _, z := range recorded {
		byID[z.ZoneID] = z
	}
	out := make([]gin.H, 0, len(zones))
	for _, z := range zones {
		imported := false
		domainID := ""
		if r, ok := byID[z.ID]; ok && r.Tracked {
			imported = true
			domainID = r.DomainID
		}
		out = append(out, gin.H{
			"id": z.ID, "name": z.Name, "status": z.Status, "nameServers": z.NameServers,
			"imported": imported, "domainId": domainID,
		})
	}
	c.JSON(http.StatusOK, gin.H{"zones": out})
}

func (h *handlers) importCloudflareZones(c *gin.Context) {
	if !requireProjectWrite(c) || !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req struct {
		ZoneIDs []string `json:"zoneIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send zoneIds as JSON.")
		return
	}
	if len(req.ZoneIDs) < 1 || len(req.ZoneIDs) > 100 {
		fail(c, http.StatusBadRequest, "invalid_zones", "Choose between 1 and 100 zones to import.")
		return
	}
	seen := map[string]bool{}
	zoneIDs := make([]string, 0, len(req.ZoneIDs))
	for _, raw := range req.ZoneIDs {
		id := strings.TrimSpace(raw)
		if id == "" || len(id) > 128 || seen[id] {
			continue
		}
		seen[id] = true
		zoneIDs = append(zoneIDs, id)
	}
	if len(zoneIDs) == 0 {
		fail(c, http.StatusBadRequest, "invalid_zones", "Choose at least one zone to import.")
		return
	}
	ctx := c.Request.Context()
	cred, err := h.store.GetCloudflareCredential(ctx)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusServiceUnavailable, "cloudflare_not_configured", "Store a read-only Cloudflare token first.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Cloudflare connection.")
		return
	}
	cl, err := h.cloudflareClient(c, cred)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "cloudflare_unavailable", "Could not decrypt the stored Cloudflare token. Save it again.")
		return
	}
	cfZones, err := cl.ListZones(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "cloudflare_unavailable", "Could not list Cloudflare zones. Check the token has Zone Read permission.")
		return
	}
	byID := map[string]cloudflare.Zone{}
	for _, z := range cfZones {
		byID[z.ID] = z
	}
	imported := []gin.H{}
	skipped := []gin.H{}
	domains := []gin.H{}
	for _, zoneID := range zoneIDs {
		zone, ok := byID[zoneID]
		if !ok {
			skipped = append(skipped, gin.H{"zoneId": zoneID, "reason": "zone not found in the Cloudflare account"})
			continue
		}
		zoneName := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone.Name), "."))
		if zoneName == "" {
			skipped = append(skipped, gin.H{"zoneId": zoneID, "reason": "zone has no name"})
			continue
		}
		token, err := randomToken()
		if err != nil {
			skipped = append(skipped, gin.H{"zoneId": zoneID, "reason": "could not create verification token"})
			continue
		}
		domain, created, err := h.store.EnsureCloudflareDomain(ctx, zone.ID, zoneName, token)
		if err != nil {
			skipped = append(skipped, gin.H{"zoneId": zoneID, "reason": "could not store tracked domain"})
			continue
		}
		if _, err := h.store.UpsertCloudflareZone(ctx, store.CloudflareZone{
			ZoneID: zone.ID, ZoneName: zoneName, Status: zone.Status,
			NameServers: zone.NameServers, DomainID: domain.ID, Tracked: true,
		}); err != nil {
			skipped = append(skipped, gin.H{"zoneId": zoneID, "reason": "could not record zone state"})
			continue
		}
		if created && h.entities != nil {
			_, _ = h.entities.SyncDomain(ctx, domain)
		}
		if h.queue != nil {
			_ = h.enqueueProjectJob(c, "cloudflare.sync", map[string]any{
				"domain_id": domain.ID, "zone_id": zone.ID,
			}, 4)
			for _, section := range []string{"registration", "tls", "hosting", "headers", "seo"} {
				_ = h.enqueueProjectJob(c, "domain.refresh", map[string]any{
					"domain_id": domain.ID, "section": section,
				}, 4)
			}
		}
		imported = append(imported, gin.H{
			"zoneId": zone.ID, "zoneName": zoneName, "domainId": domain.ID, "created": created,
		})
		domains = append(domains, domainJSON(domain))
	}
	c.JSON(http.StatusOK, gin.H{"imported": imported, "skipped": skipped, "domains": domains})
}

var _ = time.Now
