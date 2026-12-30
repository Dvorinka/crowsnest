package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) getWebPushVapidKey(c *gin.Context) {
	pub, _, err := h.store.GetOrCreateVAPIDKeys(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the Web Push key.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"publicKey": pub, "enabled": true})
}

func (h *handlers) listWebPushSubscriptions(c *gin.Context) {
	subs, err := h.store.ListWebPushSubscriptions(c.Request.Context(), userOf(c).ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list Web Push subscriptions.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscriptions": subs})
}

type webPushSubscriptionInput struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func (h *handlers) createWebPushSubscription(c *gin.Context) {
	var req webPushSubscriptionInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send endpoint and keys.")
		return
	}
	endpoint := strings.TrimSpace(req.Endpoint)
	u, err := url.Parse(endpoint)
	validScheme := err == nil && (u.Scheme == "https" || (h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate) && u.Scheme == "http"))
	if !validScheme || u.Hostname() == "" || u.User != nil || utf8.RuneCountInString(endpoint) > 2048 {
		fail(c, http.StatusBadRequest, "invalid_endpoint", "Use a valid https push service endpoint.")
		return
	}
	if err := notify.ValidateWebPushSubscriptionKeys(req.Keys.P256DH, req.Keys.Auth); err != nil {
		fail(c, http.StatusBadRequest, "invalid_keys", err.Error()+".")
		return
	}
	ua := c.GetHeader("User-Agent")
	if len(ua) > 300 {
		ua = ua[:300]
	}
	sub, err := h.store.UpsertWebPushSubscription(c.Request.Context(), userOf(c).ID, endpoint, strings.TrimSpace(req.Keys.P256DH), strings.TrimSpace(req.Keys.Auth), ua)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the Web Push subscription.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"subscription": sub})
}

func (h *handlers) deleteWebPushSubscription(c *gin.Context) {
	err := h.store.RevokeWebPushSubscription(c.Request.Context(), c.Param("id"), userOf(c).ID)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Web Push subscription not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not revoke the Web Push subscription.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
