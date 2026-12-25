package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

func (h *handlers) listAdminAudit(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	limit, ok := parseAnalyticsLimit(c, 100)
	if !ok {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(c.Query("kind")))
	if utf8.RuneCountInString(kind) > 64 || strings.ContainsRune(kind, 0) {
		fail(c, http.StatusBadRequest, "invalid_kind", "Use a kind up to 64 characters.")
		return
	}
	if h.store == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Audit storage is unavailable.")
		return
	}
	entries, err := h.store.ListAdminAudit(c.Request.Context(), limit, kind)
	if err != nil {
		if h.log != nil {
			h.log.Error("list admin audit", "err", err)
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the audit log.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}
