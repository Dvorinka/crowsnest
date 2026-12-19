package api

import (
	"net/http"
	"testing"
)

func TestMatrixNotificationChannelAPI(t *testing.T) {
	pool, _, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}

	valid := `{"name":"Matrix operations","kind":"matrix","target":"https://matrix.example.org","events":["down","test"],"config":{"roomId":"!ops:example.org","accessToken":"matrix-token"}}`
	invalid := `{"name":"Matrix invalid","kind":"matrix","target":"https://matrix.example.org","events":["down"],"config":{"roomId":"!ops:example.org"}}`
	w, _ := ts.do(http.MethodPost, "/api/v1/notification-channels", invalid, csrf, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("matrix without access token: %d %s, want 400", w.Code, w.Body.String())
	}
	missingConfig := `{"name":"Matrix empty","kind":"matrix","target":"https://matrix.example.org","events":["down"]}`
	w, _ = ts.do(http.MethodPost, "/api/v1/notification-channels", missingConfig, csrf, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("matrix without config: %d %s, want 400", w.Code, w.Body.String())
	}

	w, decoded := ts.do(http.MethodPost, "/api/v1/notification-channels", valid, csrf, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create matrix channel: %d %s", w.Code, w.Body.String())
	}
	channel := decoded["channel"].(map[string]any)
	if channel["kind"] != "matrix" || channel["target"] != "https://matrix.example.org" {
		t.Fatalf("created channel wrong: %#v", channel)
	}
	config := channel["config"].(map[string]any)
	if _, exposed := config["accessToken"]; exposed {
		t.Fatalf("create response exposed the Matrix access token: %#v", config)
	}
	id := channel["id"].(string)

	w, patched := ts.do(http.MethodPatch, "/api/v1/notification-channels/"+id, `{"config":{"roomId":"!ops:example.org"}}`, csrf, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch matrix preserving token: %d %s, want 200", w.Code, w.Body.String())
	}
	patchedConfig := patched["channel"].(map[string]any)["config"].(map[string]any)
	if _, exposed := patchedConfig["accessToken"]; exposed {
		t.Fatalf("patch response exposed the Matrix access token: %#v", patchedConfig)
	}
	var storedToken string
	if err := pool.QueryRow(t.Context(), `SELECT config->>'accessToken' FROM notification_channels WHERE id = $1`, id).Scan(&storedToken); err != nil {
		t.Fatal(err)
	}
	if storedToken != "matrix-token" {
		t.Fatalf("stored Matrix token = %q, want preserved matrix-token", storedToken)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/notification-channels/"+id+"/test", "", csrf, cookies)
	if w.Code != http.StatusAccepted {
		t.Fatalf("test matrix channel: %d %s, want 202", w.Code, w.Body.String())
	}
	var queued int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM notifications WHERE channel_id = $1 AND subject = 'crowsnest test notification'`, id).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 1 {
		t.Fatalf("queued %d test notifications, want 1", queued)
	}
}
