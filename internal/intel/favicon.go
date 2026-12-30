package intel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

var iconLinkPattern = regexp.MustCompile(`(?is)<link\s+[^>]*rel=["'][^"']*(?:icon|shortcut icon)[^"']*["'][^>]*href=["']([^"']+)["'][^>]*>`)

func imageExtension(contentType, path string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch ct {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	case "image/webp":
		return ".webp"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".ico":
		if ext == ".jpeg" {
			return ".jpg"
		}
		return ext
	}
	return ".ico"
}

func fetchImage(ctx context.Context, client *http.Client, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "crowsnest-favicon/0.1")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/svg+xml,image/x-icon,image/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("favicon returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return nil, "", err
	}
	if len(body) < 16 {
		return nil, "", fmt.Errorf("favicon is too small")
	}
	return body, imageExtension(resp.Header.Get("Content-Type"), resp.Request.URL.Path), nil
}

// FetchFavicon discovers a same-site icon from the home page, falling back to
// /favicon.ico, and stores it atomically below dataDir/favicons.
func FetchFavicon(ctx context.Context, client *http.Client, dataDir, host string) (string, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 8*time.Second)
	}
	if dataDir == "" {
		return "", fmt.Errorf("data directory is empty")
	}
	base := &url.URL{Scheme: "https", Host: host}
	candidates := []string{base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()}
	if body, status, err := fetchText(ctx, client, base.String(), 256<<10); err == nil && status >= 200 && status < 400 {
		if match := iconLinkPattern.FindStringSubmatch(body); len(match) == 2 {
			if u, err := base.Parse(strings.TrimSpace(match[1])); err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Hostname(), host) {
				candidates = append([]string{u.String()}, candidates...)
			}
		}
	}
	var last error
	for _, candidate := range candidates {
		body, ext, err := fetchImage(ctx, client, candidate)
		if err != nil {
			last = err
			continue
		}
		dir := filepath.Join(dataDir, "favicons")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		name := host + ext
		path := filepath.Join(dir, name)
		tmp, err := os.CreateTemp(dir, ".favicon-*")
		if err != nil {
			return "", err
		}
		_, writeErr := tmp.Write(body)
		closeErr := tmp.Close()
		if writeErr != nil || closeErr != nil {
			_ = os.Remove(tmp.Name())
			if writeErr != nil {
				last = writeErr
			} else {
				last = closeErr
			}
			continue
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			_ = os.Remove(tmp.Name())
			return "", err
		}
		return path, nil
	}
	return "", last
}

// FaviconFile returns the stored icon for a normalized host, if one exists.
func FaviconFile(dataDir, host string) (string, string, error) {
	for _, ext := range []string{".ico", ".png", ".svg", ".jpg", ".webp"} {
		path := filepath.Join(dataDir, "favicons", host+ext)
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			typeByExt := map[string]string{".ico": "image/x-icon", ".png": "image/png", ".svg": "image/svg+xml", ".jpg": "image/jpeg", ".webp": "image/webp"}
			return path, typeByExt[ext], nil
		}
	}
	return "", "", os.ErrNotExist
}
