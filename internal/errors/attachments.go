package errors

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// ErrAttachmentTooLarge reports a decoded Sentry attachment over the store cap.
var ErrAttachmentTooLarge = errors.New("sentry attachment exceeds size limit")

// attachmentPayload mirrors the JSON shape the Sentry receiver spools for one
// attachment item so the drainer can write the bytes to the blob store.
type attachmentPayload struct {
	Filename       string `json:"filename"`
	ContentType    string `json:"contentType"`
	AttachmentType string `json:"attachmentType"`
	Size           int    `json:"size"`
	Base64         string `json:"base64"`
}

// attachmentSafeSegment validates a path segment derived from a project id or
// hash so blob paths cannot escape the attachments directory.
func attachmentSafeSegment(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// sanitizeAttachmentFilename strips directory components and control runes
// from a client-supplied filename.
func sanitizeAttachmentFilename(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	raw = filepath.Base(strings.TrimSpace(raw))
	if raw == "." || raw == "/" || raw == "" {
		return "attachment"
	}
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) || r == '"' || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		return "attachment"
	}
	if utf8.RuneCountInString(out) > 200 {
		runes := []rune(out)
		out = string(runes[:200])
	}
	return out
}

// SaveAttachmentBlob stores attachment bytes in the configured blob store
// under attachments/<project>/<hash-prefix>/<hash> and returns the content
// hash and relative blob path. Identical bytes share one key.
func SaveAttachmentBlob(ctx context.Context, blobs blobstore.Store, projectID string, data []byte) (string, string, error) {
	if len(data) > store.MaxErrorAttachmentBytes {
		return "", "", ErrAttachmentTooLarge
	}
	if blobs == nil {
		return "", "", errors.New("attachment blob store is not configured")
	}
	if !attachmentSafeSegment(projectID) {
		return "", "", errors.New("attachment project id is invalid")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	rel := path.Join("attachments", projectID, hash[:2], hash)
	if err := blobs.Put(ctx, rel, data); err != nil {
		return "", "", err
	}
	return hash, rel, nil
}

// processAttachment decodes one spooled attachment item, stores its bytes as a
// blob and records metadata linked to the event's issue when known.
func (d *Drainer) processAttachment(ctx context.Context, scoped *store.Store, rec SentryRecord) error {
	var in attachmentPayload
	if err := json.Unmarshal(rec.Payload, &in); err != nil {
		d.log().Warn("error spool attachment skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	if in.Size > store.MaxErrorAttachmentBytes {
		d.log().Warn("error spool attachment skipped", "error", ErrAttachmentTooLarge, "project", rec.ProjectID, "size", in.Size)
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(in.Base64)
	if err != nil {
		d.log().Warn("error spool attachment skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	if len(data) > store.MaxErrorAttachmentBytes {
		d.log().Warn("error spool attachment skipped", "error", ErrAttachmentTooLarge, "project", rec.ProjectID, "size", len(data))
		return nil
	}
	hash, rel, err := SaveAttachmentBlob(ctx, d.blobStore(), rec.ProjectID, data)
	if err != nil {
		return fmt.Errorf("store attachment blob: %w", err)
	}
	_, err = scoped.SaveErrorAttachment(ctx, store.ErrorAttachmentInput{
		EventID:        rec.EventID,
		Filename:       sanitizeAttachmentFilename(in.Filename),
		ContentType:    in.ContentType,
		AttachmentType: in.AttachmentType,
		SizeBytes:      int64(len(data)),
		SHA256:         hash,
		BlobPath:       rel,
	})
	if err != nil {
		return fmt.Errorf("save attachment metadata: %w", err)
	}
	return nil
}
