package api

import (
	"errors"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listIssueAttachments(c *gin.Context) {
	ctx := c.Request.Context()
	if _, err := h.store.GetIssue(ctx, c.Param("id")); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Issue not found.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the issue.")
		return
	}
	attachments, err := h.store.ListErrorAttachments(ctx, c.Param("id"))
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list issue attachments.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"attachments": attachments})
}

func (h *handlers) downloadErrorAttachment(c *gin.Context) {
	ctx := c.Request.Context()
	att, err := h.store.GetErrorAttachment(ctx, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Attachment not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the attachment.")
		return
	}
	abs, err := apperrors.ResolveAttachmentPath(h.dataDir, att.BlobPath)
	if err != nil {
		fail(c, http.StatusNotFound, "not_found", "Attachment blob not found.")
		return
	}
	info, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) {
		fail(c, http.StatusNotFound, "not_found", "Attachment blob not found.")
		return
	}
	if err != nil || !info.Mode().IsRegular() {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the attachment blob.")
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("X-Content-Type-Options", "nosniff")
	c.FileAttachment(abs, att.Filename)
}
