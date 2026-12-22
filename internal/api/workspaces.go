package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func workspaceJSON(w store.Workspace) gin.H {
	return gin.H{"id": w.ID, "name": w.Name, "slug": w.Slug, "role": w.Role}
}

// listWorkspaces is the explicit project-selection endpoint: the workspace switcher
// sends X-Crowsnest-Project (or ?project=) here and that choice is persisted. A
// data read that names a project resolves it without saving, so fan-out reads
// leave the user's last selection intact.
func (h *handlers) listWorkspaces(c *gin.Context) {
	requested := strings.TrimSpace(c.GetHeader("X-Crowsnest-Project"))
	if requested == "" {
		requested = strings.TrimSpace(c.Query("project"))
	}
	workspaces, err := h.store.ListWorkspaces(c.Request.Context(), userOf(c).ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list workspaces.")
		return
	}
	if requested != "" {
		if err := h.store.SetLastProject(c.Request.Context(), userOf(c).ID, projectOf(c)); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(c, http.StatusNotFound, "not_found", "That project does not exist or you do not have access.")
			} else {
				h.log.ErrorContext(c.Request.Context(), "save last project", "error", err)
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the project selection.")
			}
			return
		}
	}
	out := []gin.H{}
	for _, w := range workspaces {
		out = append(out, workspaceJSON(w))
	}
	c.JSON(http.StatusOK, gin.H{
		"workspaces":         out,
		"currentWorkspaceId": workspaceOf(c),
		"currentProjectId":   projectOf(c),
	})
}

func (h *handlers) getWorkspace(c *gin.Context) {
	id := c.Param("workspaceId")
	w, err := h.store.WorkspaceForUser(c.Request.Context(), userOf(c).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That workspace does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the workspace.")
		return
	}
	c.JSON(http.StatusOK, workspaceJSON(w))
}
