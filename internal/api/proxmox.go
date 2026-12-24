package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type proxmoxConnectionInput struct {
	Name                *string   `json:"name"`
	Origin              *string   `json:"origin"`
	MonitorTokenEnv     *string   `json:"monitorTokenEnv"`
	ActionTokenEnv      *string   `json:"actionTokenEnv"`
	CACertPEM           *string   `json:"caCertPem"`
	AllowedVMIDs        *[]int    `json:"allowedVmids"`
	AllowedPool         *string   `json:"allowedPool"`
	ActionsEnabled      *bool     `json:"actionsEnabled"`
	AllowedActions      *[]string `json:"allowedActions"`
	ActionGuestVMIDs    *[]int    `json:"actionGuestVmids"`
	PollIntervalSeconds *int      `json:"pollIntervalSeconds"`
}

func (in proxmoxConnectionInput) apply(c *store.ProxmoxConnection) {
	if in.Name != nil {
		c.Name = *in.Name
	}
	if in.Origin != nil {
		c.Origin = *in.Origin
	}
	if in.MonitorTokenEnv != nil {
		c.MonitorTokenEnv = *in.MonitorTokenEnv
	}
	if in.ActionTokenEnv != nil {
		c.ActionTokenEnv = *in.ActionTokenEnv
	}
	if in.CACertPEM != nil {
		c.CACertPEM = *in.CACertPEM
	}
	if in.AllowedVMIDs != nil {
		c.AllowedVMIDs = append([]int{}, (*in.AllowedVMIDs)...)
	}
	if in.AllowedPool != nil {
		c.AllowedPool = *in.AllowedPool
	}
	if in.ActionsEnabled != nil {
		c.ActionsEnabled = *in.ActionsEnabled
	}
	if in.AllowedActions != nil {
		c.AllowedActions = append([]string{}, (*in.AllowedActions)...)
	}
	if in.ActionGuestVMIDs != nil {
		c.ActionGuestVMIDs = append([]int{}, (*in.ActionGuestVMIDs)...)
	}
	if in.PollIntervalSeconds != nil {
		c.PollIntervalSeconds = *in.PollIntervalSeconds
	}
}

func proxmoxInputError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, store.ErrInvalid):
		fail(c, http.StatusBadRequest, "invalid_connection", "Check the name, HTTPS origin, token environment names, allowed VMIDs/actions and poll interval (10-3600 seconds).")
	case errors.Is(err, store.ErrExists):
		fail(c, http.StatusConflict, "name_exists", "A Proxmox connection with that name already exists in this project.")
	case errors.Is(err, store.ErrNotFound):
		fail(c, http.StatusNotFound, "not_found", "That Proxmox connection does not exist.")
	default:
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not complete the Proxmox connection request.")
	}
	return true
}

func (h *handlers) listProxmoxConnections(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	connections, err := st.ListProxmoxConnections(c.Request.Context())
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"connections": connections})
}

func (h *handlers) createProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in proxmoxConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the Proxmox connection fields as JSON.")
		return
	}
	if in.Name == nil || in.Origin == nil || in.MonitorTokenEnv == nil {
		fail(c, http.StatusBadRequest, "invalid_connection", "Name, HTTPS origin and monitoring token environment name are required.")
		return
	}
	var conn store.ProxmoxConnection
	in.apply(&conn)
	st := h.store.ForProject(projectOf(c))
	created, err := st.CreateProxmoxConnection(c.Request.Context(), conn)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"connection": created})
}

func (h *handlers) getProxmoxConnection(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	conn, err := st.GetProxmoxConnection(ctx, c.Param("id"))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	guests, err := st.ListProxmoxGuests(ctx, conn.ID)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"connection": conn, "guests": guests})
}

func (h *handlers) updateProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in proxmoxConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the Proxmox connection fields to change.")
		return
	}
	st := h.store.ForProject(projectOf(c))
	ctx := c.Request.Context()
	existing, err := st.GetProxmoxConnection(ctx, c.Param("id"))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	in.apply(&existing)
	updated, err := st.UpdateProxmoxConnection(ctx, existing.ID, existing)
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"connection": updated})
}

func (h *handlers) deleteProxmoxConnection(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	st := h.store.ForProject(projectOf(c))
	if err := st.DeleteProxmoxConnection(c.Request.Context(), c.Param("id")); err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) listProxmoxGuests(c *gin.Context) {
	st := h.store.ForProject(projectOf(c))
	guests, err := st.ListProxmoxGuests(c.Request.Context(), strings.TrimSpace(c.Query("connectionId")))
	if err != nil {
		proxmoxInputError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"guests": guests})
}
