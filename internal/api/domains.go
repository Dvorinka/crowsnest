package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func validTags(tags []string) ([]string, bool) {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || utf8.RuneCountInString(tag) > 40 || strings.ContainsAny(tag, ",;") {
			return nil, false
		}
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out, true
}

type domainCreateRequest struct {
	Input string   `json:"input"`
	Tags  []string `json:"tags"`
}

func (h *handlers) createDomains(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	var req domainCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send input containing one or more domains.")
		return
	}
	candidates := intel.SplitPastedDomains(req.Input)
	if len(candidates) == 0 {
		fail(c, http.StatusBadRequest, "invalid_domain", "Paste at least one domain.")
		return
	}
	if len(candidates) > 100 {
		fail(c, http.StatusBadRequest, "too_many_domains", "Add at most 100 domains at once.")
		return
	}
	tags, ok := validTags(req.Tags)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_tags", "Tags are lowercase words up to 40 characters, without commas or semicolons.")
		return
	}
	created := []gin.H{}
	rejected := []gin.H{}
	for _, candidate := range candidates {
		normalized, err := intel.NormalizeDomain(candidate)
		if err != nil {
			rejected = append(rejected, gin.H{"input": candidate, "reason": err.Error()})
			continue
		}
		token, err := randomToken()
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create verification tokens.")
			return
		}
		d, err := h.store.CreateDomain(c.Request.Context(), normalized.Name, normalized.UnicodeName, normalized.Registrable, token, tags)
		if errors.Is(err, store.ErrExists) {
			rejected = append(rejected, gin.H{"input": candidate, "reason": "domain is already tracked"})
			continue
		}
		if err != nil {
			h.log.ErrorContext(c.Request.Context(), "create domain", "error", err)
			rejected = append(rejected, gin.H{"input": candidate, "reason": "database error"})
			continue
		}
		h.enqueueDomainRefresh(c, d.ID)
		created = append(created, domainJSON(d))
	}
	status := http.StatusCreated
	if len(created) == 0 {
		status = http.StatusConflict
	}
	c.JSON(status, gin.H{"domains": created, "rejected": rejected})
}

func (h *handlers) enqueueDomainRefresh(c *gin.Context, domainID string) {
	if h.queue == nil {
		return
	}
	for _, section := range intelSections {
		_ = h.queue.Enqueue(c.Request.Context(), "domain.refresh", map[string]string{"domain_id": domainID, "section": section}, time.Now(), 4)
	}
}

func (h *handlers) domainByParam(c *gin.Context) (store.Domain, bool) {
	name := strings.ToLower(strings.TrimSpace(c.Param("name")))
	d, err := h.store.DomainByName(c.Request.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That domain is not tracked.")
		return store.Domain{}, false
	}
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "load domain", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the domain.")
		return store.Domain{}, false
	}
	return d, true
}

func (h *handlers) listDomains(c *gin.Context) {
	domains, err := h.store.ListDomains(c.Request.Context(), c.Query("archived") == "true")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list domains.")
		return
	}
	out := make([]gin.H, 0, len(domains))
	for _, d := range domains {
		item, err := h.domainSummary(c.Request.Context(), d)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble domain summaries.")
			return
		}
		out = append(out, item)
	}
	c.JSON(http.StatusOK, gin.H{"domains": out})
}

func (h *handlers) getDomain(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	summary, err := h.domainSummary(c.Request.Context(), d)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble the domain report.")
		return
	}
	changes, err := h.store.ListDomainChanges(c.Request.Context(), d.ID, 50)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load domain changes.")
		return
	}
	changeOut := []gin.H{}
	for _, ch := range changes {
		var prior, next any
		if ch.PriorValue != nil {
			_ = json.Unmarshal(*ch.PriorValue, &prior)
		}
		if ch.NextValue != nil {
			_ = json.Unmarshal(*ch.NextValue, &next)
		}
		changeOut = append(changeOut, gin.H{"id": ch.ID, "section": ch.Section, "path": ch.Path, "priorValue": prior, "nextValue": next, "firstSeenAt": ch.FirstSeenAt, "confirmedAt": ch.ConfirmedAt})
	}
	monitors, err := h.store.MonitorsByDomain(c.Request.Context(), d.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load linked monitors.")
		return
	}
	monitorOut := []gin.H{}
	for _, m := range monitors {
		item, err := h.monitorJSON(c.Request.Context(), m)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
			return
		}
		monitorOut = append(monitorOut, item)
	}
	response := gin.H{"changes": changeOut, "monitors": monitorOut}
	for key, value := range summary {
		response[key] = value
	}
	c.JSON(http.StatusOK, response)
}

type domainPatchRequest struct {
	Tags             *[]string `json:"tags"`
	DomainThresholds *[]int32  `json:"domainThresholds"`
	CertThresholds   *[]int32  `json:"certThresholds"`
}

func validThresholds(v []int32) bool {
	if len(v) == 0 || len(v) > 10 {
		return false
	}
	for _, n := range v {
		if n < 0 || n > 365 {
			return false
		}
	}
	return true
}

func (h *handlers) updateDomain(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	var req domainPatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the domain fields to change.")
		return
	}
	tags := d.Tags
	if req.Tags != nil {
		var valid bool
		tags, valid = validTags(*req.Tags)
		if !valid {
			fail(c, http.StatusBadRequest, "invalid_tags", "Tags are lowercase words up to 40 characters, without commas or semicolons.")
			return
		}
	}
	domainThresholds := d.DomainThresholds
	if req.DomainThresholds != nil {
		domainThresholds = *req.DomainThresholds
		if !validThresholds(domainThresholds) {
			fail(c, http.StatusBadRequest, "invalid_thresholds", "Use 1-10 day thresholds between 0 and 365.")
			return
		}
	}
	certThresholds := d.CertThresholds
	if req.CertThresholds != nil {
		certThresholds = *req.CertThresholds
		if !validThresholds(certThresholds) {
			fail(c, http.StatusBadRequest, "invalid_thresholds", "Use 1-10 day thresholds between 0 and 365.")
			return
		}
	}
	if err := h.store.UpdateDomain(c.Request.Context(), d.ID, tags, domainThresholds, certThresholds); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the domain.")
		return
	}
	d, _ = h.store.DomainByID(c.Request.Context(), d.ID)
	c.JSON(http.StatusOK, domainJSON(d))
}

func (h *handlers) archiveDomain(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	if err := h.store.ArchiveDomain(c.Request.Context(), d.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not archive the domain.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) refreshDomain(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	h.enqueueDomainRefresh(c, d.ID)
	c.JSON(http.StatusAccepted, gin.H{"ok": true})
}

type verifyRequest struct {
	Method string `json:"method"`
}

func (h *handlers) verifyDomain(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	var req verifyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send method dns-txt, html-file or meta-tag.")
		return
	}
	var verified bool
	var detail string
	var err error
	switch req.Method {
	case "dns-txt":
		verified, detail, err = intel.VerifyDNSTXT(c.Request.Context(), h.dnsResolver, d.Name, d.VerificationToken)
	case "html-file":
		verified, detail, err = intel.VerifyHTMLFile(c.Request.Context(), safenet.HTTPClient(h.allowPrivate, 10*time.Second), d.Name, d.VerificationToken)
	case "meta-tag":
		verified, detail, err = intel.VerifyMetaTag(c.Request.Context(), safenet.HTTPClient(h.allowPrivate, 10*time.Second), d.Name, d.VerificationToken)
	default:
		fail(c, http.StatusBadRequest, "invalid_method", "Use dns-txt, html-file or meta-tag.")
		return
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"verified": false, "method": req.Method, "detail": detail + ": " + err.Error()})
		return
	}
	if verified {
		if err := h.store.MarkDomainVerified(c.Request.Context(), d.ID, req.Method); err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Verification passed but could not be saved.")
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"verified": verified, "method": req.Method, "detail": detail})
}

func (h *handlers) getDomainFavicon(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	path, contentType, err := intel.FaviconFile(h.dataDir, d.Name)
	if err != nil {
		c.Status(http.StatusNoContent)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.Header("Content-Type", contentType)
	c.File(path)
}

func rawJSONValue(raw *json.RawMessage) any {
	if raw == nil || len(*raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(*raw, &value); err != nil {
		return nil
	}
	return value
}

func (h *handlers) listChanges(c *gin.Context) {
	items, err := h.store.ListRecentChanges(c.Request.Context(), 30)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load recent changes.")
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
		out = append(out, gin.H{
			"id": item.ID, "domainName": item.DomainName, "section": item.Section, "path": item.Path,
			"priorValue": rawJSONValue(item.PriorValue), "nextValue": rawJSONValue(item.NextValue),
			"firstSeenAt": item.FirstSeenAt, "confirmedAt": item.ConfirmedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"changes": out})
}

func (h *handlers) listSubdomains(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	items, err := h.store.ListSubdomains(c.Request.Context(), d.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load subdomains.")
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, s := range items {
		out = append(out, gin.H{
			"id": s.ID, "domainId": s.DomainID, "subdomain": s.Subdomain,
			"source": s.Source, "ip": s.IP, "firstSeen": s.FirstSeen, "lastSeen": s.LastSeen,
		})
	}
	c.JSON(http.StatusOK, gin.H{"subdomains": out})
}

type subdomainDiscoverRequest struct {
	Source string `json:"source"` // "ct", "dns", or empty for both
}

func (h *handlers) discoverSubdomains(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	if h.queue == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Job queue is not configured.")
		return
	}
	err := h.queue.Enqueue(c.Request.Context(), "subdomain.discover", map[string]string{"domain_id": d.ID}, time.Now(), 3)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not enqueue subdomain discovery.")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"accepted": true, "domainId": d.ID})
}

func (h *handlers) deleteSubdomain(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	subdomain := strings.ToLower(strings.TrimSpace(c.Param("subdomain")))
	if subdomain == "" {
		fail(c, http.StatusBadRequest, "invalid_request", "A subdomain is required.")
		return
	}
	if err := h.store.DeleteSubdomain(c.Request.Context(), d.ID, subdomain); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That subdomain is not tracked for this domain.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the subdomain.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) listScreenshots(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	items, err := h.store.ListScreenshots(c.Request.Context(), d.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load screenshots.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"screenshots": items})
}

func (h *handlers) captureScreenshot(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	if d.ArchivedAt != nil {
		fail(c, http.StatusConflict, "conflict", "This domain is archived.")
		return
	}
	if h.chromiumPath == "" {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Screenshot capture is disabled.")
		return
	}
	select {
	case h.screenshotSlot <- struct{}{}:
		defer func() { <-h.screenshotSlot }()
	default:
		fail(c, http.StatusConflict, "conflict", "A screenshot capture is already in progress.")
		return
	}

	const width, height = 1280, 800
	ctx := c.Request.Context()
	url := "https://" + d.Name
	png, err := intel.CaptureScreenshot(ctx, h.chromiumPath, url, h.allowPrivate, width, height)
	if err != nil {
		h.log.Warn("screenshot capture failed", "domain", d.Name, "error", err)
		fail(c, http.StatusBadGateway, "capture_failed", "Could not capture the homepage.")
		return
	}
	item, err := h.store.InsertScreenshot(ctx, d.ID, url, png, width, height)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the screenshot.")
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *handlers) getScreenshot(c *gin.Context) {
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	png, err := h.store.ScreenshotPNG(c.Request.Context(), d.ID, c.Param("shotId"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That screenshot is not tracked for this domain.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the screenshot.")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "image/png", png)
}

func (h *handlers) deleteScreenshot(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	d, ok := h.domainByParam(c)
	if !ok {
		return
	}
	shotID := strings.TrimSpace(c.Param("shotId"))
	if shotID == "" {
		fail(c, http.StatusBadRequest, "invalid_request", "A screenshot id is required.")
		return
	}
	if err := h.store.DeleteScreenshot(c.Request.Context(), d.ID, shotID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That screenshot is not tracked for this domain.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the screenshot.")
		return
	}
	c.Status(http.StatusNoContent)
}
