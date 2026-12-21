package api

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func maintenanceJSON(w store.MaintenanceWindow, domainName string) gin.H {
	return gin.H{
		"id": w.ID, "title": w.Title, "domainId": w.DomainID, "domainName": domainName,
		"monitorId": w.MonitorID, "startsAt": w.StartsAt, "endsAt": w.EndsAt,
		"rrule": w.RRule, "createdAt": w.CreatedAt,
	}
}

func (h *handlers) listMaintenanceWindows(c *gin.Context) {
	windows, err := h.store.ListMaintenanceWindows(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load maintenance windows.")
		return
	}
	out := []gin.H{}
	for _, w := range windows {
		if !w.Active {
			continue
		}
		domainName := ""
		if w.DomainID != nil {
			if d, err := h.store.DomainByID(c.Request.Context(), *w.DomainID); err == nil {
				domainName = d.Name
			}
		}
		out = append(out, maintenanceJSON(w, domainName))
	}
	c.JSON(http.StatusOK, gin.H{"windows": out})
}

type maintenanceWindowInput struct {
	Title     string    `json:"title"`
	DomainID  *string   `json:"domainId"`
	MonitorID *string   `json:"monitorId"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	RRule     *string   `json:"rrule"`
}

func (h *handlers) createMaintenanceWindow(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req maintenanceWindowInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send title, startsAt and endsAt.")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || utf8.RuneCountInString(title) > 160 {
		fail(c, http.StatusBadRequest, "invalid_title", "Enter a title up to 160 characters.")
		return
	}
	if !req.EndsAt.After(req.StartsAt) {
		fail(c, http.StatusBadRequest, "invalid_window", "The window must end after it starts.")
		return
	}
	if req.DomainID != nil {
		if _, err := h.store.DomainByID(c.Request.Context(), *req.DomainID); errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusBadRequest, "unknown_domain", "That domain does not exist.")
			return
		}
	}
	if req.MonitorID != nil {
		if _, err := h.store.MonitorByID(c.Request.Context(), *req.MonitorID); errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusBadRequest, "unknown_monitor", "That monitor does not exist.")
			return
		}
	}
	if req.RRule != nil && strings.TrimSpace(*req.RRule) != "" {
		if !store.ValidRRule(*req.RRule) {
			fail(c, http.StatusBadRequest, "invalid_rrule", "Use FREQ=DAILY or FREQ=WEEKLY, optionally with INTERVAL, COUNT or UNTIL (RFC 3339).")
			return
		}
	} else {
		req.RRule = nil
	}
	w, err := h.store.CreateMaintenanceWindow(c.Request.Context(), store.MaintenanceWindow{
		Title: title, DomainID: req.DomainID, MonitorID: req.MonitorID,
		StartsAt: req.StartsAt, EndsAt: req.EndsAt, RRule: req.RRule,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the maintenance window.")
		return
	}
	domainName := ""
	if w.DomainID != nil {
		if d, err := h.store.DomainByID(c.Request.Context(), *w.DomainID); err == nil {
			domainName = d.Name
		}
	}
	c.JSON(http.StatusCreated, maintenanceJSON(w, domainName))
}

func (h *handlers) deleteMaintenanceWindow(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteMaintenanceWindow(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That maintenance window does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the maintenance window.")
		return
	}
	c.Status(http.StatusNoContent)
}
