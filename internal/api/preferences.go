package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/prefs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type preferencesResponse struct {
	prefs.Preferences
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

func preferencesJSON(saved store.UserPreferences) preferencesResponse {
	p := prefs.FromStored(saved.Prefs)
	var updated *time.Time
	if !saved.UpdatedAt.IsZero() {
		t := saved.UpdatedAt.UTC()
		updated = &t
	}
	return preferencesResponse{Preferences: p, UpdatedAt: updated}
}

func (h *handlers) loadPreferences(ctx context.Context, userID string) (preferencesResponse, error) {
	saved, err := h.store.Preferences(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return preferencesResponse{Preferences: prefs.Default()}, nil
	}
	if err != nil {
		return preferencesResponse{}, err
	}
	return preferencesJSON(saved), nil
}

func (h *handlers) getPreferences(c *gin.Context) {
	resp, err := h.loadPreferences(c.Request.Context(), userOf(c).ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load preferences.")
		return
	}
	c.JSON(http.StatusOK, resp)
}

type preferenceUpdateRequest struct {
	Reset *bool `json:"reset"`
	prefs.Preferences
}

func (h *handlers) putPreferences(c *gin.Context) {
	var req preferenceUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the preference fields as JSON.")
		return
	}
	userID := userOf(c).ID
	if req.Reset != nil && *req.Reset {
		if err := h.store.DeletePreferences(c.Request.Context(), userID); err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not reset preferences.")
			return
		}
		c.JSON(http.StatusOK, preferencesResponse{Preferences: prefs.Default()})
		return
	}
	normalized, err := prefs.Normalize(req.Preferences)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_preferences", "Preferences are invalid: "+err.Error()+".")
		return
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save preferences.")
		return
	}
	saved, err := h.store.SavePreferences(c.Request.Context(), userID, raw)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save preferences.")
		return
	}
	c.JSON(http.StatusOK, preferencesJSON(saved))
}
