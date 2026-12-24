package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func dashboardWriteError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, store.ErrExists):
		fail(c, http.StatusConflict, "name_exists", "A dashboard with that name already exists in this project.")
	case errors.Is(err, store.ErrConflict):
		fail(c, http.StatusConflict, "conflict", "The dashboard changed since it was loaded. Reload and try again.")
	case errors.Is(err, store.ErrInvalid):
		fail(c, http.StatusBadRequest, "invalid_dashboard", "Check the dashboard name, variables, panel kinds, layouts and PromQL queries.")
	case errors.Is(err, store.ErrNotFound):
		fail(c, http.StatusNotFound, "not_found", "That dashboard or panel does not exist in this project.")
	default:
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not complete the dashboard request.")
	}
}

func (h *handlers) listDashboards(c *gin.Context) {
	dashboards, err := h.store.ListDashboards(c.Request.Context())
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"dashboards": dashboards})
}

func (h *handlers) createDashboard(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in store.DashboardInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the dashboard name and fields as JSON.")
		return
	}
	created, err := h.store.CreateDashboard(c.Request.Context(), in)
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"dashboard": created})
}

func (h *handlers) getDashboard(c *gin.Context) {
	dashboard, err := h.store.GetDashboard(c.Request.Context(), c.Param("id"))
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"dashboard": dashboard})
}

type dashboardPatchInput struct {
	Name              *string                    `json:"name"`
	Description       *string                    `json:"description"`
	Tags              *[]string                  `json:"tags"`
	Variables         *[]store.DashboardVariable `json:"variables"`
	ExpectedUpdatedAt *time.Time                 `json:"expectedUpdatedAt"`
}

func (h *handlers) updateDashboard(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in dashboardPatchInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the dashboard fields to change as JSON.")
		return
	}
	updated, err := h.store.UpdateDashboard(c.Request.Context(), c.Param("id"), store.DashboardPatch{
		Name: in.Name, Description: in.Description, Tags: in.Tags,
		Variables: in.Variables, ExpectedUpdatedAt: in.ExpectedUpdatedAt,
	})
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"dashboard": updated})
}

func (h *handlers) deleteDashboard(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.DeleteDashboard(c.Request.Context(), c.Param("id")); err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) createDashboardPanel(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in store.PanelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the panel fields as JSON.")
		return
	}
	panel, err := h.store.CreatePanel(c.Request.Context(), c.Param("id"), in)
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"panel": panel})
}

type panelPatchInput struct {
	Title             *string          `json:"title"`
	Kind              *string          `json:"kind"`
	Query             *string          `json:"query"`
	Unit              *string          `json:"unit"`
	Description       *string          `json:"description"`
	X                 *int             `json:"x"`
	Y                 *int             `json:"y"`
	W                 *int             `json:"w"`
	H                 *int             `json:"h"`
	Options           *json.RawMessage `json:"options"`
	ExpectedUpdatedAt *time.Time       `json:"expectedUpdatedAt"`
}

func (h *handlers) updateDashboardPanel(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in panelPatchInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the panel fields to change as JSON.")
		return
	}
	updated, err := h.store.UpdatePanel(c.Request.Context(), c.Param("id"), store.PanelPatch{
		Title: in.Title, Kind: in.Kind, Query: in.Query, Unit: in.Unit,
		Description: in.Description, X: in.X, Y: in.Y, W: in.W, H: in.H,
		Options: in.Options, ExpectedUpdatedAt: in.ExpectedUpdatedAt,
	})
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"panel": updated})
}

func (h *handlers) deleteDashboardPanel(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.DeletePanel(c.Request.Context(), c.Param("id")); err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
