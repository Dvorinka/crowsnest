package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func projectJSON(p store.Project) gin.H {
	return gin.H{"id": p.ID, "workspaceId": p.WorkspaceID, "name": p.Name, "slug": p.Slug, "createdAt": p.CreatedAt}
}

func (h *handlers) listProjects(c *gin.Context) {
	workspaceID := c.Param("workspaceId")
	projects, err := h.store.ListProjects(c.Request.Context(), userOf(c).ID, workspaceID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list projects.")
		return
	}
	out := []gin.H{}
	for _, p := range projects {
		out = append(out, projectJSON(p))
	}
	c.JSON(http.StatusOK, gin.H{"projects": out})
}

type projectInput struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (h *handlers) createProject(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	workspaceID := c.Param("workspaceId")
	var req projectInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a project name.")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a project name up to 120 characters.")
		return
	}
	if workspaceID == "" {
		fail(c, http.StatusBadRequest, "invalid_workspace", "Choose a workspace.")
		return
	}
	slug := strings.TrimSpace(req.Slug)
	p, err := h.store.CreateProject(c.Request.Context(), userOf(c).ID, workspaceID, name, slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That workspace does not exist or you are not a member.")
		return
	}
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "conflict", "A project with that slug already exists in this workspace.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the project.")
		return
	}
	c.JSON(http.StatusCreated, projectJSON(p))
}

func (h *handlers) getProject(c *gin.Context) {
	id := c.Param("id")
	p, err := h.store.ProjectForUser(c.Request.Context(), userOf(c).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist or you do not have access.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the project.")
		return
	}
	c.JSON(http.StatusOK, projectJSON(p))
}

type projectPatch struct {
	Name *string `json:"name"`
	Slug *string `json:"slug"`
}

func (h *handlers) updateProject(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	id := c.Param("id")
	var req projectPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the fields to change.")
		return
	}
	name := ""
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			fail(c, http.StatusBadRequest, "invalid_name", "Enter a project name up to 120 characters.")
			return
		}
	}
	slug := ""
	if req.Slug != nil {
		slug = strings.TrimSpace(*req.Slug)
	}
	if _, err := h.store.ProjectForUser(c.Request.Context(), userOf(c).ID, id); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist or you do not have access.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the project.")
		return
	}
	p, err := h.store.UpdateProject(c.Request.Context(), id, name, slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the project.")
		return
	}
	c.JSON(http.StatusOK, projectJSON(p))
}

func (h *handlers) deleteProject(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	id := c.Param("id")
	if _, err := h.store.ProjectForUser(c.Request.Context(), userOf(c).ID, id); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist or you do not have access.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the project.")
		return
	}
	if err := h.store.DeleteProject(c.Request.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That project does not exist.")
		} else {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the project.")
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
