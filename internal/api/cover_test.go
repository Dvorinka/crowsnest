package api

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func containsString(list []any, want string) bool {
	for _, raw := range list {
		if s, ok := raw.(string); ok && s == want {
			return true
		}
	}
	return false
}

func TestSetupCoverRepeatPartialAndMissing(t *testing.T) {
	pool, st, ts, owner := newHostsIsolationServer(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id, archived_at) VALUES
			('dom_uncovered_b', 'uncovered-b.example', 'uncovered-b.example', 'uncovered-b.example', 'token-b', 'proj_default', NULL),
			('dom_uncovered_c', 'uncovered-c.example', 'uncovered-c.example', 'uncovered-c.example', 'token-c', 'proj_default', NULL),
			('dom_archived_d', 'archived-d.example', 'archived-d.example', 'archived-d.example', 'token-d', 'proj_default', now());
		INSERT INTO monitors (id, name, type, target, status, interval_seconds, timeout_seconds, project_id, paused_at) VALUES
			('mon_paused_b', 'Paused B', 'http', 'https://uncovered-b.example', 'paused', 60, 5, 'proj_default', now());
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at) VALUES
			('host_cover', 'proj_default', 'ent_cover', 'cover-node', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now())`); err != nil {
		t.Fatalf("seed cover data: %v", err)
	}
	headers := hostsMutationHeaders(owner, "proj_default")

	// First press: checks for uncovered b and c (a is covered by mon_a, d is
	// archived, paused mon_paused_b does not cover b), four host rules, no
	// channel yet, and Hosts + Sites boards (no containers yet).
	w, body := ts.do(http.MethodPost, "/api/v1/setup/cover", "", headers, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("cover: status = %d body = %s", w.Code, w.Body.String())
	}
	created := body["created"].(map[string]any)
	if created["checks"] != float64(2) || created["hostAlertRules"] != float64(4) || created["notificationRules"] != float64(0) || created["boards"] != float64(2) {
		t.Errorf("created = %#v, want 2 checks, 4 host rules, 0 notif rules, 2 boards", created)
	}
	if existing := body["existing"].(map[string]any); existing["checks"] != float64(1) {
		t.Errorf("existing checks = %v, want 1 already-covered domain (a.example)", existing["checks"])
	}
	if checks := body["checks"].([]any); len(checks) != 2 {
		t.Errorf("checks = %#v, want 2 created checks", checks)
	}
	if rules := body["hostAlertRules"].([]any); len(rules) != 4 {
		t.Errorf("hostAlertRules = %#v, want 4", rules)
	}
	if boards := body["boards"].([]any); len(boards) != 2 {
		t.Errorf("boards = %#v, want Hosts and Sites", boards)
	}
	missing := body["missing"].([]any)
	if !containsString(missing, "notification_channel") || !containsString(missing, "smtp") {
		t.Errorf("missing = %#v, want notification_channel and smtp", missing)
	}
	if body["smtpConfigured"] != false || body["notificationChannel"] != nil {
		t.Errorf("smtpConfigured = %v channel = %v", body["smtpConfigured"], body["notificationChannel"])
	}

	var newChecks int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM monitors
		WHERE project_id = 'proj_default' AND type = 'http' AND interval_seconds = 60
			AND id <> 'mon_paused_b' AND domain_id IS NOT NULL`).Scan(&newChecks); err != nil {
		t.Fatal(err)
	}
	if newChecks != 2 {
		t.Errorf("new minute checks = %d, want 2", newChecks)
	}
	for _, want := range []struct{ target string }{{"https://uncovered-b.example"}, {"https://uncovered-c.example"}} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM monitors WHERE project_id = 'proj_default' AND target = $1 AND interval_seconds = 60 AND domain_id IS NOT NULL`, want.target).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("minute check for %s = %d, want 1", want.target, n)
		}
	}
	var archivedChecks int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM monitors WHERE target = 'https://archived-d.example'`).Scan(&archivedChecks); err != nil {
		t.Fatal(err)
	}
	if archivedChecks != 0 {
		t.Errorf("archived domain got %d checks", archivedChecks)
	}
	var hostRules int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM metric_alert_rules WHERE project_id = 'proj_default' AND labels->>'kind' LIKE 'host_%'`).Scan(&hostRules); err != nil {
		t.Fatal(err)
	}
	if hostRules != 4 {
		t.Errorf("host alert rules = %d, want 4", hostRules)
	}
	var boardNames []string
	rows, err := pool.Query(ctx, `SELECT name FROM dashboards WHERE project_id = 'proj_default' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		boardNames = append(boardNames, name)
	}
	rows.Close()
	if strings.Join(boardNames, ",") != "Hosts,Sites" {
		t.Errorf("boards = %v, want Hosts,Sites", boardNames)
	}

	// Repeat press creates nothing and reports the same missing setup.
	w, body = ts.do(http.MethodPost, "/api/v1/setup/cover", `{}`, headers, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("repeat cover: status = %d body = %s", w.Code, w.Body.String())
	}
	created = body["created"].(map[string]any)
	existing := body["existing"].(map[string]any)
	if created["checks"] != float64(0) || created["hostAlertRules"] != float64(0) || created["notificationRules"] != float64(0) || created["boards"] != float64(0) {
		t.Errorf("repeat created = %#v, want all zero", created)
	}
	if existing["hostAlertRules"] != float64(4) || existing["boards"] != float64(2) {
		t.Errorf("repeat existing = %#v, want 4 host rules and 2 boards", existing)
	}
	if checks := body["checks"].([]any); len(checks) != 0 {
		t.Errorf("repeat checks = %#v, want none", checks)
	}

	// Partial state: an enabled email channel and configured SMTP wire one
	// down rule; repeating keeps exactly one.
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "Ops email", Kind: "email", Target: "ops@example.test", Events: []string{"down", "expiry", "change", "test"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	ts.engine = New(Deps{DB: pool, Store: st, SMTPURL: "smtp://user:pass@127.0.0.1:2525?from=alerts@example.test", PublicURL: "https://watch.example.test"})
	w, body = ts.do(http.MethodPost, "/api/v1/setup/cover", "", headers, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("cover with channel: status = %d body = %s", w.Code, w.Body.String())
	}
	created = body["created"].(map[string]any)
	if created["notificationRules"] != float64(1) || created["checks"] != float64(0) {
		t.Errorf("created with channel = %#v, want 1 notification rule and no new checks", created)
	}
	if body["smtpConfigured"] != true || body["notificationChannel"] != channel.ID {
		t.Errorf("smtpConfigured = %v channel = %v, want true and %s", body["smtpConfigured"], body["notificationChannel"], channel.ID)
	}
	if missing := body["missing"].([]any); len(missing) != 0 {
		t.Errorf("missing with channel and smtp = %#v, want empty", missing)
	}
	if rules := body["notificationRules"].([]any); len(rules) != 1 {
		t.Errorf("notificationRules = %#v, want one", rules)
	}

	w, body = ts.do(http.MethodPost, "/api/v1/setup/cover", "", headers, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("repeat cover with channel: status = %d body = %s", w.Code, w.Body.String())
	}
	created = body["created"].(map[string]any)
	existing = body["existing"].(map[string]any)
	if created["notificationRules"] != float64(0) || existing["notificationRules"] != float64(1) {
		t.Errorf("repeat with channel created=%#v existing=%#v, want 0 created and 1 existing", created, existing)
	}
	var notifRules int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notification_rules WHERE workspace_id = 'ws_default' AND event = 'down' AND channel_id = $1`, channel.ID).Scan(&notifRules); err != nil {
		t.Fatal(err)
	}
	if notifRules != 1 {
		t.Errorf("notification rules for channel = %d, want 1", notifRules)
	}

	// Each line can be unticked: a newly added domain is left alone when
	// watchSites is false and missing stays empty when notifications are off.
	if _, err := pool.Exec(ctx, `INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES ('dom_unticked', 'unticked-e.example', 'unticked-e.example', 'unticked-e.example', 'token-e', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/setup/cover", `{"watchSites":false,"hostRules":false,"notifications":false,"boards":false}`, headers, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("unticked cover: status = %d body = %s", w.Code, w.Body.String())
	}
	created = body["created"].(map[string]any)
	if created["checks"] != float64(0) || created["hostAlertRules"] != float64(0) || created["notificationRules"] != float64(0) || created["boards"] != float64(0) {
		t.Errorf("unticked created = %#v, want all zero", created)
	}
	if missing := body["missing"].([]any); len(missing) != 0 {
		t.Errorf("unticked missing = %#v, want empty", missing)
	}
	var unticked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM monitors WHERE target = 'https://unticked-e.example'`).Scan(&unticked); err != nil {
		t.Fatal(err)
	}
	if unticked != 0 {
		t.Errorf("unticked domain got %d checks, want 0", unticked)
	}
}

func TestCreateHostCreatesReadyBoards(t *testing.T) {
	_, _, ts, owner := newHostsIsolationServer(t)
	headers := hostsMutationHeaders(owner, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/hosts", `{"name":"ready-node"}`, headers, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create host: status = %d body = %s", w.Code, w.Body.String())
	}
	_ = body
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("list dashboards: status = %d body = %s", w.Code, w.Body.String())
	}
	names := map[string]bool{}
	for _, raw := range body["dashboards"].([]any) {
		board := raw.(map[string]any)
		names[board["name"].(string)] = true
	}
	// proj_default already has mon_a, so both ready boards appear on first host.
	if !names["Hosts"] || !names["Sites"] {
		t.Errorf("dashboards after host create = %v, want Hosts and Sites", names)
	}
	if names["Containers"] {
		t.Errorf("Containers board created without container data: %v", names)
	}
}

func TestChannelTestConfirmDelivery(t *testing.T) {
	pool, st, ts, owner := newTenancyIsolationServer(t)
	smtp := startFakeSMTP(t)
	ts.engine = New(Deps{
		DB: pool, Store: st, AllowPrivate: true, SMTPURL: "smtp://" + smtp.addr,
		SecretKey: "fixture-secret", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	write := hostsMutationHeaders(owner, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/notification-channels",
		`{"name":"Ops email","kind":"email","target":"ops@example.test","events":["down","test"]}`, write, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create channel: %d %s", w.Code, w.Body.String())
	}
	id := body["channel"].(map[string]any)["id"].(string)

	w, body = ts.do(http.MethodPost, "/api/v1/notification-channels/"+id+"/test", `{"confirm":true}`, write, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm test: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["ok"] != true || body["delivered"] != true || body["confirmed"] != true || body["channelId"] != id {
		t.Errorf("confirmed result = %#v, want delivered true", body)
	}
	smtp.mu.Lock()
	messages := append([]string(nil), smtp.messages...)
	smtp.mu.Unlock()
	if len(messages) != 1 || !strings.Contains(messages[0], "crowsnest test notification") {
		t.Errorf("smtp messages = %#v, want one test message", messages)
	}

	// Without SMTP configured the confirm path reports the failure instead of
	// claiming delivery.
	ts.engine = New(Deps{DB: pool, Store: st, AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	w, body = ts.do(http.MethodPost, "/api/v1/notification-channels/"+id+"/test", `{"confirm":true}`, write, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm without smtp: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["ok"] != false || body["delivered"] != false || body["confirmed"] != false {
		t.Errorf("no-smtp result = %#v, want delivered false", body)
	}
	if errMsg, _ := body["error"].(string); !strings.Contains(errMsg, "SMTP_URL is not configured") {
		t.Errorf("no-smtp error = %q", errMsg)
	}
}
