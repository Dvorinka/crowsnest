package api

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	ctxRequestID = "crowsnest.request_id"
	ctxUser      = "crowsnest.user"
	ctxAPIKey    = "crowsnest.api_key"
	ctxSession   = "crowsnest.session"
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
