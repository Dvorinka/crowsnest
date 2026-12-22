package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

func testWebPushKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(secret)
}

func TestWebPushSubscriptionsAndDelivery(t *testing.T) {
	pool, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}

	w, keyResp := ts.do(http.MethodGet, "/api/v1/webpush/vapid-key", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("vapid key: %d %s", w.Code, w.Body.String())
	}
	if pub, _ := keyResp["publicKey"].(string); len(pub) < 80 {
		t.Fatalf("unexpected vapid public key: %#v", keyResp)
	}

	// Bad scheme / bad keys rejected.
	if w, _ := ts.do(http.MethodPost, "/api/v1/webpush/subscriptions", `{"endpoint":"ftp://bad","keys":{"p256dh":"x","auth":"y"}}`, csrf, cookies); w.Code != http.StatusBadRequest {
		t.Fatalf("bad endpoint: %d, want 400", w.Code)
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/webpush/subscriptions", `{"endpoint":"https://push.example.test/1","keys":{"p256dh":"short","auth":"short"}}`, csrf, cookies); w.Code != http.StatusBadRequest {
		t.Fatalf("bad keys: %d, want 400", w.Code)
	}

	// Live push sink returning 410 on first sub and 201 on second sub.
	var calls atomic.Int32
	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer pushSrv.Close()

	// Create second workspace and verify isolation.
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_other', 'Other', 'other');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_other', 'Other Proj', 'other-proj');
		INSERT INTO users (id, email, name, password_hash, role, last_project_id) VALUES ('usr_other', 'other@example.test', 'Other', 'hash', 'owner', 'proj_other');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_other', 'usr_other', 'owner');
	`); err != nil {
		t.Fatal(err)
	}
	p256a, authA := testWebPushKeys(t)
	otherSub, err := st.ForWorkspace("ws_other").UpsertWebPushSubscription(store.WithWorkspace(t.Context(), "ws_other"), "usr_other", pushSrv.URL+"/other", p256a, authA, "test")
	if err != nil {
		t.Fatal(err)
	}

	// Allow http push endpoint in unit test via allowPrivate handler flag isn't set on interopTestServer,
	// so test API validation with https and seed local httptest endpoint for worker delivery.
	w, created := ts.do(http.MethodPost, "/api/v1/webpush/subscriptions", `{"endpoint":"https://push.example.test/owner","keys":{"p256dh":"`+p256a+`","auth":"`+authA+`"}}`, csrf, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create sub: %d %s", w.Code, w.Body.String())
	}
	ownerSubID := created["subscription"].(map[string]any)["id"].(string)

	// Cannot revoke another workspace's subscription.
	if w, _ := ts.do(http.MethodDelete, "/api/v1/webpush/subscriptions/"+otherSub.ID, "", csrf, cookies); w.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace revoke: %d, want 404", w.Code)
	}
	w, listResp := ts.do(http.MethodGet, "/api/v1/webpush/subscriptions", "", nil, cookies)
	if w.Code != http.StatusOK || len(listResp["subscriptions"].([]any)) != 1 {
		t.Fatalf("list subs: %d %#v", w.Code, listResp)
	}
	if w, _ := ts.do(http.MethodDelete, "/api/v1/webpush/subscriptions/"+ownerSubID, "", csrf, cookies); w.Code != http.StatusOK {
		t.Fatalf("revoke own sub: %d %s", w.Code, w.Body.String())
	}

	// Worker delivery auto-revokes 410 Gone and marks notification sent when at least one succeeds.
	ctx := store.WithWorkspace(t.Context(), store.DefaultWorkspaceID)
	var ownerID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	p256g, authG := testWebPushKeys(t)
	goneSub, err := st.UpsertWebPushSubscription(ctx, ownerID, pushSrv.URL+"/gone", p256g, authG, "test")
	if err != nil {
		t.Fatal(err)
	}
	p256ok, authOK := testWebPushKeys(t)
	okSub, err := st.UpsertWebPushSubscription(ctx, ownerID, pushSrv.URL+"/ok", p256ok, authOK, "test")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "Browser Push", Kind: "webpush", Target: "workspace", Events: []string{"down"}, Enabled: true, Config: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.QueueNotification(ctx, ch.ID, "Outage", "Service is down", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	q := jobs.NewQueue(pool)
	handlers := work.Handlers(work.Deps{Store: st, Queue: q, AllowPrivate: true, PublicURL: "https://watch.example.test"})
	if err := handlers["notify.drain"](ctx, jobs.Job{Kind: "notify.drain", WorkspaceID: store.DefaultWorkspaceID}); err != nil {
		t.Fatalf("notify.drain: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("push server calls = %d, want 2", calls.Load())
	}
	var revoked bool
	if err := pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM web_push_subscriptions WHERE id = $1`, goneSub.ID).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("gone subscription revoked = %t err=%v, want true", revoked, err)
	}
	var touched bool
	if err := pool.QueryRow(ctx, `SELECT last_used_at IS NOT NULL FROM web_push_subscriptions WHERE id = $1`, okSub.ID).Scan(&touched); err != nil || !touched {
		t.Fatalf("ok subscription touched = %t err=%v, want true", touched, err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM notifications WHERE channel_id = $1`, ch.ID).Scan(&status); err != nil || status != "sent" {
		t.Fatalf("notification status = %q err=%v, want sent", status, err)
	}
}
