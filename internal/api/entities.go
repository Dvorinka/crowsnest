package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listEntities(c *gin.Context) {
	if h.entities == nil {
		c.JSON(http.StatusOK, gin.H{"entities": []entity.Entity{}})
		return
	}
	items, err := h.entities.ListEntities(c.Request.Context(), c.Query("kind"))
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_kind", "Use a supported entity kind.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list entities.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"entities": items})
}

func (h *handlers) getEntity(c *gin.Context) {
	if h.entities == nil {
		fail(c, http.StatusNotFound, "not_found", "That entity does not exist.")
		return
	}
	ent, err := h.entities.GetEntity(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That entity does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the entity.")
		return
	}
	links, err := h.entities.ListLinksForEntity(c.Request.Context(), ent.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load entity links.")
		return
	}
	changes, err := h.entities.ListChangeEvents(c.Request.Context(), "", ent.ID, 50)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load entity change events.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"entity": ent, "links": links, "changes": changes})
}

func (h *handlers) listChangeEvents(c *gin.Context) {
	if h.entities == nil {
		c.JSON(http.StatusOK, gin.H{"changes": []entity.ChangeEvent{}})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if limit < 1 || limit > 200 {
		fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 200.")
		return
	}
	changes, err := h.entities.ListChangeEvents(c.Request.Context(), c.Query("environment"), "", limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list change events.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"changes": changes})
}

type changeEventRequest struct {
	EntityID    *string         `json:"entityId"`
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Version     string          `json:"version"`
	Environment string          `json:"environment"`
	Meta        json.RawMessage `json:"meta"`
	OccurredAt  *time.Time      `json:"occurredAt"`
}

func (h *handlers) createChangeEvent(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if h.entities == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Change events are unavailable.")
		return
	}
	var req changeEventRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send kind and title.")
		return
	}
	if len(req.Meta) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(req.Meta, &obj); err != nil || obj == nil {
			fail(c, http.StatusBadRequest, "invalid_meta", "Meta must be a JSON object.")
			return
		}
	}
	ce, err := h.entities.RecordChangeEvent(c.Request.Context(), entity.ChangeInput{
		EntityID:    req.EntityID,
		Kind:        req.Kind,
		Title:       req.Title,
		Version:     req.Version,
		Environment: req.Environment,
		Meta:        req.Meta,
		OccurredAt:  req.OccurredAt,
	})
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That entity does not exist in this project.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_change", "Provide a supported change kind and title up to 200 characters.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the change event.")
		return
	}
	c.JSON(http.StatusCreated, ce)
}
