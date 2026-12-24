package errors

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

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

// SaveAttachmentBlob writes attachment bytes under dataDir/attachments using
// the content hash and returns the relative path. Writes are atomic and
// fsynced; identical bytes share one file.
func SaveAttachmentBlob(dataDir, projectID string, data []byte) (string, string, error) {
	if len(data) > store.MaxErrorAttachmentBytes {
		return "", "", ErrAttachmentTooLarge
	}
	if strings.TrimSpace(dataDir) == "" {
		return "", "", errors.New("attachment data directory is not configured")
	}
	if !attachmentSafeSegment(projectID) {
		return "", "", errors.New("attachment project id is invalid")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	dir := filepath.Join(dataDir, "attachments", projectID, hash[:2])
	dest := filepath.Join(dir, hash)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	if _, err := os.Stat(dest); err == nil {
		return hash, filepath.ToSlash(filepath.Join("attachments", projectID, hash[:2], hash)), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	tmp, err := os.CreateTemp(dir, ".attachment-*")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", "", err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", "", err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		return "", "", err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return "", "", err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return hash, filepath.ToSlash(filepath.Join("attachments", projectID, hash[:2], hash)), nil
}

// ResolveAttachmentPath returns the on-disk path for a stored relative blob
// path, refusing paths that escape the attachments directory.
func ResolveAttachmentPath(dataDir, relPath string) (string, error) {
	if strings.TrimSpace(dataDir) == "" || relPath == "" {
		return "", errors.New("attachment path is invalid")
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Contains(relPath, "..") {
		return "", errors.New("attachment path is invalid")
	}
	base := filepath.Join(dataDir, "attachments")
	full := filepath.Join(dataDir, clean)
	rel, err := filepath.Rel(base, full)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("attachment path is invalid")
	}
	return full, nil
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
	if strings.TrimSpace(d.DataDir) == "" {
		d.log().Warn("error spool attachment skipped", "error", "data directory is not configured", "project", rec.ProjectID)
		return nil
	}
	hash, rel, err := SaveAttachmentBlob(d.DataDir, rec.ProjectID, data)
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
