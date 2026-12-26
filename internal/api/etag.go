package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const maxETagBodyBytes = 2 << 20

type etagWriter struct {
	gin.ResponseWriter
	buf         bytes.Buffer
	status      int
	wroteHeader bool
	passthrough bool
}

func (w *etagWriter) WriteHeader(code int) {
	if w.passthrough {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
}

func (w *etagWriter) WriteHeaderNow() {
	if w.passthrough {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *etagWriter) Write(p []byte) (int, error) {
	if w.passthrough {
		return w.ResponseWriter.Write(p)
	}
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	if w.buf.Len()+len(p) > maxETagBodyBytes {
		w.passthrough = true
		if w.status != 0 {
			w.ResponseWriter.WriteHeader(w.status)
		}
		if w.buf.Len() > 0 {
			if _, err := w.ResponseWriter.Write(w.buf.Bytes()); err != nil {
				return 0, err
			}
			w.buf.Reset()
		}
		return w.ResponseWriter.Write(p)
	}
	return w.buf.Write(p)
}

func (w *etagWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *etagWriter) Flush() {
	if !w.passthrough {
		w.passthrough = true
		if w.wroteHeader && w.status != 0 {
			w.ResponseWriter.WriteHeader(w.status)
		}
		if w.buf.Len() > 0 {
			_, _ = w.ResponseWriter.Write(w.buf.Bytes())
			w.buf.Reset()
		}
	}
	w.ResponseWriter.Flush()
}

func (w *etagWriter) Status() int {
	if w.passthrough {
		return w.ResponseWriter.Status()
	}
	if w.wroteHeader {
		return w.status
	}
	return http.StatusOK
}

func (w *etagWriter) Size() int {
	if w.passthrough {
		return w.ResponseWriter.Size()
	}
	return w.buf.Len()
}

func (w *etagWriter) Written() bool {
	if w.passthrough {
		return w.ResponseWriter.Written()
	}
	return w.wroteHeader || w.buf.Len() > 0
}

func addVary(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

func etagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

// etagMiddleware adds a body-hash ETag to authenticated JSON GET responses so
// repeat reads can return 304 with no body. Responses stay private and vary by
// credentials and project selection. HEAD, streaming/SSE, WebSocket upgrades,
// Range requests, downloads and no-store responses bypass or skip ETag.
func etagMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet ||
			c.GetHeader("Upgrade") != "" ||
			c.GetHeader("Range") != "" ||
			strings.Contains(strings.ToLower(c.GetHeader("Accept")), "text/event-stream") {
			c.Next()
			return
		}
		orig := c.Writer
		ew := &etagWriter{ResponseWriter: orig}
		c.Writer = ew
		completed := false
		defer func() {
			c.Writer = orig
			if !completed {
				// A handler panicked: drop buffered partial JSON and leave the
				// restored real writer for recovery to write its 500.
				ew.buf.Reset()
			}
		}()
		c.Next()
		completed = true
		if ew.passthrough || !ew.wroteHeader {
			return
		}
		body := ew.buf.Bytes()
		ct := strings.ToLower(orig.Header().Get("Content-Type"))
		cc := orig.Header().Get("Cache-Control")
		lowerCC := strings.ToLower(cc)
		noStore := strings.Contains(lowerCC, "no-store")
		attachment := strings.HasPrefix(strings.ToLower(orig.Header().Get("Content-Disposition")), "attachment")
		eligible := ew.status == http.StatusOK && len(body) > 0 && strings.HasPrefix(ct, "application/json") && !noStore && !attachment
		if eligible {
			sum := sha256.Sum256(body)
			etag := `"` + hex.EncodeToString(sum[:16]) + `"`
			orig.Header().Set("ETag", etag)
			if cc == "" {
				orig.Header().Set("Cache-Control", "private, no-cache")
			}
			for _, vary := range []string{"Authorization", "Cookie", "X-Crowsnest-Project", "Accept-Encoding"} {
				addVary(orig.Header(), vary)
			}
			if etagMatches(c.GetHeader("If-None-Match"), etag) {
				orig.Header().Del("Content-Length")
				orig.WriteHeader(http.StatusNotModified)
				return
			}
		}
		orig.WriteHeader(ew.status)
		if len(body) > 0 {
			_, _ = orig.Write(body)
		}
	}
}
