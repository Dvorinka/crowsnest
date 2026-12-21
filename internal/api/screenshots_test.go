package api

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestScreenshotLifecycle(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'domains'`); err != nil {
		t.Fatal(err)
	}
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st})}
	cookies := setupOwner(t, ts)
	headers := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}

	create := func(name string) store.Domain {
		t.Helper()
		d, err := st.CreateDomain(t.Context(), name, name, name, "verification-token", nil)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := create("example.com")
	other := create("example.org")
	base := "/api/v1/domains/" + d.Name + "/screenshots"
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	item, err := st.InsertScreenshot(t.Context(), d.ID, "https://"+d.Name, buf.Bytes(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}

	w, listed := ts.do(http.MethodGet, base, "", nil, cookies)
	if w.Code != http.StatusOK || len(listed["screenshots"].([]any)) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	w, _ = ts.do(http.MethodGet, base+"/"+item.ID, "", nil, cookies)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), buf.Bytes()) {
		t.Fatalf("image: status %d, type %s", w.Code, w.Header().Get("Content-Type"))
	}

	for _, check := range []struct {
		method, path  string
		want          int
		authenticated bool
	}{
		{http.MethodGet, base + "/" + item.ID, http.StatusUnauthorized, false},
		{http.MethodGet, "/api/v1/domains/" + other.Name + "/screenshots/" + item.ID, http.StatusNotFound, true},
		{http.MethodPost, base, http.StatusServiceUnavailable, true},
		{http.MethodDelete, base + "/" + item.ID, http.StatusNoContent, true},
		{http.MethodGet, base + "/" + item.ID, http.StatusNotFound, true},
	} {
		auth := cookies
		if !check.authenticated {
			auth = nil
		}
		w, _ := ts.do(check.method, check.path, "", headers, auth)
		if w.Code != check.want {
			t.Fatalf("%s %s: got %d, want %d (%s)", check.method, check.path, w.Code, check.want, w.Body)
		}
	}
}
