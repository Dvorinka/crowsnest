package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func probeEngine(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.Use(requestID(), securityHeaders(), gzipMiddleware(), accessLog(log), recovery(log))
	r.Use(etagMiddleware())
	return r
}

func TestETagPanicRecoveryWrites500NotStale200(t *testing.T) {
	// Use the real New router so the production recovery middleware catches the
	// panic after etagMiddleware restores the original writer.
	ts := newTestServer(t)
	r := ts.engine.(*gin.Engine)
	r.Use(etagMiddleware())
	r.GET("/probe-panic", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"partial": true})
		panic("etag probe panic")
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe-panic", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("panic response status = %d, want 500; body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("panic body not JSON: %q", w.Body.String())
	}
	if errorCodeOf(body) != "internal_error" {
		t.Fatalf("panic error code = %q body=%s", errorCodeOf(body), w.Body.String())
	}
	if w.Header().Get("ETag") != "" {
		t.Fatalf("panic response set ETag")
	}
}

func TestETagSkipsNoStoreAndPreservesCacheControl(t *testing.T) {
	r := probeEngine(t)
	r.GET("/no-store", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"secret": "value"})
	})
	r.GET("/public", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=300")
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/no-store", nil)
		if i == 1 {
			req.Header.Set("If-None-Match", `"anything"`)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("no-store request %d: status=%d body=%q", i, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
			t.Fatalf("no-store headers = %v", w.Header())
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/public", nil))
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=300" || w.Header().Get("ETag") == "" {
		t.Fatalf("public headers = %v status=%d", w.Header(), w.Code)
	}
}

func TestETagPassesThroughHeadSSEStreamingUpgradeDownloadsAndExports(t *testing.T) {
	r := probeEngine(t)
	r.HEAD("/head", func(c *gin.Context) {
		c.Header("Content-Type", "application/json")
		c.Status(http.StatusOK)
	})
	r.GET("/sse", func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		_, _ = c.Writer.WriteString("data: one\n\n")
		c.Writer.Flush()
		_, _ = c.Writer.WriteString("data: two\n\n")
		c.Writer.Flush()
	})
	r.GET("/stream", func(c *gin.Context) {
		c.Header("Content-Type", "application/json")
		_, _ = c.Writer.WriteString(`{"part":`)
		c.Writer.Flush()
		_, _ = c.Writer.WriteString(`1}`)
	})
	r.GET("/download", func(c *gin.Context) {
		c.Header("Content-Disposition", `attachment; filename="a.json"`)
		c.JSON(http.StatusOK, gin.H{"download": true})
	})
	r.GET("/export", func(c *gin.Context) {
		c.Header("Content-Disposition", "attachment; filename=crowsnest-export.json")
		c.Header("Content-Type", "application/json")
		c.JSON(http.StatusOK, gin.H{"exported": true})
	})
	r.GET("/upgrade", func(c *gin.Context) {
		c.Header("Content-Type", "application/json")
		c.JSON(http.StatusOK, gin.H{"upgrade": c.GetHeader("Upgrade")})
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/head", nil))
	if w.Code != http.StatusOK || w.Header().Get("ETag") != "" || w.Body.Len() != 0 {
		t.Fatalf("HEAD = %d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}

	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sse", nil)
	req.Header.Set("Accept", "text/event-stream")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != "data: one\n\ndata: two\n\n" || w.Header().Get("ETag") != "" {
		t.Fatalf("SSE = %d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if w.Code != http.StatusOK || w.Body.String() != `{"part":1}` || w.Header().Get("ETag") != "" {
		t.Fatalf("stream = %d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}

	for _, path := range []string{"/download", "/export"} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || w.Body.Len() == 0 || w.Header().Get("ETag") != "" {
			t.Fatalf("%s = %d headers=%v body=%q", path, w.Code, w.Header(), w.Body.String())
		}
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/upgrade", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"upgrade":"websocket"`) || w.Header().Get("ETag") != "" {
		t.Fatalf("upgrade = %d headers=%v body=%q", w.Code, w.Header(), w.Body.String())
	}
	// Sanity: normal JSON GET through the same engine still gets an ETag.
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/upgrade?normal=1", nil))
	if w.Code != http.StatusOK || w.Header().Get("ETag") == "" {
		t.Fatalf("normal GET = %d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	_ = time.Second
}
