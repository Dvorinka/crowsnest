package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/argon2"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	sessionCookieName = "crowsnest_session"
	csrfCookieName    = "crowsnest_csrf"
	sessionTTL        = 30 * 24 * time.Hour

	argonMemory  = 64 * 1024
	argonTime    = 3
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

type authRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

var loginLimiter = newAttemptLimiter(10, time.Minute)

type attemptLimiter struct {
	mu       sync.Mutex
	limit    int
	period   time.Duration
	attempts map[string][]time.Time
}

func newAttemptLimiter(limit int, period time.Duration) *attemptLimiter {
	return &attemptLimiter{limit: limit, period: period, attempts: map[string][]time.Time{}}
}

// reset clears attempt windows; tests use it when starting a fresh server so
// one test's sign-in calls do not leak into the next test's rate limit.
func (l *attemptLimiter) reset() {
	l.mu.Lock()
	l.attempts = map[string][]time.Time{}
	l.mu.Unlock()
}

func (l *attemptLimiter) allow(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	ok := true
	for _, key := range keys {
		keep := l.attempts[key][:0]
		for _, at := range l.attempts[key] {
			if now.Sub(at) < l.period {
				keep = append(keep, at)
			}
		}
		if len(keep) >= l.limit {
			ok = false
		}
		if ok {
			keep = append(keep, now)
		}
		l.attempts[key] = keep
	}
	return ok
}

func normalizeEmail(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || utf8.RuneCountInString(s) > 320 || strings.ContainsAny(s, "<>") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || !strings.EqualFold(a.Address, s) {
		return "", false
	}
	local, domain, ok := strings.Cut(a.Address, "@")
	if !ok || local == "" || domain == "" {
		return "", false
	}
	return strings.ToLower(a.Address), true
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

const dummyPasswordHash = "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHRzYWx0c2E$EB2MssPBeCv/v3QN98R4DliWEMKpTYuiPKhL57SZXck"

func checkPassword(password, hash string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory, iterations, threads uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, uint8(threads), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (h *handlers) useSecureCookies(c *gin.Context) bool {
	return h.settingBool("CROWSNEST_SECURE_COOKIES", h.secureCookies) || c.Request.TLS != nil
}

func (h *handlers) setAuthCookies(c *gin.Context, token, csrf string, maxAge int) {
	secure := h.useSecureCookies(c)
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookieName, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	http.SetCookie(c.Writer, &http.Cookie{Name: csrfCookieName, Value: csrf, Path: "/", MaxAge: maxAge, HttpOnly: false, Secure: secure, SameSite: http.SameSiteStrictMode})
}

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= 12 && utf8.RuneCountInString(password) <= 512
}

func (h *handlers) authState(c *gin.Context) {
	count, err := h.store.CountUsers(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read setup state.")
		return
	}
	authenticated := false
	if cookie, err := c.Cookie(sessionCookieName); err == nil && cookie != "" {
		_, _, err = h.store.SessionByTokenHash(c.Request.Context(), tokenHash(cookie))
		authenticated = err == nil
	}
	c.JSON(http.StatusOK, gin.H{"needsSetup": count == 0, "authenticated": authenticated, "oidcEnabled": h.settingString("OIDC_ISSUER", h.oidcIssuer) != ""})
}

func validateNewAccount(c *gin.Context, req authRequest) (email, hash string, ok bool) {
	email, ok = normalizeEmail(req.Email)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_email", "Enter a valid email address.")
		return "", "", false
	}
	if strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a name up to 120 characters.")
		return "", "", false
	}
	if !validPassword(req.Password) {
		fail(c, http.StatusBadRequest, "weak_password", "Use at least 12 characters.")
		return "", "", false
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not secure the password. Try again.")
		return "", "", false
	}
	return email, hash, true
}

func (h *handlers) setup(c *gin.Context) {
	count, err := h.store.CountUsers(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read setup state.")
		return
	}
	if count > 0 {
		fail(c, http.StatusConflict, "setup_complete", "The owner account already exists. Sign in instead.")
		return
	}
	var req authRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a JSON object with name, email and password.")
		return
	}
	email, hash, ok := validateNewAccount(c, req)
	if !ok {
		return
	}
	u, err := h.store.CreateOwner(c.Request.Context(), email, strings.TrimSpace(req.Name), hash)
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "setup_complete", "The owner account already exists. Sign in instead.")
		return
	}
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "create owner", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the owner account.")
		return
	}
	h.issueSession(c, u)
	c.JSON(http.StatusCreated, gin.H{"user": publicUser(u)})
}

func (h *handlers) login(c *gin.Context) {
	var req authRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a JSON object with email and password.")
		return
	}
	email, _ := normalizeEmail(req.Email)
	if !loginLimiter.allow("ip:"+c.ClientIP(), "email:"+email) {
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many sign-in attempts. Wait a minute and try again.")
		return
	}
	u, err := h.store.UserByEmail(c.Request.Context(), email)
	hash := dummyPasswordHash
	if err == nil {
		hash = u.PasswordHash
	}
	if !checkPassword(req.Password, hash) || err != nil {
		fail(c, http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
		return
	}
	h.issueSession(c, u)
	c.JSON(http.StatusOK, gin.H{"user": publicUser(u)})
}

func (h *handlers) issueSession(c *gin.Context, u store.User) {
	token, err := randomToken()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create a session. Try again.")
		return
	}
	csrf, err := randomToken()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create a session. Try again.")
		return
	}
	sess, err := h.store.CreateSession(c.Request.Context(), u.ID, tokenHash(token), csrf, sessionTTL)
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "create session", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create a session. Try again.")
		return
	}
	h.setAuthCookies(c, token, sess.CSRFToken, int(sessionTTL.Seconds()))
	c.Set(ctxUser, u)
}

func (h *handlers) logout(c *gin.Context) {
	if cookie, err := c.Cookie(sessionCookieName); err == nil && cookie != "" {
		_ = h.store.DeleteSession(c.Request.Context(), tokenHash(cookie))
	}
	h.setAuthCookies(c, "", "", -1)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func publicUser(u store.User) gin.H {
	return gin.H{"id": u.ID, "email": u.Email, "name": u.Name, "role": u.Role, "createdAt": u.CreatedAt}
}

func (h *handlers) me(c *gin.Context) {
	out := gin.H{"user": publicUser(userOf(c))}
	if wsID := workspaceOf(c); wsID != "" {
		out["workspaceId"] = wsID
		if ws, err := h.store.WorkspaceByID(c.Request.Context(), wsID); err == nil {
			out["workspaceName"] = ws.Name
		}
	}
	if projID := projectOf(c); projID != "" {
		out["projectId"] = projID
		if p, err := h.store.Project(c.Request.Context(), projID); err == nil {
			out["projectName"] = p.Name
		}
	}
	if role := workspaceRoleOf(c); role != "" {
		out["workspaceRole"] = role
	}
	c.JSON(http.StatusOK, out)
}
