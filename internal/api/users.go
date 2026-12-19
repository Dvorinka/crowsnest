package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func ownerSession(c *gin.Context) {
	if _, ok := apiKeyOf(c); ok {
		fail(c, http.StatusForbidden, "forbidden", "Sign in as the owner to manage users.")
		c.Abort()
		return
	}
	if !requireRole(c, "owner") {
		c.Abort()
	}
}

func (h *handlers) listUsers(c *gin.Context) {
	users, err := h.store.ListUsers(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list users.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": users})
}

type userRoleInput struct {
	Role string `json:"role"`
}

func validMemberRole(c *gin.Context, role string) bool {
	if role == "admin" || role == "viewer" {
		return true
	}
	fail(c, http.StatusBadRequest, "invalid_role", "Choose admin or viewer.")
	return false
}

func (h *handlers) createUser(c *gin.Context) {
	var req struct {
		authRequest
		userRoleInput
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the user fields as JSON.")
		return
	}
	if !validMemberRole(c, req.Role) {
		return
	}
	email, hash, ok := validateNewAccount(c, req.authRequest)
	if !ok {
		return
	}
	u, err := h.store.CreateUser(c.Request.Context(), email, strings.TrimSpace(req.Name), hash, req.Role)
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "email_in_use", "That email address already has an account.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the account.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"user": publicUser(u)})
}

func (h *handlers) updateUserRole(c *gin.Context) {
	var req userRoleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a role as JSON.")
		return
	}
	if !validMemberRole(c, req.Role) {
		return
	}
	u, err := h.store.UpdateUserRole(c.Request.Context(), c.Param("id"), req.Role)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That admin or viewer account does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the account.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": publicUser(u)})
}

func (h *handlers) deleteUser(c *gin.Context) {
	err := h.store.DeleteUser(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That admin or viewer account does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not remove the account.")
		return
	}
	c.Status(http.StatusNoContent)
}
