package errors

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// ArtifactManifest mirrors the manifest.json inside a Sentry artifact bundle
// produced by `sentry-cli sourcemaps upload`.
type ArtifactManifest struct {
	Files   map[string]ArtifactManifestFile `json:"files"`
	DebugID string                          `json:"debug_id"`
	Org     string                          `json:"org"`
	Project string                          `json:"project"`
	Release string                          `json:"release"`
	Dist    string                          `json:"dist,omitempty"`
}

// ArtifactManifestFile is one file entry in a Sentry artifact bundle.
type ArtifactManifestFile struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// ArtifactFileRef maps an uploaded minified script URL to its source map.
type ArtifactFileRef struct {
	DebugID      string `json:"debugId"`
	SourceMap    string `json:"sourceMap"`
	SourceMapURL string `json:"sourceMapUrl"`
}

// ArtifactLookup is written beside a stored artifact bundle so the drainer can
// match event frame filenames to source maps without re-reading every file.
type ArtifactLookup struct {
	Minified map[string]ArtifactFileRef `json:"minified"`
}

const (
	artifactsDirName = "sentry-artifacts"
	maxArtifactFile  = 32 << 20
)

func safePathComponent(s string) bool {
	if s == "" || len(s) > 160 || strings.HasPrefix(s, ".") || strings.ContainsAny(s, `/\`) || strings.Contains(s, "..") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// NormalizeArtifactURL turns a manifest URL such as ~/assets/app.js or
// https://cdn.example/assets/app.js into a safe relative path.
func NormalizeArtifactURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty artifact URL")
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	if strings.Contains(raw, "://") {
		if i := strings.Index(raw, "://"); i >= 0 {
			rest := raw[i+3:]
			if slash := strings.IndexByte(rest, '/'); slash >= 0 {
				raw = rest[slash:]
			} else {
				return "", errors.New("artifact URL has no path")
			}
		}
	}
	raw = strings.TrimPrefix(raw, "~/")
	raw = strings.TrimLeft(raw, "/")
	raw = strings.ReplaceAll(raw, `\`, "/")
	clean := path.Clean(raw)
	if clean == "." || clean == "" || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("unsafe artifact URL")
	}
	return clean, nil
}

func safeArtifactJoin(root, rel string) (string, error) {
	rel = strings.TrimLeft(rel, "/")
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, `\`) {
		return "", errors.New("unsafe artifact path")
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	fullAbs, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if fullAbs != rootAbs && !strings.HasPrefix(fullAbs, rootAbs+string(os.PathSeparator)) {
		return "", errors.New("artifact path escapes bundle")
	}
	return fullAbs, nil
}

func zipFileBytes(zr *zip.Reader, name string) ([]byte, error) {
	f, err := zr.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxArtifactFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxArtifactFile {
		return nil, errors.New("artifact file exceeds size limit")
	}
	return data, nil
}

func resolveSourceMapURL(minified, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "~/") || strings.HasPrefix(ref, "/") || strings.Contains(ref, "://") {
		norm, err := NormalizeArtifactURL(ref)
		if err == nil {
			return norm
		}
		return ""
	}
	norm, err := NormalizeArtifactURL(path.Join(path.Dir(minified), ref))
	if err != nil {
		return ""
	}
	return norm
}

// SaveArtifactBundle unpacks a Sentry artifact bundle (the decompressed ZIP
// uploaded by sentry-cli) into dataDir keyed by project and debug ID and
// returns the metadata row to persist in release_artifacts.
func SaveArtifactBundle(dataDir, projectID, projectSlug, release, checksum string, zipData []byte) (store.ReleaseArtifact, error) {
	if strings.TrimSpace(dataDir) == "" || !safePathComponent(projectID) {
		return store.ReleaseArtifact{}, errors.New("invalid artifact storage parameters")
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return store.ReleaseArtifact{}, fmt.Errorf("open artifact zip: %w", err)
	}
	manifestRaw, err := zipFileBytes(zr, "manifest.json")
	if err != nil {
		return store.ReleaseArtifact{}, fmt.Errorf("read artifact manifest: %w", err)
	}
	var manifest ArtifactManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return store.ReleaseArtifact{}, fmt.Errorf("decode artifact manifest: %w", err)
	}
	manifest.DebugID = strings.ToLower(strings.TrimSpace(manifest.DebugID))
	if !safePathComponent(manifest.DebugID) {
		return store.ReleaseArtifact{}, errors.New("artifact manifest has an invalid debug id")
	}
	if release == "" {
		release = strings.TrimSpace(manifest.Release)
	}
	root := filepath.Join(dataDir, artifactsDirName)
	projectRoot := filepath.Join(root, projectID)
	if err := os.MkdirAll(projectRoot, 0o750); err != nil {
		return store.ReleaseArtifact{}, err
	}
	tmp, err := os.MkdirTemp(projectRoot, ".bundle-*")
	if err != nil {
		return store.ReleaseArtifact{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := os.MkdirAll(filepath.Join(tmp, "files"), 0o750); err != nil {
		return store.ReleaseArtifact{}, err
	}
	lookup := ArtifactLookup{Minified: map[string]ArtifactFileRef{}}
	urlByFile := map[string]string{}
	for manifestPath, entry := range manifest.Files {
		data, err := zipFileBytes(zr, manifestPath)
		if err != nil {
			continue
		}
		normURL, err := NormalizeArtifactURL(entry.URL)
		if err != nil {
			continue
		}
		dest, err := safeArtifactJoin(filepath.Join(tmp, "files"), normURL)
		if err != nil {
			return store.ReleaseArtifact{}, err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return store.ReleaseArtifact{}, err
		}
		if err := os.WriteFile(dest, data, 0o640); err != nil {
			return store.ReleaseArtifact{}, err
		}
		urlByFile[manifestPath] = normURL
	}
	// Build minified script -> source map lookup from manifest entries.
	for manifestPath, entry := range manifest.Files {
		if entry.Type != "minified_source" {
			continue
		}
		minURL := urlByFile[manifestPath]
		if minURL == "" {
			continue
		}
		smURL := ""
		if ref := entry.Headers["sourcemap"]; ref != "" {
			smURL = resolveSourceMapURL(minURL, ref)
		}
		if smURL == "" {
			candidate := minURL + ".map"
			for _, other := range manifest.Files {
				if norm, err := NormalizeArtifactURL(other.URL); err == nil && norm == candidate {
					smURL = candidate
					break
				}
			}
		}
		if smURL == "" {
			continue
		}
		smPath := filepath.Join(tmp, "files", filepath.FromSlash(smURL))
		if _, err := os.Stat(smPath); err != nil {
			continue
		}
		lookup.Minified[minURL] = ArtifactFileRef{DebugID: manifest.DebugID, SourceMap: smURL, SourceMapURL: manifestPath}
	}
	lookupRaw, err := json.Marshal(lookup)
	if err != nil {
		return store.ReleaseArtifact{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "lookup.json"), lookupRaw, 0o640); err != nil {
		return store.ReleaseArtifact{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), manifestRaw, 0o640); err != nil {
		return store.ReleaseArtifact{}, err
	}
	target := filepath.Join(projectRoot, manifest.DebugID)
	_ = os.RemoveAll(target)
	if err := os.Rename(tmp, target); err != nil {
		return store.ReleaseArtifact{}, err
	}
	ok = true
	relPath := path.Join(artifactsDirName, projectID, manifest.DebugID)
	return store.ReleaseArtifact{
		Release: release, DebugID: manifest.DebugID, Kind: "artifact_bundle",
		Path: relPath, SizeBytes: int64(len(zipData)),
	}, nil
}

// LoadArtifactLookup reads lookup.json for one stored bundle.
func LoadArtifactLookup(dataDir, artifactRelPath string) (ArtifactLookup, error) {
	var out ArtifactLookup
	root, err := safeArtifactJoin(dataDir, artifactRelPath)
	if err != nil {
		return out, err
	}
	raw, err := os.ReadFile(filepath.Join(root, "lookup.json"))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Minified == nil {
		out.Minified = map[string]ArtifactFileRef{}
	}
	return out, nil
}

// ReadArtifactFile reads one file inside a stored bundle.
func ReadArtifactFile(dataDir, artifactRelPath, rel string) ([]byte, error) {
	root, err := safeArtifactJoin(dataDir, artifactRelPath)
	if err != nil {
		return nil, err
	}
	full, err := safeArtifactJoin(root, rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}
