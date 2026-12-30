package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	oidcStateCookie = "crowsnest_oidc_state"
	oidcNonceCookie = "crowsnest_oidc_nonce"
	oidcStateTTL    = 10 * time.Minute
)

var oidcStates = newOIDCStateStore()

type oidcStateEntry struct {
	Nonce string
	Next  string
	Exp   time.Time
}

type oidcStateStore struct {
	mu sync.Mutex
	m  map[string]oidcStateEntry
}

func newOIDCStateStore() *oidcStateStore {
	s := &oidcStateStore{m: map[string]oidcStateEntry{}}
	go s.gc()
	return s
}

func (s *oidcStateStore) put(key, nonce, next string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = oidcStateEntry{Nonce: nonce, Next: next, Exp: time.Now().Add(oidcStateTTL)}
}

func (s *oidcStateStore) get(key string) (oidcStateEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[key]
	if !ok || time.Now().After(e.Exp) {
		delete(s.m, key)
		return oidcStateEntry{}, false
	}
	delete(s.m, key)
	return e, true
}

func (s *oidcStateStore) gc() {
	ticker := time.NewTicker(oidcStateTTL)
	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for k, e := range s.m {
			if now.After(e.Exp) {
				delete(s.m, k)
			}
		}
		s.mu.Unlock()
	}
}

func randomNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type oidcConfig struct {
	issuer       string
	clientID     string
	clientSecret string
	provider     *oidc.Provider
	oauth2       *oauth2.Config
}

func (h *handlers) oidcProvider() (*oidc.Provider, error) {
	if h.settingString("OIDC_ISSUER", h.oidcIssuer) == "" {
		return nil, errors.New("OIDC is not configured")
	}
	ctx := context.Background()
	return oidc.NewProvider(ctx, h.settingString("OIDC_ISSUER", h.oidcIssuer))
}

func (h *handlers) oidcAuthCodeURL(state, nonce string) (string, error) {
	provider, err := h.oidcProvider()
	if err != nil {
		return "", err
	}
	conf := &oauth2.Config{
		ClientID:     h.settingString("OIDC_CLIENT_ID", h.oidcClientID),
		ClientSecret: h.settingString("OIDC_CLIENT_SECRET", h.oidcClientSecret),
		Endpoint:     provider.Endpoint(),
		RedirectURL:  h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL) + "/api/v1/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	return conf.AuthCodeURL(state, oauth2.SetAuthURLParam("nonce", nonce)), nil
}

func (h *handlers) oidcExchange(ctx context.Context, code string) (*oauth2.Token, error) {
	provider, err := h.oidcProvider()
	if err != nil {
		return nil, err
	}
	conf := &oauth2.Config{
		ClientID:     h.settingString("OIDC_CLIENT_ID", h.oidcClientID),
		ClientSecret: h.settingString("OIDC_CLIENT_SECRET", h.oidcClientSecret),
		Endpoint:     provider.Endpoint(),
		RedirectURL:  h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL) + "/api/v1/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	return conf.Exchange(ctx, code)
}

// safeOIDCNext restricts post-login redirects to same-origin paths. Absolute
// URLs, protocol-relative URLs and backslash variants fall back to "/".
func safeOIDCNext(raw string) string {
	next := strings.TrimSpace(raw)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return "/"
	}
	if strings.ContainsAny(next, "\\\r\n") {
		return "/"
	}
	return next
}

func (h *handlers) oidcStart(c *gin.Context) {
	if h.settingString("OIDC_ISSUER", h.oidcIssuer) == "" {
		fail(c, http.StatusNotImplemented, "oidc_not_configured", "OIDC login is not enabled on this instance.")
		return
	}
	state, err := randomNonce()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not prepare sign-in. Try again.")
		return
	}
	nonce, err := randomNonce()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not prepare sign-in. Try again.")
		return
	}
	next := safeOIDCNext(c.Query("next"))
	authURL, err := h.oidcAuthCodeURL(state, nonce)
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "oidc auth url", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not prepare sign-in. Try again.")
		return
	}
	oidcStates.put(state, nonce, next)
	http.SetCookie(c.Writer, &http.Cookie{Name: oidcStateCookie, Value: state, Path: "/", MaxAge: int(oidcStateTTL.Seconds()), HttpOnly: true, Secure: h.useSecureCookies(c), SameSite: http.SameSiteLaxMode})
	http.SetCookie(c.Writer, &http.Cookie{Name: oidcNonceCookie, Value: nonce, Path: "/", MaxAge: int(oidcStateTTL.Seconds()), HttpOnly: true, Secure: h.useSecureCookies(c), SameSite: http.SameSiteLaxMode})
	c.Redirect(http.StatusFound, authURL)
}

func (h *handlers) oidcCallback(c *gin.Context) {
	if h.settingString("OIDC_ISSUER", h.oidcIssuer) == "" {
		fail(c, http.StatusNotImplemented, "oidc_not_configured", "OIDC login is not enabled on this instance.")
		return
	}
	state := c.Query("state")
	cookieState, err := c.Cookie(oidcStateCookie)
	if err != nil || cookieState == "" || cookieState != state {
		fail(c, http.StatusBadRequest, "invalid_state", "Sign-in state did not match. Try again.")
		return
	}
	entry, ok := oidcStates.get(state)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_state", "Sign-in state expired. Try again.")
		return
	}
	if err := c.Query("error"); err != "" {
		fail(c, http.StatusBadRequest, "oidc_error", c.Query("error_description"))
		return
	}
	code := c.Query("code")
	if code == "" {
		fail(c, http.StatusBadRequest, "missing_code", "No authorization code was returned.")
		return
	}
	ctx := context.Background()
	token, err := h.oidcExchange(ctx, code)
	if err != nil {
		h.log.ErrorContext(ctx, "oidc token exchange", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not complete sign-in. Try again.")
		return
	}
	provider, err := h.oidcProvider()
	if err != nil {
		h.log.ErrorContext(ctx, "oidc provider", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not complete sign-in. Try again.")
		return
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		fail(c, http.StatusBadRequest, "missing_id_token", "No ID token was returned.")
		return
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: h.settingString("OIDC_CLIENT_ID", h.oidcClientID)})
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		h.log.ErrorContext(ctx, "oidc verify id token", "error", err)
		fail(c, http.StatusUnauthorized, "invalid_id_token", "Could not verify the ID token.")
		return
	}
	var claims struct {
		Subject       string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		h.log.ErrorContext(ctx, "oidc parse claims", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the ID token claims.")
		return
	}
	if claims.Subject == "" {
		fail(c, http.StatusBadRequest, "missing_subject", "The ID token did not contain a subject.")
		return
	}
	ctx = c.Request.Context()
	user, err := h.store.UserByOIDCSubject(ctx, claims.Subject)
	switch {
	case err == nil:
		// existing OIDC-linked account
	case errors.Is(err, store.ErrNotFound):
		// auto-link by verified email, otherwise create
		if claims.Email != "" && claims.EmailVerified {
			if existing, err := h.store.UserByEmail(ctx, strings.ToLower(claims.Email)); err == nil {
				if err := h.store.LinkOIDC(ctx, existing.ID, claims.Subject); err != nil {
					h.log.ErrorContext(ctx, "oidc link", "error", err)
					fail(c, http.StatusServiceUnavailable, "unavailable", "Could not link the account. Try again.")
					return
				}
				user = existing
			} else {
				user, err = h.store.CreateUser(ctx, strings.ToLower(claims.Email), claims.Name, "", "viewer")
				if err != nil {
					h.log.ErrorContext(ctx, "oidc create user", "error", err)
					fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the account. Try again.")
					return
				}
				if err := h.store.LinkOIDC(ctx, user.ID, claims.Subject); err != nil {
					h.log.ErrorContext(ctx, "oidc link", "error", err)
					fail(c, http.StatusServiceUnavailable, "unavailable", "Could not link the account. Try again.")
					return
				}
			}
		} else {
			user, err = h.store.CreateUser(ctx, strings.ToLower(claims.Email), claims.Name, "", "viewer")
			if err != nil {
				h.log.ErrorContext(ctx, "oidc create user", "error", err)
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the account. Try again.")
				return
			}
			if err := h.store.LinkOIDC(ctx, user.ID, claims.Subject); err != nil {
				h.log.ErrorContext(ctx, "oidc link", "error", err)
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not link the account. Try again.")
				return
			}
		}
	default:
		h.log.ErrorContext(ctx, "oidc lookup user", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not look up the account. Try again.")
		return
	}
	h.issueSession(c, user)
	http.SetCookie(c.Writer, &http.Cookie{Name: oidcStateCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: h.useSecureCookies(c), SameSite: http.SameSiteLaxMode})
	http.SetCookie(c.Writer, &http.Cookie{Name: oidcNonceCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: h.useSecureCookies(c), SameSite: http.SameSiteLaxMode})
	c.Redirect(http.StatusFound, entry.Next)
}

func (h *handlers) patchMyOIDC(c *gin.Context) {
	if h.settingString("OIDC_ISSUER", h.oidcIssuer) == "" {
		fail(c, http.StatusNotImplemented, "oidc_not_configured", "OIDC login is not enabled on this instance.")
		return
	}
	u := userOf(c)
	var req struct {
		Unlink bool `json:"unlink"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send { unlink: true } to unlink OIDC.")
		return
	}
	if req.Unlink {
		if u.OIDCSubject == "" {
			fail(c, http.StatusBadRequest, "not_linked", "This account is not linked to OIDC.")
			return
		}
		if err := h.store.UnlinkOIDC(c.Request.Context(), u.ID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(c, http.StatusNotFound, "not_found", "That account does not exist.")
				return
			}
			h.log.ErrorContext(c.Request.Context(), "oidc unlink", "error", err)
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not unlink OIDC. Try again.")
			return
		}
		u.OIDCSubject = ""
		c.JSON(http.StatusOK, gin.H{"user": publicUser(u)})
		return
	}
	if u.OIDCSubject != "" {
		fail(c, http.StatusConflict, "already_linked", "This account is already linked to OIDC.")
		return
	}
	fail(c, http.StatusBadRequest, "cannot_link", "Linking an existing OIDC subject is handled during sign-in.")
}
