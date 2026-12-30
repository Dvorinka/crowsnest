package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/Dvorinka/crowsnest/internal/statuspage"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

const (
	statusPageUnlockTTL        = 15 * time.Minute
	statusPageMaxPasswordBytes = 72
)

func statusPageJSON(p store.StatusPage) gin.H {
	var groups any
	_ = json.Unmarshal(p.Groups, &groups)
	if groups == nil {
		groups = []any{}
	}
	return gin.H{
		"id": p.ID, "slug": p.Slug, "title": p.Title, "groups": groups,
		"customCss": p.CustomCSS, "passwordProtected": p.PasswordHash != "", "private": p.Private,
		"createdAt": p.CreatedAt, "updatedAt": p.UpdatedAt,
	}
}

func (h *handlers) listStatusPages(c *gin.Context) {
	pages, err := h.store.ListStatusPages(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list status pages.")
		return
	}
	out := make([]gin.H, 0, len(pages))
	for _, p := range pages {
		out = append(out, statusPageJSON(p))
	}
	c.JSON(http.StatusOK, gin.H{"pages": out})
}

func (h *handlers) getStatusPageConfig(c *gin.Context) {
	p, err := h.store.StatusPageBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	c.JSON(http.StatusOK, statusPageJSON(p))
}

type statusPageInput struct {
	Title     string          `json:"title"`
	Groups    json.RawMessage `json:"groups"`
	CustomCSS *string         `json:"customCss"`
	Password  *string         `json:"password"`
	Private   *bool           `json:"private"`
}

func validStatusGroups(raw json.RawMessage) bool {
	var groups []struct {
		Name       string   `json:"name"`
		MonitorIDs []string `json:"monitorIds"`
	}
	if len(raw) == 0 {
		return false
	}
	if err := json.Unmarshal(raw, &groups); err != nil {
		return false
	}
	if len(groups) == 0 || len(groups) > 20 {
		return false
	}
	for _, group := range groups {
		if strings.TrimSpace(group.Name) == "" || len(group.MonitorIDs) == 0 || len(group.MonitorIDs) > 100 {
			return false
		}
	}
	return true
}

func (h *handlers) statusPageMonitorsInProject(c *gin.Context, raw json.RawMessage) bool {
	var groups []struct {
		MonitorIDs []string `json:"monitorIds"`
	}
	if err := json.Unmarshal(raw, &groups); err != nil {
		return false
	}
	for _, group := range groups {
		for _, monitorID := range group.MonitorIDs {
			if _, err := h.store.MonitorByID(c.Request.Context(), monitorID); err != nil {
				return false
			}
		}
	}
	return true
}

func (h *handlers) putStatusPageConfig(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	slug := c.Param("slug")
	if !validate.StatusSlug(slug) {
		fail(c, http.StatusBadRequest, "invalid_slug", "Use lowercase letters, digits and dashes, up to 63 characters.")
		return
	}
	var req statusPageInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send title and groups.")
		return
	}
	if strings.TrimSpace(req.Title) == "" || utf8.RuneCountInString(req.Title) > 160 {
		fail(c, http.StatusBadRequest, "invalid_title", "Enter a title up to 160 characters.")
		return
	}
	if !validStatusGroups(req.Groups) || !h.statusPageMonitorsInProject(c, req.Groups) {
		fail(c, http.StatusBadRequest, "invalid_groups", "Use groups with a name and at least one monitor id from this project.")
		return
	}
	existing, err := h.store.StatusPageBySlug(c.Request.Context(), slug)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	customCSS := existing.CustomCSS
	if req.CustomCSS != nil {
		sanitized, err := statuspage.SanitizeCustomCSS(*req.CustomCSS)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_custom_css", err.Error())
			return
		}
		customCSS = sanitized
	}
	passwordHash := existing.PasswordHash
	if req.Password != nil {
		password := *req.Password
		if password == "" {
			passwordHash = ""
		} else {
			if len(password) > statusPageMaxPasswordBytes {
				fail(c, http.StatusBadRequest, "invalid_password", "Use a password up to 72 bytes.")
				return
			}
			if len(password) < 8 {
				fail(c, http.StatusBadRequest, "invalid_password", "Use a password of at least 8 characters.")
				return
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not protect the status page.")
				return
			}
			passwordHash = string(hash)
		}
	}
	private := existing.Private
	if req.Private != nil {
		private = *req.Private
	}
	p, err := h.store.UpsertStatusPageSettings(c.Request.Context(), slug, strings.TrimSpace(req.Title), req.Groups, customCSS, passwordHash, private)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the status page.")
		return
	}
	c.JSON(http.StatusOK, statusPageJSON(p))
}

// publicStatusPageBySlug resolves a public page, enforces the project scope,
// the status_pages module gate, published/private visibility and returns it.
func (h *handlers) publicStatusPageBySlug(c *gin.Context) (store.StatusPage, bool) {
	slug := c.Param("slug")
	projectID, err := h.store.ProjectIDForStatusPage(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	enabled, err := h.moduleEnabled(c.Request.Context(), "status_pages")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	if !enabled {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	p, err := h.store.StatusPageBySlug(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (!p.Published || p.Private)) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	return p, true
}

func statusPageUnlockCookieName(pageID string) string {
	sum := sha256.Sum256([]byte(pageID))
	return "cn_sp_" + hex.EncodeToString(sum[:6])
}

func (h *handlers) statusPageUnlockValue(pageID string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(h.secretKey))
	_, _ = mac.Write([]byte("statuspage-unlock:" + pageID + ":" + strconv.FormatInt(exp, 10)))
	return strconv.FormatInt(exp, 10) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *handlers) statusPageUnlocked(c *gin.Context, p store.StatusPage) bool {
	if p.PasswordHash == "" {
		return true
	}
	raw, err := c.Cookie(statusPageUnlockCookieName(p.ID))
	if err != nil || raw == "" {
		return false
	}
	expRaw, sig, ok := strings.Cut(raw, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, []byte(h.secretKey))
	_, _ = mac.Write([]byte("statuspage-unlock:" + p.ID + ":" + expRaw))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(sig), []byte(expected))
}

func (h *handlers) publicStatusPage(c *gin.Context) {
	p, ok := h.publicStatusPageBySlug(c)
	if !ok {
		return
	}
	if !h.statusPageUnlocked(c, p) {
		fail(c, http.StatusUnauthorized, "password_required", "This status page is password protected.")
		return
	}
	allMonitors, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load monitors.")
		return
	}
	monitorItems, err := h.monitorsJSON(c.Request.Context(), allMonitors)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
		return
	}
	byID := make(map[string]store.Monitor, len(allMonitors))
	itemByID := make(map[string]gin.H, len(allMonitors))
	names := make(map[string]string, len(allMonitors))
	for i, m := range allMonitors {
		byID[m.ID] = m
		itemByID[m.ID] = monitorItems[i]
		names[m.ID] = m.Name
	}
	now := time.Now()
	var groups []struct {
		Name       string   `json:"name"`
		MonitorIDs []string `json:"monitorIds"`
	}
	_ = json.Unmarshal(p.Groups, &groups)
	outGroups := []gin.H{}
	for _, group := range groups {
		monitors := []gin.H{}
		for _, monitorID := range group.MonitorIDs {
			m, ok := byID[monitorID]
			if !ok {
				continue
			}
			item := itemByID[monitorID]
			inMaintenance, _ := h.store.MonitorInMaintenanceForStatusPage(c.Request.Context(), m.ID, p.ID, now)
			monitors = append(monitors, gin.H{
				"id": m.ID, "name": m.Name, "type": m.Type, "status": m.Status,
				"uptime": item["uptime"], "history": item["history"], "avgMs": item["avgMs"], "lastCheckAt": m.LastCheckAt,
				"maintenance": inMaintenance,
			})
		}
		outGroups = append(outGroups, gin.H{"name": group.Name, "monitors": monitors})
	}
	incidents, err := h.store.ListIncidents(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load incidents.")
		return
	}
	incidentOut := []gin.H{}
	for _, incident := range incidents {
		incidentOut = append(incidentOut, incidentJSON(incident, names[incident.MonitorID]))
	}
	sanitizedCSS, _ := statuspage.SanitizeCustomCSS(p.CustomCSS)
	c.JSON(http.StatusOK, gin.H{
		"slug": p.Slug, "title": p.Title, "groups": outGroups, "incidents": incidentOut,
		"customCss": sanitizedCSS, "updatedAt": p.UpdatedAt,
	})
}

var (
	statusUnlockLimiter         = newAttemptLimiter(10, time.Minute)
	statusSubscribeLimiter      = newAttemptLimiter(20, time.Minute)
	statusSubscribeEmailLimiter = newAttemptLimiter(3, 10*time.Minute)
)

func (h *handlers) unlockStatusPage(c *gin.Context) {
	p, ok := h.publicStatusPageBySlug(c)
	if !ok {
		return
	}
	if p.PasswordHash == "" {
		fail(c, http.StatusBadRequest, "not_protected", "This status page is not password protected.")
		return
	}
	if !statusUnlockLimiter.allow("status-unlock:ip:"+c.ClientIP(), "status-unlock:"+c.ClientIP()+":"+p.ID) {
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many unlock attempts. Wait a minute and try again.")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the password.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(p.PasswordHash), []byte(req.Password)) != nil {
		fail(c, http.StatusUnauthorized, "invalid_password", "That password is not correct.")
		return
	}
	exp := time.Now().Add(statusPageUnlockTTL).Unix()
	cookie := http.Cookie{
		Name: statusPageUnlockCookieName(p.ID), Value: h.statusPageUnlockValue(p.ID, exp),
		Path: "/api/v1/public/status/" + p.Slug, MaxAge: int(statusPageUnlockTTL.Seconds()),
		HttpOnly: true, Secure: h.settingBool("CROWSNEST_SECURE_COOKIES", h.secureCookies), SameSite: http.SameSiteLaxMode,
	}
	http.SetCookie(c.Writer, &cookie)
	c.JSON(http.StatusOK, gin.H{"ok": true, "expiresAt": time.Unix(exp, 0).UTC()})
}

func validSubscribeEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return "", false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(addr.Address, email) || addr.Name != "" {
		return "", false
	}
	return email, true
}

func randomEmailToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (h *handlers) subscribeStatusPage(c *gin.Context) {
	p, ok := h.publicStatusPageBySlug(c)
	if !ok {
		return
	}
	if !h.statusPageUnlocked(c, p) {
		fail(c, http.StatusUnauthorized, "password_required", "This status page is password protected.")
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send an email address.")
		return
	}
	email, ok := validSubscribeEmail(req.Email)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_email", "Enter a valid email address.")
		return
	}
	if !statusSubscribeLimiter.allow("status-subscribe:ip:"+c.ClientIP(), "status-subscribe:"+c.ClientIP()+":"+p.ID) ||
		!statusSubscribeEmailLimiter.allow("status-subscribe:"+p.ID+":"+email) {
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many subscription requests. Wait a few minutes and try again.")
		return
	}
	smtpConfigured := strings.TrimSpace(h.settingString("SMTP_URL", h.smtpURL)) != ""
	rawToken := ""
	confirmHash := ""
	if smtpConfigured {
		var err error
		rawToken, err = randomEmailToken()
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create a confirmation token.")
			return
		}
		confirmHash = statuspage.HashToken(rawToken)
	}
	sub, err := h.store.SubscribeStatusPage(c.Request.Context(), p.ID, email, confirmHash, !smtpConfigured)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the subscription.")
		return
	}
	if sub.ConfirmedAt != nil && smtpConfigured {
		// Already confirmed subscriber: return success without resending.
		c.JSON(http.StatusOK, gin.H{"subscribed": true, "alreadyConfirmed": true, "confirmationRequired": false})
		return
	}
	if smtpConfigured {
		notifier := statusPageNotifierFor(h)
		if err := notifier.SendSubscriptionConfirmation(c.Request.Context(), p, email, rawToken); err != nil {
			fail(c, http.StatusServiceUnavailable, "email_failed", "Could not send the confirmation email. Try again shortly.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"subscribed": true, "confirmationRequired": true, "alreadyConfirmed": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscribed": true, "confirmationRequired": false, "confirmed": true})
}

// publicStatusPageBySlugForToken resolves a page for email token links. It
// still enforces project scope and the module gate, but does not require the
// password cookie or published/private visibility so confirmation and
// unsubscribe links keep working without authentication.
func (h *handlers) publicStatusPageBySlugForToken(c *gin.Context) (store.StatusPage, bool) {
	slug := c.Param("slug")
	projectID, err := h.store.ProjectIDForStatusPage(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	enabled, err := h.moduleEnabled(c.Request.Context(), "status_pages")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	if !enabled {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	p, err := h.store.StatusPageBySlug(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	return p, true
}

func (h *handlers) confirmStatusPageSubscriber(c *gin.Context) {
	p, ok := h.publicStatusPageBySlugForToken(c)
	if !ok {
		return
	}
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		statusPageHTML(c, http.StatusBadRequest, "Invalid confirmation link", "This confirmation link is incomplete.")
		return
	}
	email, err := h.store.ConfirmStatusPageSubscriber(c.Request.Context(), p.ID, statuspage.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		statusPageHTML(c, http.StatusBadRequest, "Invalid or expired link", "This confirmation link is no longer valid.")
		return
	}
	if err != nil {
		statusPageHTML(c, http.StatusServiceUnavailable, "Could not confirm", "Try again shortly.")
		return
	}
	statusPageHTML(c, http.StatusOK, "Subscription confirmed", fmt.Sprintf("%s is now subscribed to %s status updates.", email, p.Title))
}

func (h *handlers) unsubscribeStatusPage(c *gin.Context) {
	p, ok := h.publicStatusPageBySlugForToken(c)
	if !ok {
		return
	}
	token := strings.TrimSpace(c.Query("token"))
	subID, valid := statuspage.ParseUnsubscribeToken(h.secretKey, p.ID, token)
	if !valid {
		statusPageHTML(c, http.StatusBadRequest, "Invalid unsubscribe link", "This unsubscribe link is not valid.")
		return
	}
	if err := h.store.DeleteStatusPageSubscriber(c.Request.Context(), p.ID, subID); errors.Is(err, store.ErrNotFound) {
		statusPageHTML(c, http.StatusOK, "Already unsubscribed", "This email is no longer subscribed.")
		return
	} else if err != nil {
		statusPageHTML(c, http.StatusServiceUnavailable, "Could not unsubscribe", "Try again shortly.")
		return
	}
	statusPageHTML(c, http.StatusOK, "Unsubscribed", "You will no longer receive status updates by email.")
}

func statusPageHTML(c *gin.Context, status int, title, body string) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Status(status)
	_, _ = fmt.Fprintf(c.Writer, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title></head><body style="font-family:system-ui,sans-serif;max-width:40rem;margin:3rem auto;padding:0 1rem;line-height:1.5"><h1>%s</h1><p>%s</p><p><a href="/status/%s">Back to status</a></p></body></html>`,
		html.EscapeString(title), html.EscapeString(title), html.EscapeString(body), html.EscapeString(c.Param("slug")))
}

func (h *handlers) ownedStatusPage(c *gin.Context) (store.StatusPage, bool) {
	p, err := h.store.StatusPageBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return store.StatusPage{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return store.StatusPage{}, false
	}
	return p, true
}

func (h *handlers) listStatusPageSubscribers(c *gin.Context) {
	p, ok := h.ownedStatusPage(c)
	if !ok {
		return
	}
	subs, err := h.store.ListStatusPageSubscribers(c.Request.Context(), p.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list subscribers.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscribers": subs})
}

func (h *handlers) deleteStatusPageSubscriber(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	p, ok := h.ownedStatusPage(c)
	if !ok {
		return
	}
	err := h.store.DeleteStatusPageSubscriber(c.Request.Context(), p.ID, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That subscriber does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the subscriber.")
		return
	}
	c.Status(http.StatusNoContent)
}

func statusPageNotifierFor(h *handlers) *statuspage.Notifier {
	return &statuspage.Notifier{
		Store: h.store, SMTPURL: h.settingString("SMTP_URL", h.smtpURL), SecretKey: h.secretKey,
		PublicURL: h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), Log: h.log,
	}
}
