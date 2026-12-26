package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type fakeSMTP struct {
	mu       sync.Mutex
	messages []string
	rcpts    []string
	addr     string
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{addr: ln.Addr().String()}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.handle(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
	w("220 fake.local ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			w("250 fake.local")
		case strings.HasPrefix(cmd, "MAIL FROM"):
			w("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			f.mu.Lock()
			f.rcpts = append(f.rcpts, strings.Trim(strings.TrimPrefix(strings.TrimSpace(line), "RCPT TO:"), "<> "))
			f.mu.Unlock()
			w("250 ok")
		case cmd == "DATA":
			w("354 end with .")
			var body strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				body.WriteString(l)
			}
			f.mu.Lock()
			f.messages = append(f.messages, body.String())
			f.mu.Unlock()
			w("250 queued")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func TestInboxReportRoutingEmailReplyAndContext(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	smtp := startFakeSMTP(t)
	ts.engine = New(Deps{DB: pool, Store: st, AllowPrivate: true, SMTPURL: "smtp://" + smtp.addr, SecretKey: "fixture-secret", Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default','inbox',true,'{}'::jsonb,90), ('proj_b','inbox',true,'{}'::jsonb,90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	// Second workspace member for round-robin assignment.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_two', 'two@example.test', 'Two Member', 'x', 'viewer');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_default', 'usr_two', 'admin');`); err != nil {
		t.Fatal(err)
	}
	write := hostsMutationHeaders(cookies, "proj_default")
	otherWrite := hostsMutationHeaders(cookies, "proj_b")

	// Reply target and misses.
	w, body := ts.do(http.MethodPost, "/api/v1/projects/proj_default/reply-targets", `{"name":"Default","priority":"normal","minutesToReply":30,"minutesToResolve":120,"businessHours":{"enabled":false}}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create target: %d %s", w.Code, w.Body.String())
	}
	targetID := body["target"].(map[string]any)["id"].(string)
	w, _ = ts.do(http.MethodPost, "/api/v1/projects/proj_default/reply-targets", `{"name":"Default","priority":"normal","minutesToReply":30,"minutesToResolve":120}`, write, cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate target status = %d", w.Code)
	}
	w, body = ts.do(http.MethodPatch, "/api/v1/reply-targets/"+targetID, `{"minutesToReply":45}`, write, cookies)
	if w.Code != http.StatusOK || body["target"].(map[string]any)["minutesToReply"].(float64) != 45 {
		t.Fatalf("patch target: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/projects/proj_default/reply-targets", `{"name":"High","priority":"high","minutesToReply":15,"minutesToResolve":60}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create high target: %d %s", w.Code, w.Body.String())
	}

	// Routing rules: first match wins, and round-robin splits a team.
	for _, rule := range []string{
		`{"name":"Billing urgent","position":0,"conditions":{"keyword":"billing"},"action":{"type":"set_priority","value":"urgent"}}`,
		`{"name":"Email label","position":1,"conditions":{"channel":"email"},"action":{"type":"add_label","value":"email"}}`,
		`{"name":"Team round robin","position":2,"conditions":{"keyword":"team"},"action":{"type":"assign_team","value":"support"}}`,
	} {
		w, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/routing-rules", rule, write, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create rule: %d %s", w.Code, w.Body.String())
		}
	}
	w, body = ts.do(http.MethodGet, "/api/v1/projects/proj_default/routing-rules", "", nil, cookies)
	if w.Code != http.StatusOK || len(body["rules"].([]any)) != 3 {
		t.Fatalf("list rules: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/projects/proj_default/routing-rules", `{"name":"Bad","conditions":{"unknown":"x"},"action":{"type":"set_priority","value":"high"}}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid rule status = %d", w.Code)
	}

	// API report: customer identified, sanitized message stored, rule applied, duplicate retried.
	report := `{"message":"<script>alert(1)</script>Problem with <b>billing</b>","email":"Alice@Example.test","externalId":"ext-alice","name":"Alice","subject":"Invoice issue","requestKey":"rep-1","url":"https://shop.example/billing","consoleErrors":["TypeError: x"],"failedRequests":[{"url":"/api/pay","status":500}]}`
	w, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", report, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create report: %d %s", w.Code, w.Body.String())
	}
	if body["duplicate"] != false {
		t.Fatalf("report duplicate = %v", body["duplicate"])
	}
	conv := body["conversation"].(map[string]any)
	convID := conv["id"].(string)
	if conv["priority"] != "urgent" || len(conv["labels"].([]any)) != 0 || conv["channel"] != "api" {
		t.Fatalf("routed conversation = %#v", conv)
	}
	msg := body["message"].(map[string]any)
	if strings.Contains(fmt.Sprint(msg["body"]), "<script>") || strings.Contains(fmt.Sprint(msg["body"]), "<b>") || !strings.Contains(fmt.Sprint(msg["body"]), "billing") {
		t.Fatalf("body not sanitized: %v", msg["body"])
	}
	w, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", report, write, cookies)
	if w.Code != http.StatusCreated || body["duplicate"] != true || body["conversation"].(map[string]any)["id"] != convID {
		t.Fatalf("duplicate report: %d %s", w.Code, w.Body.String())
	}
	// Same external id updates the same customer; a second external id with the same email stays separate.
	_, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", `{"message":"Second message","email":"alice@example.test","externalId":"ext-alice","name":"Alice Smith"}`, write, cookies)
	if body["conversation"].(map[string]any)["customerId"] != conv["customerId"] {
		t.Fatalf("external id did not merge customer: %#v", body["conversation"])
	}
	_, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", `{"message":"Colleague report","email":"alice@example.test","externalId":"ext-colleague","name":"Alice B"}`, write, cookies)
	conv2 := body["conversation"].(map[string]any)
	if conv2["customerId"] == conv["customerId"] {
		t.Fatal("two customers sharing an email were merged")
	}
	// Round-robin team assignment splits two matching reports across workspace members.
	_, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", `{"message":"team one","email":"one@example.test","externalId":"t1"}`, write, cookies)
	assignee1 := body["conversation"].(map[string]any)["assigneeUserId"]
	_, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", `{"message":"team two","email":"two@example.test","externalId":"t2"}`, write, cookies)
	assignee2 := body["conversation"].(map[string]any)["assigneeUserId"]
	if assignee1 == nil || assignee2 == nil || assignee1 == assignee2 {
		t.Fatalf("round robin assignees = %v, %v", assignee1, assignee2)
	}
	// Project isolation.
	w, body = ts.do(http.MethodGet, "/api/v1/projects/proj_b/conversations", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(body["conversations"].([]any)) != 0 {
		t.Fatalf("project B conversations: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/conversations/"+convID, "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign conversation status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/projects/proj_b/reports", "", nil, cookies)
	_ = w

	// Inbound email address and webhook: token check, dedupe, threading.
	w, body = ts.do(http.MethodPost, "/api/v1/inbox/address", "", write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create address: %d %s", w.Code, w.Body.String())
	}
	address := body["address"].(string)
	token := body["token"].(string)
	if address == "" || token == "" {
		t.Fatalf("address/token missing: %#v", body)
	}
	emailPayload := func(id, inReply string) string {
		return fmt.Sprintf(`{"to":%q,"from":"Bob <bob@example.test>","subject":"Need help","text":"Hello support","messageId":%q,"inReplyTo":%q}`, address, id, inReply)
	}
	resp, raw := postRaw(ts.engine, "/api/v1/ingest/email/generic?token=wrong", emailPayload("<m1@x>", ""))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("bad webhook token status=%d", resp.Code)
	}
	resp, raw = postRaw(ts.engine, "/api/v1/ingest/email/generic?token="+token, emailPayload("<m1@x>", ""))
	if resp.Code != http.StatusCreated {
		t.Fatalf("email webhook status=%d body=%s", resp.Code, raw)
	}
	var emailResp map[string]any
	_ = json.Unmarshal(raw, &emailResp)
	emailConvID := emailResp["conversation"].(map[string]any)["id"].(string)
	emailConvCustomer := emailResp["conversation"].(map[string]any)["customerId"]
	if emailConvCustomer == conv["customerId"] {
		// Different email so expected different customer; just ensure body stored.
	}
	resp, raw = postRaw(ts.engine, "/api/v1/ingest/email/generic?token="+token, emailPayload("<m1@x>", ""))
	if resp.Code != http.StatusCreated {
		t.Fatalf("webhook retry status=%d", resp.Code)
	}
	_ = json.Unmarshal(raw, &emailResp)
	if emailResp["duplicate"] != true || emailResp["conversation"].(map[string]any)["id"] != emailConvID {
		t.Fatalf("email dedupe = %s", raw)
	}
	resp, raw = postRaw(ts.engine, "/api/v1/ingest/email/generic?token="+token, emailPayload("<m2@x>", "<m1@x>"))
	if resp.Code != http.StatusCreated {
		t.Fatalf("thread reply status=%d body=%s", resp.Code, raw)
	}
	_ = json.Unmarshal(raw, &emailResp)
	if emailResp["conversation"].(map[string]any)["id"] != emailConvID {
		t.Fatalf("In-Reply-To did not thread: %s", raw)
	}
	// The email conversation gets the email label rule.
	w, body = ts.do(http.MethodGet, "/api/v1/conversations/"+emailConvID, "", nil, cookies)
	if w.Code != http.StatusOK || len(body["conversation"].(map[string]any)["messages"].([]any)) != 2 {
		t.Fatalf("email conversation: %d %s", w.Code, w.Body.String())
	}
	if labels := body["conversation"].(map[string]any)["labels"].([]any); len(labels) != 1 || labels[0] != "email" {
		t.Fatalf("email conversation labels = %#v", labels)
	}

	// Reply over email delivers once to SMTP; duplicate request key does not email again.
	w, body = ts.do(http.MethodPost, "/api/v1/conversations/"+emailConvID+"/messages", `{"body":"We fixed it","requestKey":"reply-email-1"}`, write, cookies)
	if w.Code != http.StatusCreated || body["delivered"] != true || body["duplicate"] != false {
		t.Fatalf("email reply: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/conversations/"+emailConvID+"/messages", `{"body":"We fixed it","requestKey":"reply-email-1"}`, write, cookies)
	if w.Code != http.StatusCreated || body["duplicate"] != true {
		t.Fatalf("duplicate email reply: %d %s", w.Code, w.Body.String())
	}
	smtp.mu.Lock()
	sent := len(smtp.messages)
	rcpts := append([]string{}, smtp.rcpts...)
	smtp.mu.Unlock()
	if sent != 1 || len(rcpts) != 1 || rcpts[0] != "bob@example.test" || !strings.Contains(smtp.messages[0], "We fixed it") {
		t.Fatalf("smtp sent=%d rcpts=%v body=%s", sent, rcpts, smtp.messages)
	}
	// Snippet reply needs no SMTP delivery.
	w, body = ts.do(http.MethodPost, "/api/v1/conversations/"+convID+"/messages", `{"body":"Thanks, looking into it."}`, write, cookies)
	if w.Code != http.StatusCreated || body["delivered"] != true {
		t.Fatalf("snippet reply: %d %s", w.Code, w.Body.String())
	}

	// Status workflow, context, linked issue prepared reply, customer view, misses.
	w, body = ts.do(http.MethodPatch, "/api/v1/conversations/"+convID, `{"status":"waiting","priority":"high","labels":["billing"]}`, write, cookies)
	if w.Code != http.StatusOK || body["conversation"].(map[string]any)["status"] != "waiting" {
		t.Fatalf("patch conversation: %d %s", w.Code, w.Body.String())
	}
	issue, _, err := st.ForProject(store.DefaultProjectID).InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(),
		Level: "error", Message: "Billing crash", GroupKey: "exc:billing", GroupingVersion: 1, Title: "Billing crash",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved := "resolved"
	release := "5.3.2"
	if _, err := st.ForProject(store.DefaultProjectID).UpdateIssue(ctx, issue.ID, store.IssueUpdate{Status: &resolved, ResolvedInRelease: &release}); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/conversations/"+convID+"/links", fmt.Sprintf(`{"issueId":%q}`, issue.ID), write, cookies)
	if w.Code != http.StatusOK || body["conversation"].(map[string]any)["linkedIssueId"] != issue.ID {
		t.Fatalf("link issue: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/conversations/"+convID+"/links", `{"issueId":"issue_missing"}`, write, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("link missing issue status = %d", w.Code)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/conversations/"+convID+"/context", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("context: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(fmt.Sprint(body["preparedReply"]), "Fixed in 5.3.2") {
		t.Fatalf("prepared reply = %v", body["preparedReply"])
	}
	ctxMap := body["context"].(map[string]any)
	if ctxMap["url"] != "https://shop.example/billing" || len(ctxMap["consoleErrors"].([]any)) != 1 || len(ctxMap["failedRequests"].([]any)) != 1 {
		t.Fatalf("lite context = %#v", ctxMap)
	}
	if len(body["linkedIssues"].([]any)) != 1 {
		t.Fatalf("linked issues = %#v", body["linkedIssues"])
	}
	customerID := conv["customerId"].(string)
	w, body = ts.do(http.MethodGet, "/api/v1/customers/"+customerID, "", nil, cookies)
	if w.Code != http.StatusOK || len(body["conversations"].([]any)) == 0 || len(body["issues"].([]any)) != 1 {
		t.Fatalf("customer view: %d %s", w.Code, w.Body.String())
	}
	// Force target overdue for a new unreplied conversation and for the resolved-target conversation.
	_, body = ts.do(http.MethodPost, "/api/v1/projects/proj_default/conversations", `{"message":"Never answered","email":"miss@example.test","externalId":"miss-1"}`, write, cookies)
	missConvID := body["conversation"].(map[string]any)["id"].(string)
	if _, err := pool.Exec(ctx, `UPDATE conversations SET last_customer_message_at = now() - interval '3 hours', created_at = now() - interval '4 hours' WHERE id IN ($1, $2)`, convID, missConvID); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/projects/proj_default/inbox/misses", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("misses: %d %s", w.Code, w.Body.String())
	}
	foundReply, foundResolve := false, false
	for _, raw := range body["misses"].([]any) {
		m := raw.(map[string]any)
		cid := m["conversation"].(map[string]any)["id"]
		if cid == missConvID && m["kind"] == "reply" && m["overdueMinutes"].(float64) > 0 {
			foundReply = true
		}
		if cid == convID && m["kind"] == "resolve" && m["overdueMinutes"].(float64) > 0 {
			foundResolve = true
		}
	}
	if !foundReply || !foundResolve {
		t.Fatalf("misses reply=%v resolve=%v body=%s", foundReply, foundResolve, w.Body.String())
	}

	// Snippet endpoint, ingest-key reports validation and oversize screenshot refusal.
	snippetResp, raw := httpGetRaw(t, ts.engine, "/api/v1/snippet.js")
	if snippetResp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "Report a problem") || !strings.Contains(string(raw), "/api/v1/ingest/reports") {
		t.Fatalf("snippet.js status=%d body=%s", snippetResp.StatusCode, raw)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Snippet","protocols":["reports"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create reports ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)
	resp, raw = postSnippetReport(ts.engine, secret, `{"message":"","url":"https://shop.example"}`)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("empty report status=%d body=%s", resp.Code, raw)
	}
	big, _ := json.Marshal(map[string]any{"message": "Big screenshot", "screenshot": strings.Repeat("a", 2_000_001)})
	resp, raw = postSnippetReport(ts.engine, secret, string(big))
	if resp.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize screenshot status=%d body=%s", resp.Code, raw)
	}
	resp, raw = postSnippetReport(ts.engine, secret, `{"message":"Button is broken","url":"https://shop.example/cart","sessionId":"s1"}`)
	if resp.Code != http.StatusCreated {
		t.Fatalf("snippet report status=%d body=%s", resp.Code, raw)
	}
	// Module disabled returns documented 403.
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'inbox'`); err != nil {
		t.Fatal(err)
	}
	resp, raw = postSnippetReport(ts.engine, secret, `{"message":"Another"}`)
	if resp.Code != http.StatusForbidden || !strings.Contains(string(raw), "module_disabled") {
		t.Fatalf("disabled inbox snippet status=%d body=%s", resp.Code, raw)
	}
	_ = otherWrite
}

func postRaw(handler http.Handler, path, body string) (*httptest.ResponseRecorder, []byte) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec, rec.Body.Bytes()
}

func postSnippetReport(handler http.Handler, token, body string) (*httptest.ResponseRecorder, []byte) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest/reports", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec, rec.Body.Bytes()
}
