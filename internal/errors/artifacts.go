package errors

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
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

func cleanBlobRel(rel string) (string, error) {
	rel = strings.TrimLeft(strings.TrimSpace(rel), "/")
	if rel == "" || strings.ContainsRune(rel, 0) || strings.Contains(rel, `\`) {
		return "", errors.New("unsafe artifact path")
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", errors.New("unsafe artifact path")
	}
	return clean, nil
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
// uploaded by sentry-cli), writes its manifest, lookup index and files to the
// configured blob store under sentry-artifacts/<project>/<debug-id>, and
// returns the metadata row to persist in release_artifacts.
func SaveArtifactBundle(ctx context.Context, blobs blobstore.Store, projectID, projectSlug, release, checksum string, zipData []byte) (store.ReleaseArtifact, error) {
	if blobs == nil || !safePathComponent(projectID) {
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
	prefix := path.Join(artifactsDirName, projectID, manifest.DebugID)
	extracted := map[string][]byte{}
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
		extracted[normURL] = data
		urlByFile[manifestPath] = normURL
	}
	lookup := ArtifactLookup{Minified: map[string]ArtifactFileRef{}}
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
		if _, ok := extracted[smURL]; !ok {
			continue
		}
		lookup.Minified[minURL] = ArtifactFileRef{DebugID: manifest.DebugID, SourceMap: smURL, SourceMapURL: manifestPath}
	}
	lookupRaw, err := json.Marshal(lookup)
	if err != nil {
		return store.ReleaseArtifact{}, err
	}
	gen, err := newArtifactGeneration()
	if err != nil {
		return store.ReleaseArtifact{}, err
	}
	genPrefix := prefix + "/generations/" + gen
	cleanup := func() {
		_ = blobs.DeletePrefix(ctx, genPrefix+"/")
	}
	for rel, data := range extracted {
		if err := blobs.Put(ctx, genPrefix+"/files/"+rel, data); err != nil {
			cleanup()
			return store.ReleaseArtifact{}, err
		}
	}
	if err := blobs.Put(ctx, genPrefix+"/manifest.json", manifestRaw); err != nil {
		cleanup()
		return store.ReleaseArtifact{}, err
	}
	if err := blobs.Put(ctx, genPrefix+"/lookup.json", lookupRaw); err != nil {
		cleanup()
		return store.ReleaseArtifact{}, err
	}
	// Publish the new generation only after every file and the lookup are
	// durably present. A failure before this point leaves the previous pointer
	// and generation completely intact.
	if err := blobs.Put(ctx, prefix+"/current", []byte(gen)); err != nil {
		cleanup()
		return store.ReleaseArtifact{}, err
	}
	if gens, err := blobs.List(ctx, prefix+"/generations/"); err == nil {
		keep := genPrefix + "/"
		for _, key := range gens {
			if !strings.HasPrefix(key, keep) {
				if idx := strings.Index(key, "/generations/"); idx >= 0 {
					oldPrefix := key[:idx+len("/generations/")]
					rest := key[len(oldPrefix):]
					if slash := strings.Index(rest, "/"); slash > 0 {
						_ = blobs.DeletePrefix(ctx, oldPrefix+rest[:slash]+"/")
					}
				}
			}
		}
	}
	return store.ReleaseArtifact{
		Release: release, DebugID: manifest.DebugID, Kind: "artifact_bundle",
		Path: prefix, SizeBytes: int64(len(zipData)),
	}, nil
}

func newArtifactGeneration() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// loadArtifactLookupBase reads the current generation's lookup.json and
// returns its prefix so file reads stay on the same generation.
func loadArtifactLookupBase(ctx context.Context, blobs blobstore.Store, artifactRelPath string) (ArtifactLookup, string, error) {
	var out ArtifactLookup
	prefix, err := cleanBlobRel(artifactRelPath)
	if err != nil {
		return out, "", err
	}
	base := prefix
	if rawGen, err := blobs.Get(ctx, prefix+"/current"); err == nil {
		gen := strings.TrimSpace(string(rawGen))
		if !safePathComponent(gen) {
			return out, "", errors.New("invalid artifact generation pointer")
		}
		base = prefix + "/generations/" + gen
	} else if !errors.Is(err, blobstore.ErrNotFound) {
		return out, "", err
	}
	raw, err := blobs.Get(ctx, base+"/lookup.json")
	if err != nil {
		return out, "", err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, "", err
	}
	if out.Minified == nil {
		out.Minified = map[string]ArtifactFileRef{}
	}
	return out, base, nil
}

// LoadArtifactLookup reads lookup.json for one stored bundle.
func LoadArtifactLookup(ctx context.Context, blobs blobstore.Store, artifactRelPath string) (ArtifactLookup, error) {
	out, _, err := loadArtifactLookupBase(ctx, blobs, artifactRelPath)
	return out, err
}

func readArtifactFileFromBase(ctx context.Context, blobs blobstore.Store, base, rel string) ([]byte, error) {
	cleanRel, err := cleanBlobRel(rel)
	if err != nil {
		return nil, err
	}
	return blobs.Get(ctx, base+"/"+cleanRel)
}

// ReadArtifactFile reads one file inside a stored bundle.
func ReadArtifactFile(ctx context.Context, blobs blobstore.Store, artifactRelPath, rel string) ([]byte, error) {
	_, base, err := loadArtifactLookupBase(ctx, blobs, artifactRelPath)
	if err != nil {
		return nil, err
	}
	return readArtifactFileFromBase(ctx, blobs, base, rel)
}
