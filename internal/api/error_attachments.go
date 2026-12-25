package api

import (
	"errors"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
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
	data, err := h.blobStore().Get(ctx, att.BlobPath)
	if errors.Is(err, blobstore.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Attachment blob not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the attachment blob.")
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": att.Filename})
	if disposition == "" {
		disposition = "attachment"
	}
	c.Header("Content-Disposition", disposition)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/octet-stream", data)
}
