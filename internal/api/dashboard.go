package api

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

// dashboardHandler is the NoRoute handler: assets come from the embedded
// dashboard, extensionless GET paths fall back to the SPA shell, and unknown
// API paths keep the JSON error shape.
func dashboardHandler(files fs.FS) gin.HandlerFunc {
	return func(c *gin.Context) {
		notFound := func() { fail(c, http.StatusNotFound, "not_found", "There is no such route.") }
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			notFound()
			return
		}
		urlPath := c.Request.URL.Path
		if reservedPath(urlPath) {
			notFound()
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
		if name != "." && fs.ValidPath(name) {
			if f, err := files.Open(name); err == nil {
				if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
					serveDashboardFile(c, f, info, name)
					return
				}
				_ = f.Close()
			}
		}
		if name == "favicon.ico" {
			// Browsers ask for this by default; answer with the app mark
			// instead of a JSON 404 in the console.
			if f, err := files.Open("favicon.svg"); err == nil {
				if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
					serveDashboardFile(c, f, info, "favicon.svg")
					return
				}
			}
			c.Status(http.StatusNoContent)
			return
		}
		if path.Ext(name) != "" {
			// Page routes can contain dots (domains/example.com), so a dot in
			// the path is not proof of a missing asset. Browser navigations
			// ask for HTML; asset requests do not. Missing assets still 404.
			wantsHTML := strings.Contains(c.GetHeader("Accept"), "text/html")
			if !wantsHTML || strings.HasPrefix(urlPath, "/assets/") {
				notFound()
				return
			}
		}
		serveIndex(c, files)
	}
}

func reservedPath(p string) bool {
	switch p {
	case "/api", "/healthz", "/readyz", "/openapi.yaml":
		return true
	}
	return strings.HasPrefix(p, "/api/")
}

func serveDashboardFile(c *gin.Context, f fs.File, info fs.FileInfo, name string) {
	defer func() { _ = f.Close() }()
	c.Header("X-Content-Type-Options", "nosniff")
	switch {
	case name == "index.html":
		c.Header("Cache-Control", "no-cache")
	case strings.HasPrefix(name, "assets/"):
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	default:
		c.Header("Cache-Control", "public, max-age=3600")
	}
	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(c.Writer, c.Request, path.Base(name), info.ModTime(), rs)
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		fail(c, http.StatusInternalServerError, "internal_error", "Something went wrong on our side. Quote the request id if you report it.")
		return
	}
	http.ServeContent(c.Writer, c.Request, path.Base(name), info.ModTime(), bytes.NewReader(data))
}

func serveIndex(c *gin.Context, files fs.FS) {
	f, err := files.Open("index.html")
	if err != nil {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>crowsnest</title></head>
<body><h1>crowsnest</h1>
<p>This binary was built without dashboard assets. Run <code>cd web &amp;&amp; pnpm install &amp;&amp; pnpm build</code> and rebuild, or use the Docker image. The API lives under <code>/api/v1/</code>.</p>
</body></html>
`))
		return
	}
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
		serveDashboardFile(c, f, info, "index.html")
		return
	}
	_ = f.Close()
	fail(c, http.StatusNotFound, "not_found", "There is no such route.")
}
