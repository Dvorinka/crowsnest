package api

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/gzipx"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	sentryChunkMaxCompressed   = 64 << 20
	sentryChunkMaxDecompressed = 128 << 20
	sentryAssembleMaxBody      = 1 << 20
)

func isHexChecksum(s string) bool {
	if len(s) != 40 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (h *handlers) sentryCLIKey(c *gin.Context) (store.APIKey, bool) {
	key, ok := apiKeyOf(c)
	if !ok {
		c.Header("WWW-Authenticate", `Bearer realm="crowsnest"`)
		fail(c, http.StatusUnauthorized, "unauthorized", "Send a scoped API key as Authorization: Bearer cn_....")
		return store.APIKey{}, false
	}
	if !scopeAllowed(key.Scopes, "monitors:write") {
		fail(c, http.StatusForbidden, "missing_scope", "This API key lacks the monitors:write scope needed for source map uploads.")
		return store.APIKey{}, false
	}
	return key, true
}

func (h *handlers) sentryChunkDir() string {
	return filepath.Join(h.dataDir, "sentry-chunks")
}

func (h *handlers) sentryChunkUploadInfo(c *gin.Context) {
	if _, ok := h.sentryCLIKey(c); !ok {
		return
	}
	base := strings.TrimRight(h.publicURL, "/")
	if base == "" {
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		base = scheme + "://" + c.Request.Host
	}
	c.JSON(http.StatusOK, gin.H{
		"url":              base + "/api/0/chunk-upload/",
		"chunkSize":        8 << 20,
		"chunksPerRequest": 64,
		"maxFileSize":      sentryChunkMaxCompressed,
		"maxRequestSize":   sentryChunkMaxCompressed,
		"concurrency":      1,
		"hashAlgorithm":    "sha1",
		"compression":      []string{"gzip"},
		"accept":           []string{"debug_files", "release_files", "artifact_bundles"},
	})
}

func readChunkPayload(fh *multipart.FileHeader, gzipped bool) ([]byte, error) {
	f, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, sentryChunkMaxCompressed+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > sentryChunkMaxCompressed {
		return nil, errSentryTooLarge
	}
	if gzipped || (len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b) {
		zr, err := gzipx.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		defer func() { _ = zr.Close() }()
		out, err := zr.ReadAll(sentryChunkMaxDecompressed)
		if err != nil {
			if errors.Is(err, gzipx.ErrTooLarge) {
				return nil, errSentryTooLarge
			}
			return nil, err
		}
		return out, nil
	}
	return raw, nil
}

func (h *handlers) sentryChunkUpload(c *gin.Context) {
	if _, ok := h.sentryCLIKey(c); !ok {
		return
	}
	if strings.TrimSpace(h.dataDir) == "" {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Server data directory is not configured for source map uploads.")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, sentryChunkMaxCompressed+1<<20)
	if err := c.Request.ParseMultipartForm(sentryChunkMaxCompressed + 1<<20); err != nil {
		fail(c, http.StatusBadRequest, "invalid_chunk", "Send source map chunks as multipart form data.")
		return
	}
	if c.Request.MultipartForm == nil || len(c.Request.MultipartForm.File) == 0 {
		fail(c, http.StatusBadRequest, "invalid_chunk", "No source map chunk was uploaded.")
		return
	}
	dir := h.sentryChunkDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the source map chunk.")
		return
	}
	stored := 0
	for field, files := range c.Request.MultipartForm.File {
		gzipped := strings.HasSuffix(field, "_gzip")
		for _, fh := range files {
			data, err := readChunkPayload(fh, gzipped)
			if err != nil {
				if errors.Is(err, errSentryTooLarge) {
					fail(c, http.StatusRequestEntityTooLarge, "too_large", "The source map chunk exceeds the upload limit.")
				} else {
					fail(c, http.StatusBadRequest, "invalid_chunk", "The source map chunk could not be decompressed.")
				}
				return
			}
			sum := sha1.Sum(data)
			checksum := hex.EncodeToString(sum[:])
			if fh.Filename != "" && isHexChecksum(strings.ToLower(fh.Filename)) && !strings.EqualFold(fh.Filename, checksum) {
				fail(c, http.StatusBadRequest, "invalid_checksum", "The chunk checksum does not match the uploaded content.")
				return
			}
			tmp, err := os.CreateTemp(dir, ".chunk-*")
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the source map chunk.")
				return
			}
			if _, err := tmp.Write(data); err != nil {
				_ = tmp.Close()
				_ = os.Remove(tmp.Name())
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the source map chunk.")
				return
			}
			if err := tmp.Close(); err != nil {
				_ = os.Remove(tmp.Name())
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the source map chunk.")
				return
			}
			if err := os.Rename(tmp.Name(), filepath.Join(dir, checksum)); err != nil {
				_ = os.Remove(tmp.Name())
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the source map chunk.")
				return
			}
			stored++
		}
	}
	if stored == 0 {
		fail(c, http.StatusBadRequest, "invalid_chunk", "No source map chunk was uploaded.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"state": "ok"})
}

type sentryAssembleRequest struct {
	Checksum string   `json:"checksum"`
	Chunks   []string `json:"chunks"`
	Projects []string `json:"projects"`
	Version  string   `json:"version"`
	Dist     string   `json:"dist"`
	Note     string   `json:"note"`
}

func (h *handlers) sentryAssembleArtifactBundle(c *gin.Context) {
	key, ok := h.sentryCLIKey(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, sentryAssembleMaxBody)
	var req sentryAssembleRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send checksum, chunks, projects and version.")
		return
	}
	req.Checksum = strings.ToLower(strings.TrimSpace(req.Checksum))
	if !isHexChecksum(req.Checksum) || len(req.Chunks) == 0 {
		fail(c, http.StatusBadRequest, "invalid_request", "Send a SHA-1 checksum and at least one chunk.")
		return
	}
	chunkDir := h.sentryChunkDir()
	missing := []string{}
	for _, chunk := range req.Chunks {
		chunk = strings.ToLower(strings.TrimSpace(chunk))
		if !isHexChecksum(chunk) {
			fail(c, http.StatusBadRequest, "invalid_chunk", "A chunk checksum is invalid.")
			return
		}
		if _, err := os.Stat(filepath.Join(chunkDir, chunk)); err != nil {
			missing = append(missing, chunk)
		}
	}
	if len(missing) > 0 {
		c.JSON(http.StatusOK, gin.H{"state": "not_found", "missingChunks": missing})
		return
	}
	if strings.TrimSpace(h.dataDir) == "" {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Server data directory is not configured for source map uploads.")
		return
	}
	project, err := h.store.ResolveArtifactProject(c.Request.Context(), key, req.Projects)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist for this API key.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_project", "Choose one project in this API key's workspace.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve the source map project.")
		return
	}
	var zipData []byte
	for _, chunk := range req.Chunks {
		data, err := os.ReadFile(filepath.Join(chunkDir, strings.ToLower(strings.TrimSpace(chunk))))
		if err != nil {
			fail(c, http.StatusInternalServerError, "unavailable", "Could not read the uploaded source map chunk.")
			return
		}
		if len(zipData)+len(data) > sentryChunkMaxDecompressed {
			fail(c, http.StatusRequestEntityTooLarge, "too_large", "The source map bundle exceeds the upload limit.")
			return
		}
		zipData = append(zipData, data...)
	}
	sum := sha1.Sum(zipData)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), req.Checksum) {
		fail(c, http.StatusBadRequest, "invalid_checksum", "The artifact bundle checksum does not match its chunks.")
		return
	}
	version := strings.TrimSpace(req.Version)
	artifact, err := apperrors.SaveArtifactBundle(h.dataDir, project.ID, project.Slug, version, req.Checksum, zipData)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_bundle", "The artifact bundle could not be unpacked.")
		return
	}
	scoped := h.store.ForProject(project.ID).ForWorkspace(project.WorkspaceID)
	writeCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), project.WorkspaceID), project.ID)
	if artifact.Release != "" {
		if _, _, err := scoped.EnsureRelease(writeCtx, artifact.Release); err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the release for this artifact bundle.")
			return
		}
	}
	if _, err := scoped.UpsertReleaseArtifact(writeCtx, artifact); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the source map bundle.")
		return
	}
	if _, err := apperrors.ResymbolicateProjectEvents(writeCtx, scoped, h.dataDir, 500); err != nil {
		h.log.Warn("resymbolicate stored error events failed", "project", project.ID, "debug_id", artifact.DebugID, "error", err)
	}
	c.JSON(http.StatusOK, gin.H{"state": "created", "missingChunks": []string{}})
}
