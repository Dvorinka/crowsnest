package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func statusPageMutationHeaders(cookies []*http.Cookie, project string) map[string]string {
	return hostsMutationHeaders(cookies, project)
}

func TestStatusPagePasswordGateAndNoLeak(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	write := statusPageMutationHeaders(cookies, "proj_default")
	read := tenancyProjectHeader("proj_default")

	w, body := ts.do(http.MethodPut, "/api/v1/status-pages/locked",
		`{"title":"Locked Status","groups":[{"name":"Web","monitorIds":["mon_a"]}],"password":"s3cret-pass"}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT locked page = %d %s", w.Code, w.Body.String())
	}
	if body["passwordProtected"] != true {
		t.Fatalf("passwordProtected = %v, want true", body["passwordProtected"])
	}
	if strings.Contains(w.Body.String(), "s3cret-pass") || strings.Contains(w.Body.String(), "$2a$") {
		t.Fatalf("PUT response leaked password or hash: %s", w.Body.String())
	}
	// Config read never returns the password hash.
	gw, _ := ts.do(http.MethodGet, "/api/v1/status-pages/locked", "", read, cookies)
	if gw.Code != http.StatusOK || strings.Contains(gw.Body.String(), "$2a$") || strings.Contains(gw.Body.String(), "s3cret-pass") {
		t.Fatalf("GET config leaked hash: %d %s", gw.Code, gw.Body.String())
	}
	lw, lbody := ts.do(http.MethodGet, "/api/v1/status-pages", "", read, cookies)
	if lw.Code != http.StatusOK || strings.Contains(lw.Body.String(), "$2a$") {
		t.Fatalf("list config leaked hash: %d %s", lw.Code, lw.Body.String())
	}
	_ = lbody
	ew, _ := ts.do(http.MethodGet, "/api/v1/export", "", read, cookies)
	if ew.Code != http.StatusOK || strings.Contains(ew.Body.String(), "$2a$") || strings.Contains(ew.Body.String(), "s3cret-pass") {
		t.Fatalf("export leaked status page password: %d", ew.Code)
	}

	// Public API requires the unlock cookie and does not leak page data.
	pw, pbody := ts.do(http.MethodGet, "/api/v1/public/status/locked", "", nil, nil)
	if pw.Code != http.StatusUnauthorized || errorString(pbody) != "password_required" {
		t.Fatalf("public without cookie = %d %s, want 401 password_required", pw.Code, pw.Body.String())
	}
	if strings.Contains(pw.Body.String(), "Locked Status") || strings.Contains(pw.Body.String(), "mon_a") {
		t.Fatalf("401 body leaked page data: %s", pw.Body.String())
	}
	// Wrong password does not set a cookie.
	ww, _ := ts.do(http.MethodPost, "/api/v1/public/status/locked/unlock", `{"password":"wrong-pass"}`, nil, nil)
	if ww.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password unlock = %d, want 401", ww.Code)
	}
	for _, ck := range ww.Result().Cookies() {
		if strings.HasPrefix(ck.Name, "cn_sp_") {
			t.Fatalf("wrong password set cookie %s", ck.Name)
		}
	}
	// Right password sets a scoped short-lived HttpOnly cookie.
	uw, ubody := ts.do(http.MethodPost, "/api/v1/public/status/locked/unlock", `{"password":"s3cret-pass"}`, nil, nil)
	if uw.Code != http.StatusOK || ubody["ok"] != true {
		t.Fatalf("unlock = %d %s", uw.Code, uw.Body.String())
	}
	setCookie := uw.Header().Get("Set-Cookie")
	var unlockCookie *http.Cookie
	for _, ck := range uw.Result().Cookies() {
		if strings.HasPrefix(ck.Name, "cn_sp_") {
			unlockCookie = ck
		}
	}
	if unlockCookie == nil || !unlockCookie.HttpOnly || unlockCookie.Path != "/api/v1/public/status/locked" || unlockCookie.MaxAge <= 0 || unlockCookie.MaxAge > 900 {
		t.Fatalf("unlock cookie scope = %q (parsed %+v)", setCookie, unlockCookie)
	}
	okW, okBody := ts.do(http.MethodGet, "/api/v1/public/status/locked", "", nil, []*http.Cookie{unlockCookie})
	if okW.Code != http.StatusOK || okBody["title"] != "Locked Status" {
		t.Fatalf("public with cookie = %d %s", okW.Code, okW.Body.String())
	}

	// Private pages disappear from the public API and still keep the password.
	privW, privBody := ts.do(http.MethodPut, "/api/v1/status-pages/locked",
		`{"title":"Locked Status","groups":[{"name":"Web","monitorIds":["mon_a"]}],"private":true}`, write, cookies)
	if privW.Code != http.StatusOK || privBody["private"] != true || privBody["passwordProtected"] != true {
		t.Fatalf("set private = %d %s", privW.Code, privW.Body.String())
	}
	hiddenW, _ := ts.do(http.MethodGet, "/api/v1/public/status/locked", "", nil, []*http.Cookie{unlockCookie})
	if hiddenW.Code != http.StatusNotFound {
		t.Fatalf("private public status = %d, want 404", hiddenW.Code)
	}
	// Clearing the password makes the page public again (private off).
	clearW, clearBody := ts.do(http.MethodPut, "/api/v1/status-pages/locked",
		`{"title":"Locked Status","groups":[{"name":"Web","monitorIds":["mon_a"]}],"password":"","private":false}`, write, cookies)
	if clearW.Code != http.StatusOK || clearBody["passwordProtected"] != false {
		t.Fatalf("clear password = %d %s", clearW.Code, clearW.Body.String())
	}
	openW, openBody := ts.do(http.MethodGet, "/api/v1/public/status/locked", "", nil, nil)
	if openW.Code != http.StatusOK || openBody["title"] != "Locked Status" {
		t.Fatalf("public after clear = %d %s", openW.Code, openW.Body.String())
	}
	var hash string
	if err := pool.QueryRow(context.Background(), `SELECT password_hash FROM status_pages WHERE slug = 'locked'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("password hash after clear = %q err=%v", hash, err)
	}
	// Short password rejected before saving.
	shortW, shortBody := ts.do(http.MethodPut, "/api/v1/status-pages/locked",
		`{"title":"Locked Status","groups":[{"name":"Web","monitorIds":["mon_a"]}],"password":"short"}`, write, cookies)
	if shortW.Code != http.StatusBadRequest || errorString(shortBody) != "invalid_password" {
		t.Fatalf("short password = %d %s", shortW.Code, shortW.Body.String())
	}
}

func TestStatusPageCustomCSSSanitizationAndLimit(t *testing.T) {
	_, _, ts, cookies := newTenancyIsolationServer(t)
	write := statusPageMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPut, "/api/v1/status-pages/styled",
		`{"title":"Styled","groups":[{"name":"Web","monitorIds":["mon_a"]}],"customCss":"<script>alert(1)</script>\n@import url(https://evil.test/x.css);\nbody { color: red; background: url(javascript:alert(1)); }\n.ok { padding: 8px; }"}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT css = %d %s", w.Code, w.Body.String())
	}
	css, _ := body["customCss"].(string)
	lower := strings.ToLower(css)
	for _, bad := range []string{"<", ">", "script", "@import", "url(", "javascript:"} {
		if strings.Contains(lower, bad) {
			t.Fatalf("saved CSS still contains %q: %s", bad, css)
		}
	}
	if !strings.Contains(css, "color: red") || !strings.Contains(css, ".ok") {
		t.Fatalf("safe CSS missing: %s", css)
	}
	pubW, pubBody := ts.do(http.MethodGet, "/api/v1/public/status/styled", "", nil, nil)
	if pubW.Code != http.StatusOK {
		t.Fatalf("public styled = %d %s", pubW.Code, pubW.Body.String())
	}
	pubCSS, _ := pubBody["customCss"].(string)
	if pubCSS == "" || strings.Contains(strings.ToLower(pubCSS), "script") {
		t.Fatalf("public customCss = %q", pubCSS)
	}

	big := strings.Repeat("a", 20*1024+1)
	ow, obody := ts.do(http.MethodPut, "/api/v1/status-pages/styled",
		`{"title":"Styled","groups":[{"name":"Web","monitorIds":["mon_a"]}],"customCss":"`+big+`"}`, write, cookies)
	if ow.Code != http.StatusBadRequest || errorString(obody) != "invalid_custom_css" {
		t.Fatalf("oversize CSS = %d %s, want 400 invalid_custom_css", ow.Code, ow.Body.String())
	}
}

var confirmTokenRe = regexp.MustCompile(`confirm\?token=([A-Za-z0-9_-]+)`)

func TestStatusPageSubscribersDoubleOptInIncidentEmailsAndUnsubscribe(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	smtp := startFakeSMTP(t)
	ts.engine = New(Deps{
		DB: pool, Store: st, AllowPrivate: true, SMTPURL: "smtp://" + smtp.addr,
		PublicURL: "https://status.example.test", SecretKey: "fixture-secret",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	write := statusPageMutationHeaders(cookies, "proj_default")
	read := tenancyProjectHeader("proj_default")

	w, body := ts.do(http.MethodPut, "/api/v1/status-pages/subs",
		`{"title":"Subs Status","groups":[{"name":"Web","monitorIds":["mon_a"]}]}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("create subs page = %d %s", w.Code, w.Body.String())
	}
	pageID, _ := body["id"].(string)

	// Invalid email is rejected at the public boundary.
	badW, badBody := ts.do(http.MethodPost, "/api/v1/public/status/subs/subscribe", `{"email":"not-an-email"}`, nil, nil)
	if badW.Code != http.StatusBadRequest || errorString(badBody) != "invalid_email" {
		t.Fatalf("invalid email = %d %s", badW.Code, badW.Body.String())
	}

	// Subscribe creates an unconfirmed row and sends a confirmation email.
	subW, subBody := ts.do(http.MethodPost, "/api/v1/public/status/subs/subscribe", `{"email":"Sub@Example.Test"}`, nil, nil)
	if subW.Code != http.StatusOK || subBody["confirmationRequired"] != true || subBody["subscribed"] != true {
		t.Fatalf("subscribe = %d %s", subW.Code, subW.Body.String())
	}
	smtp.mu.Lock()
	messages := append([]string(nil), smtp.messages...)
	rcpts := append([]string(nil), smtp.rcpts...)
	smtp.mu.Unlock()
	if len(messages) != 1 || len(rcpts) != 1 || rcpts[0] != "sub@example.test" {
		t.Fatalf("confirmation messages=%d rcpts=%v", len(messages), rcpts)
	}
	match := confirmTokenRe.FindStringSubmatch(messages[0])
	if len(match) != 2 {
		t.Fatalf("confirmation email missing token link: %s", messages[0])
	}
	var confirmedAt *string
	if err := pool.QueryRow(context.Background(), `SELECT confirmed_at::text FROM status_page_subscribers WHERE status_page_id = $1 AND email = 'sub@example.test'`, pageID).Scan(&confirmedAt); err != nil || confirmedAt != nil {
		t.Fatalf("unconfirmed before confirm: confirmedAt=%v err=%v", confirmedAt, err)
	}

	// Owner list shows the unconfirmed subscriber and never leaks token hashes.
	lw, lbody := ts.do(http.MethodGet, "/api/v1/status-pages/subs/subscribers", "", read, cookies)
	if lw.Code != http.StatusOK || len(lbody["subscribers"].([]any)) != 1 || strings.Contains(lw.Body.String(), "confirmTokenHash") {
		t.Fatalf("list subscribers = %d %s", lw.Code, lw.Body.String())
	}
	// Cross-project scope cannot list or delete another project's subscribers.
	xw, _ := ts.do(http.MethodGet, "/api/v1/status-pages/subs/subscribers", "", tenancyProjectHeader("proj_b"), cookies)
	if xw.Code != http.StatusNotFound {
		t.Fatalf("cross-project list subscribers = %d, want 404", xw.Code)
	}
	subscriberID := lbody["subscribers"].([]any)[0].(map[string]any)["id"].(string)
	xd, _ := ts.do(http.MethodDelete, "/api/v1/status-pages/subs/subscribers/"+subscriberID, "", statusPageMutationHeaders(cookies, "proj_b"), cookies)
	if xd.Code != http.StatusNotFound {
		t.Fatalf("cross-project delete subscriber = %d, want 404", xd.Code)
	}

	// Confirmation link works without authentication and only once.
	cw, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs/confirm?token="+match[1], "", nil, nil)
	if cw.Code != http.StatusOK || !strings.Contains(cw.Body.String(), "Subscription confirmed") {
		t.Fatalf("confirm = %d %s", cw.Code, cw.Body.String())
	}
	cw2, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs/confirm?token="+match[1], "", nil, nil)
	if cw2.Code != http.StatusBadRequest {
		t.Fatalf("second confirm = %d, want 400", cw2.Code)
	}
	var confirmedText string
	if err := pool.QueryRow(context.Background(), `SELECT confirmed_at::text FROM status_page_subscribers WHERE status_page_id = $1 AND email = 'sub@example.test'`, pageID).Scan(&confirmedText); err != nil || confirmedText == "" {
		t.Fatalf("confirmed_at after confirm = %q err=%v", confirmedText, err)
	}

	// Incident update and resolve email confirmed subscribers with an unsubscribe link.
	evW, _ := ts.do(http.MethodPost, "/api/v1/incidents/inc_a/events", `{"text":"Engineers are investigating"}`, write, cookies)
	if evW.Code != http.StatusCreated {
		t.Fatalf("add incident event = %d %s", evW.Code, evW.Body.String())
	}
	resW, _ := ts.do(http.MethodPost, "/api/v1/incidents/inc_a/resolve", `{"note":"Fixed and verified"}`, write, cookies)
	if resW.Code != http.StatusOK {
		t.Fatalf("resolve incident = %d %s", resW.Code, resW.Body.String())
	}
	smtp.mu.Lock()
	messages = append([]string(nil), smtp.messages...)
	rcpts = append([]string(nil), smtp.rcpts...)
	smtp.mu.Unlock()
	if len(messages) != 3 {
		t.Fatalf("messages after update+resolve = %d, want 3", len(messages))
	}
	if !strings.Contains(messages[1], "Update -") || !strings.Contains(messages[2], "Resolved -") {
		t.Fatalf("incident update/resolve subjects missing: %s / %s", messages[1], messages[2])
	}
	unsubs := regexp.MustCompile(`unsubscribe\?token=([A-Za-z0-9_.-]+)`).FindAllStringSubmatch(messages[1], -1)
	if len(unsubs) == 0 {
		t.Fatalf("incident email has no unsubscribe link: %s", messages[1])
	}
	token := unsubs[0][1]

	// A tampered unsubscribe token fails without changing subscribers.
	badUnsub, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs/unsubscribe?token="+token+"x", "", nil, nil)
	if badUnsub.Code != http.StatusBadRequest {
		t.Fatalf("tampered unsubscribe = %d, want 400", badUnsub.Code)
	}
	// The real signed unsubscribe link works without auth.
	unsubW, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs/unsubscribe?token="+token, "", nil, nil)
	if unsubW.Code != http.StatusOK || !strings.Contains(unsubW.Body.String(), "Unsubscribed") {
		t.Fatalf("unsubscribe = %d %s", unsubW.Code, unsubW.Body.String())
	}
	var remaining int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM status_page_subscribers WHERE status_page_id = $1`, pageID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("subscribers after unsubscribe = %d err=%v", remaining, err)
	}
	againW, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs/unsubscribe?token="+token, "", nil, nil)
	if againW.Code != http.StatusOK {
		t.Fatalf("repeat unsubscribe = %d, want idempotent 200", againW.Code)
	}
	// Module disabled hides the public page and subscribe endpoint.
	if _, err := pool.Exec(context.Background(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'status_pages'`); err != nil {
		t.Fatal(err)
	}
	modW, _ := ts.do(http.MethodGet, "/api/v1/public/status/subs", "", nil, nil)
	if modW.Code != http.StatusNotFound {
		t.Fatalf("module disabled public status = %d, want 404", modW.Code)
	}
	modSubW, _ := ts.do(http.MethodPost, "/api/v1/public/status/subs/subscribe", `{"email":"late@example.test"}`, nil, nil)
	if modSubW.Code != http.StatusNotFound {
		t.Fatalf("module disabled subscribe = %d, want 404", modSubW.Code)
	}
}

func TestStatusPageSubscribersWithoutSMTPConfirmImmediatelyAndAuditSkip(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	write := statusPageMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPut, "/api/v1/status-pages/nosmtp",
		`{"title":"No SMTP","groups":[{"name":"Web","monitorIds":["mon_a"]}]}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("create page = %d %s", w.Code, w.Body.String())
	}
	pageID, _ := body["id"].(string)
	sw, sbody := ts.do(http.MethodPost, "/api/v1/public/status/nosmtp/subscribe", `{"email":"quiet@example.test"}`, nil, nil)
	if sw.Code != http.StatusOK || sbody["confirmationRequired"] != false || sbody["confirmed"] != true {
		t.Fatalf("subscribe without smtp = %d %s", sw.Code, sw.Body.String())
	}
	// Incident update records an audit row with skipped count and sends nothing.
	evW, _ := ts.do(http.MethodPost, "/api/v1/incidents/inc_a/events", `{"text":"No mail configured"}`, write, cookies)
	if evW.Code != http.StatusCreated {
		t.Fatalf("add event = %d %s", evW.Code, evW.Body.String())
	}
	var delivered, skipped int
	if err := pool.QueryRow(context.Background(), `SELECT delivered, skipped FROM status_page_notifications
		WHERE status_page_id = $1 AND kind = 'incident_update' ORDER BY id DESC LIMIT 1`, pageID).Scan(&delivered, &skipped); err != nil {
		t.Fatalf("read notification audit: %v", err)
	}
	if delivered != 0 || skipped != 1 {
		t.Fatalf("no-smtp audit delivered=%d skipped=%d, want 0/1", delivered, skipped)
	}
}
