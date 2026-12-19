package api

import (
	"net/http"
	"testing"
)

func TestOwnerManagesUsers(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	csrf := func(cookies []*http.Cookie) map[string]string {
		return map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}
	}
	expect := func(method, path, body string, cookies []*http.Cookie, want int) (*http.Response, map[string]any) {
		t.Helper()
		w, data := ts.do(method, "/api/v1"+path, body, csrf(cookies), cookies)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w.Result(), data
	}

	const account = `{"name":"Operator","email":"operator@example.com","password":"operator password","role":"admin"}`
	_, data := expect(http.MethodPost, "/users", account, owner, 201)
	id := data["user"].(map[string]any)["id"].(string)
	path := "/users/" + id
	expect(http.MethodPost, "/users", account, owner, 409)
	expect(http.MethodGet, "/users", "", owner, 200)

	login := func() []*http.Cookie {
		t.Helper()
		w, _ := ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"operator@example.com","password":"operator password"}`, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("member login: %d %s", w.Code, w.Body)
		}
		return w.Result().Cookies()
	}
	member := login()
	expect(http.MethodGet, "/users", "", member, 403)
	expect(http.MethodPatch, path, `{"role":"owner"}`, owner, 400)
	_, key := expect(http.MethodPost, "/api-keys", `{"name":"operator","scopes":["domains:write"]}`, member, 201)
	expect(http.MethodPatch, path, `{"role":"viewer"}`, owner, 200)
	expect(http.MethodGet, "/me", "", member, 401)
	w, _ := ts.do(http.MethodGet, "/api/v1/me", "", map[string]string{"Authorization": "Bearer " + key["token"].(string)}, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("demoted user's key still authenticates: %d", w.Code)
	}
	viewer := login()
	expect(http.MethodPost, "/domains", `{"input":"example.com"}`, viewer, 403)
	expect(http.MethodDelete, path, "", owner, 204)
	expect(http.MethodGet, "/me", "", viewer, 401)
}
