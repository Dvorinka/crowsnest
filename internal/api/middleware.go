package api

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	ctxRequestID     = "crowsnest.request_id"
	ctxUser          = "crowsnest.user"
	ctxAPIKey        = "crowsnest.api_key"
	ctxSession       = "crowsnest.session"
	ctxWorkspace     = "crowsnest.workspace"
	ctxProject       = "crowsnest.project"
	ctxWorkspaceRole = "crowsnest.workspace_role"
)

// fail writes the stable error shape from api/openapi.yaml.
func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{
		"code":       code,
		"message":    message,
		"request_id": c.GetString(ctxRequestID),
	}})
}

func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetHeader("X-Request-Id")
		if rid == "" || len(rid) > 64 || strings.ContainsAny(rid, "\r\n") {
			rid = id.New("req")
		}
		c.Set(ctxRequestID, rid)
		c.Header("X-Request-Id", rid)
		c.Next()
	}
}

func accessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		level := slog.LevelInfo
		if route == "/healthz" || route == "/readyz" {
			level = slog.LevelDebug
		}
		log.LogAttrs(c.Request.Context(), level, "request",
			slog.String("method", c.Request.Method),
			slog.String("route", route),
			slog.Int("status", c.Writer.Status()),
			slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			slog.String("request_id", c.GetString(ctxRequestID)),
		)
	}
}

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		c.Next()
	}
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		zw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return zw
	},
}

func isCompressibleContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	if ct == "text/event-stream" {
		return false
	}
	return strings.HasPrefix(ct, "text/") ||
		ct == "application/json" ||
		ct == "application/javascript" ||
		ct == "application/yaml" ||
		ct == "application/xml" ||
		ct == "image/svg+xml"
}

type gzipResponseWriter struct {
	gin.ResponseWriter
	decided bool
	enabled bool
	gz      *gzip.Writer
}

func (w *gzipResponseWriter) decide() {
	if w.decided {
		return
	}
	w.decided = true
	status := w.ResponseWriter.Status()
	if status < 200 || status >= 300 || status == http.StatusNoContent || status == http.StatusNotModified {
		return
	}
	hdr := w.ResponseWriter.Header()
	if hdr.Get("Content-Encoding") != "" {
		return
	}
	if !isCompressibleContentType(hdr.Get("Content-Type")) {
		return
	}
	hdr.Del("Content-Length")
	hdr.Set("Content-Encoding", "gzip")
	hdr.Add("Vary", "Accept-Encoding")
	zw := gzipWriterPool.Get().(*gzip.Writer)
	zw.Reset(w.ResponseWriter)
	w.gz = zw
	w.enabled = true
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) WriteHeaderNow() {
	w.decide()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	w.decide()
	if w.enabled && w.gz != nil {
		return w.gz.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *gzipResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *gzipResponseWriter) Flush() {
	if w.enabled && w.gz != nil {
		_ = w.gz.Flush()
	}
	w.ResponseWriter.Flush()
}

func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("response writer does not support hijacking")
}

func (w *gzipResponseWriter) close() {
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz.Reset(io.Discard)
		gzipWriterPool.Put(w.gz)
		w.gz = nil
	}
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		name, params, hasParams := strings.Cut(part, ";")
		if strings.TrimSpace(name) != "gzip" {
			continue
		}
		if hasParams && strings.Contains(strings.ReplaceAll(params, " ", ""), "q=0") && !strings.Contains(strings.ReplaceAll(params, " ", ""), "q=0.") {
			return false
		}
		return true
	}
	return false
}

func gzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !acceptsGzip(c.GetHeader("Accept-Encoding")) ||
			c.Request.Method == http.MethodHead ||
			c.GetHeader("Upgrade") != "" ||
			c.GetHeader("Range") != "" {
			c.Next()
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: c.Writer}
		c.Writer = gw
		defer gw.close()
		c.Next()
	}
}

func recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			log.ErrorContext(c.Request.Context(), "panic", "error", fmt.Sprint(v), "stack", string(debug.Stack()), "request_id", c.GetString(ctxRequestID))
			fail(c, http.StatusInternalServerError, "internal_error", "Something went wrong on our side. Quote the request id if you report it.")
		}()
		c.Next()
	}
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (h *handlers) authenticate(c *gin.Context) {
	if auth := c.GetHeader("Authorization"); auth != "" {
		token, ok := strings.CutPrefix(auth, "Bearer ")
		if !ok || len(token) < 20 {
			c.Header("WWW-Authenticate", `Bearer realm="crowsnest"`)
			fail(c, http.StatusUnauthorized, "unauthorized", "Send an API key as Authorization: Bearer cn_....")
			return
		}
		key, err := h.store.AuthenticateAPIKey(c.Request.Context(), tokenHash(token))
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusUnauthorized, "unauthorized", "That API key is not valid, or it was revoked.")
			return
		}
		if err != nil {
			h.log.ErrorContext(c.Request.Context(), "authenticate api key", "error", err)
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the API key. Try again shortly.")
			return
		}
		u, err := h.store.UserByID(c.Request.Context(), key.UserID)
		if err != nil {
			fail(c, http.StatusUnauthorized, "unauthorized", "That API key owner no longer exists.")
			return
		}
		c.Set(ctxAPIKey, key)
		c.Set(ctxUser, u)
		c.Next()
		return
	}

	cookie, err := c.Cookie(sessionCookieName)
	if err != nil || cookie == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Sign in, or send an API key as Authorization: Bearer cn_....")
		return
	}
	sess, u, err := h.store.SessionByTokenHash(c.Request.Context(), tokenHash(cookie))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusUnauthorized, "unauthorized", "That session is not valid or has expired.")
		return
	}
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "authenticate session", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the session. Try again shortly.")
		return
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions {
		if c.GetHeader("X-Crowsnest-CSRF") != sess.CSRFToken {
			fail(c, http.StatusForbidden, "csrf_failed", "Refresh the page and try again.")
			return
		}
	}
	c.Set(ctxSession, sess)
	c.Set(ctxUser, u)
	c.Next()
}

func (h *handlers) resolveTenancy(c *gin.Context) {
	requested := strings.TrimSpace(c.GetHeader("X-Crowsnest-Project"))
	if requested == "" {
		requested = strings.TrimSpace(c.Query("project"))
	}
	var key *store.APIKey
	if k, ok := apiKeyOf(c); ok {
		key = &k
	}
	project, err := h.store.ResolveProject(c.Request.Context(), userOf(c), requested, key)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That project does not exist or you do not have access.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "project_required", "Choose a project in one of your workspaces.")
		return
	}
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "resolve tenancy", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve the project. Try again shortly.")
		return
	}
	// Selection is persisted by the explicit switch endpoint (GET /workspaces with a
	// project header or query), never here: a fan-out data read that names a
	// project must not move the user's last selection.
	setResolvedProject(c, project)
	c.Next()
}

func setResolvedProject(c *gin.Context, project store.ResolvedProject) {
	c.Set(ctxWorkspace, project.WorkspaceID)
	c.Set(ctxProject, project.ID)
	c.Set(ctxWorkspaceRole, project.Role)
	ctx := store.WithProject(c.Request.Context(), project.ID)
	ctx = store.WithWorkspace(ctx, project.WorkspaceID)
	c.Request = c.Request.WithContext(ctx)
}

// auditAgentWrites records every successful mutating API-key request with the
// token identity. MCP writes are recorded transactionally in mcp.write rows, so
// the MCP transport itself is skipped here.
func (h *handlers) auditAgentWrites() gin.HandlerFunc {
	return func(c *gin.Context) {
		key, isKey := apiKeyOf(c)
		if !isKey || c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		c.Next()
		route := c.FullPath()
		if c.Writer.Status() < 200 || c.Writer.Status() >= 300 || route == "/api/v1/mcp" {
			return
		}
		payload := map[string]any{
			"actorType": "api_key", "actorId": key.ID, "userId": key.UserID,
			"method": c.Request.Method, "route": route, "status": c.Writer.Status(),
			"requestId": c.GetString(ctxRequestID), "idempotencyKey": c.GetHeader("Idempotency-Key"),
		}
		if err := h.store.QueueEvent(c.Request.Context(), "agent.write", "project", projectOf(c), payload); err != nil && h.log != nil {
			h.log.Error("audit agent write", "error", err, "route", route)
		}
	}
}

// attachProjectByID attaches an already-resolved resource scope to a public
// route. The caller must obtain projectID from the resource or an authenticated
// key, never from X-Crowsnest-Project or the project query parameter.
func (h *handlers) attachProjectByID(c *gin.Context, projectID string) error {
	project, err := h.store.ProjectByID(c.Request.Context(), projectID)
	if err != nil {
		return err
	}
	setResolvedProject(c, project)
	return nil
}

func userOf(c *gin.Context) store.User {
	v, _ := c.Get(ctxUser)
	u, _ := v.(store.User)
	return u
}

func apiKeyOf(c *gin.Context) (store.APIKey, bool) {
	v, ok := c.Get(ctxAPIKey)
	k, _ := v.(store.APIKey)
	return k, ok
}

func workspaceOf(c *gin.Context) string { return c.GetString(ctxWorkspace) }

func projectOf(c *gin.Context) string { return c.GetString(ctxProject) }

func workspaceRoleOf(c *gin.Context) string { return c.GetString(ctxWorkspaceRole) }

func (h *handlers) enqueueProjectJob(c *gin.Context, kind string, payload map[string]any, maxAttempts int) error {
	payload["project_id"] = projectOf(c)
	return h.queue.EnqueueForWorkspace(c.Request.Context(), workspaceOf(c), kind, payload, time.Now(), maxAttempts)
}

func requireWorkspaceRole(c *gin.Context, roles ...string) bool {
	role := workspaceRoleOf(c)
	for _, allowed := range roles {
		if role == allowed {
			return true
		}
	}
	fail(c, http.StatusForbidden, "forbidden", "Your workspace role cannot change this resource.")
	return false
}

func scopeAllowed(scopes []string, need string) bool {
	for _, s := range scopes {
		if s == "*" || s == need {
			return true
		}
		if strings.HasSuffix(s, ":*") && strings.HasPrefix(need, strings.TrimSuffix(s, "*")) {
			return true
		}
	}
	return false
}

// scopeExplicitlyAllowed is for capabilities that must be opted into by name.
// Wildcard scopes retain their existing read behavior but never grant writes.
func scopeExplicitlyAllowed(scopes []string, need string) bool {
	for _, s := range scopes {
		if s == need {
			return true
		}
	}
	return false
}

// need enforces API-key scopes. Dashboard sessions already carry a user role;
// role enforcement for writes happens in requireRole.
func need(scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if key, ok := apiKeyOf(c); ok && !scopeAllowed(key.Scopes, scope) {
			fail(c, http.StatusForbidden, "missing_scope", "This API key lacks the "+scope+" scope.")
			return
		}
		c.Next()
	}
}

// needAny permits a bearer key with any one of the named scopes. Cookie
// sessions retain the existing role-based behavior and are checked separately
// by the MCP access mapper.
func needAny(scopes ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if key, ok := apiKeyOf(c); ok {
			for _, scope := range scopes {
				if scopeAllowed(key.Scopes, scope) {
					c.Next()
					return
				}
			}
			fail(c, http.StatusForbidden, "missing_scope", "This API key lacks an allowed scope.")
			return
		}
		c.Next()
	}
}

// moduleEnabled reports whether the resolved project has module enabled.
// A missing module row is disabled, never open.
func (h *handlers) moduleEnabled(ctx context.Context, module string) (bool, error) {
	m, err := h.store.ProjectModuleByModule(ctx, module)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.Enabled, nil
}

func requireRole(c *gin.Context, roles ...string) bool {
	u := userOf(c)
	for _, r := range roles {
		if u.Role == r {
			return true
		}
	}
	fail(c, http.StatusForbidden, "forbidden", "Your role cannot change this resource.")
	return false
}

func requireWrite(c *gin.Context) bool {
	return requireRole(c, "owner", "admin")
}

func requireProjectWrite(c *gin.Context) bool {
	return requireWorkspaceRole(c, "owner", "admin", "member")
}

// requireModule checks that the named module is enabled for the resolved
// project, returning 403 module_disabled otherwise. It runs after resolveTenancy
// so the project is already in the request context.
func (h *handlers) requireModule(module string) gin.HandlerFunc {
	return func(c *gin.Context) {
		m, err := h.store.ProjectModuleByModule(c.Request.Context(), module)
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusForbidden, "module_disabled", "The "+module+" module is not enabled for this project.")
			return
		}
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check module enablement.")
			return
		}
		if !m.Enabled {
			fail(c, http.StatusForbidden, "module_disabled", "The "+module+" module is not enabled for this project.")
			return
		}
		c.Next()
	}
}
