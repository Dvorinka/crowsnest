package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestNotificationRuleAPI(t *testing.T) {
	_, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}
	ctx := t.Context()

	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "Ops", Kind: "webhook", Target: "https://ops.example.com/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	monitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}

	invalid := fmt.Sprintf(`{"name":"Bad","event":"down","matchType":"monitor","matchValue":"mon_missing","channelId":%q}`, channel.ID)
	w, _ := ts.do(http.MethodPost, "/api/v1/notification-rules", invalid, csrf, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown monitor rule: %d %s, want 400", w.Code, w.Body.String())
	}

	valid := fmt.Sprintf(`{"name":"Site down","event":"down","matchType":"monitor","matchValue":%q,"channelId":%q}`, monitor.ID, channel.ID)
	w, decoded := ts.do(http.MethodPost, "/api/v1/notification-rules", valid, csrf, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create rule: %d %s", w.Code, w.Body.String())
	}
	rule := decoded["rule"].(map[string]any)
	if rule["event"] != "down" || rule["matchType"] != "monitor" || rule["channelId"] != channel.ID {
		t.Fatalf("created rule = %#v", rule)
	}
	id := rule["id"].(string)

	w, listed := ts.do(http.MethodGet, "/api/v1/notification-rules", "", nil, cookies)
	if w.Code != http.StatusOK || len(listed["rules"].([]any)) != 1 {
		t.Fatalf("list rules: %d %#v", w.Code, listed)
	}

	w, patched := ts.do(http.MethodPatch, "/api/v1/notification-rules/"+id, `{"enabled":false,"matchType":"all","matchValue":""}`, csrf, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch rule: %d %s", w.Code, w.Body.String())
	}
	updated := patched["rule"].(map[string]any)
	if updated["enabled"] != false || updated["matchType"] != "all" {
		t.Fatalf("updated rule = %#v", updated)
	}

	w, _ = ts.do(http.MethodDelete, "/api/v1/notification-rules/"+id, "", csrf, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete rule: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/notification-rules", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
}

func TestNotificationRuleRejectsInvalidMatchShape(t *testing.T) {
	_, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}
	channel, err := st.CreateNotificationChannel(t.Context(), store.NotificationChannel{Name: "Ops", Kind: "webhook", Target: "https://ops.example.com/hook", Events: []string{"down"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		fmt.Sprintf(`{"name":"Bad all","event":"down","matchType":"all","matchValue":"prod","channelId":%q}`, channel.ID),
		fmt.Sprintf(`{"name":"Bad tag","event":"down","matchType":"tag","matchValue":"bad,tag","channelId":%q}`, channel.ID),
		fmt.Sprintf(`{"name":"Bad event","event":"test","matchType":"all","channelId":%q}`, channel.ID),
	} {
		w, _ := ts.do(http.MethodPost, "/api/v1/notification-rules", body, csrf, cookies)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", body, w.Code, w.Body.String())
		}
	}
}
