package work

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type fakeInboxSMTP struct {
	mu       sync.Mutex
	messages []string
	rcpts    []string
	addr     string
}

func startFakeInboxSMTP(t *testing.T) *fakeInboxSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeInboxSMTP{addr: ln.Addr().String()}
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

func (f *fakeInboxSMTP) handle(conn net.Conn) {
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

func (f *fakeInboxSMTP) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.messages)
}

func inboxJob(t *testing.T, kind string, payload map[string]any) jobs.Job {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return jobs.Job{Kind: kind, Payload: raw, WorkspaceID: store.DefaultWorkspaceID}
}

func TestInboxWatchMissesDedupesAndAlerts(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{"alertOnMiss":true}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true, settings=EXCLUDED.settings`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "ops", Kind: "email", Target: "ops@example.test", Events: []string{"down"}, Enabled: true, Config: json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateReplyTarget(ctx, "Default", "normal", 30, 600, nil, true); err != nil {
		t.Fatal(err)
	}
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Help", Body: "Need help", Email: "alice@example.test", ExternalID: "alice",
		OccurredAt: time.Now().UTC().Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	job := inboxJob(t, "inbox.watch", map[string]any{"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID})
	if err := deps.inboxWatch(ctx, job); err != nil {
		t.Fatal(err)
	}
	var notices, notifications int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox_miss_notices WHERE conversation_id = $1`, conv.ID).Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if notices != 1 || notifications != 1 {
		t.Fatalf("first watch notices=%d notifications=%d, want 1/1", notices, notifications)
	}
	if err := deps.inboxWatch(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if notifications != 1 {
		t.Fatalf("retry watch duplicated alert: notifications=%d", notifications)
	}
}

func TestInboxOutboxRetrySendsFailedOnce(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true, settings=EXCLUDED.settings`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	smtp := startFakeInboxSMTP(t)
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "email", Subject: "Broken", Body: "Please fix", Email: "bob@example.test", ExternalID: "bob",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, outbox, _, err := st.AddInboxMessage(ctx, conv.ID, "member", "", "Agent", "We are on it", nil, "reply-1")
	if err != nil {
		t.Fatal(err)
	}
	if outbox.ID == "" {
		t.Fatal("missing outbox row")
	}
	if _, err := st.MarkInboxOutbox(ctx, outbox.ID, "failed", "smtp temporary failure"); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st, SMTPURL: "smtp://" + smtp.addr, SecretKey: "fixture-secret"}
	job := inboxJob(t, "inbox.outbox.retry", map[string]any{"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID})
	if err := deps.inboxOutboxRetry(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := deps.inboxOutboxRetry(ctx, job); err != nil {
		t.Fatal(err)
	}
	if smtp.count() != 1 {
		t.Fatalf("smtp sent %d, want 1", smtp.count())
	}
	loaded, err := st.GetInboxOutboxItem(ctx, outbox.ID)
	if err != nil || loaded.Status != "sent" || loaded.Attempts != 2 {
		t.Fatalf("outbox = %+v, err=%v", loaded, err)
	}
}

func TestInboxAutoreplySendsPreparedReplyOnce(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{"autoSendPreparedReply":true}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true, settings=EXCLUDED.settings`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	smtp := startFakeInboxSMTP(t)
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "email", Subject: "Crash", Body: "App crashed", Email: "carol@example.test", ExternalID: "carol",
	})
	if err != nil {
		t.Fatal(err)
	}
	issue, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(),
		Level: "error", Message: "boom", GroupKey: "exc:boom", GroupingVersion: 1, Title: "boom",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, release := "resolved", "5.3.2"
	if _, err := st.UpdateIssue(ctx, issue.ID, store.IssueUpdate{Status: &resolved, ResolvedInRelease: &release}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LinkConversation(ctx, conv.ID, &issue.ID, false, nil, false); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st, SMTPURL: "smtp://" + smtp.addr, SecretKey: "fixture-secret"}
	job := inboxJob(t, "inbox.autoreply", map[string]any{"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID})
	if err := deps.inboxAutoreply(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := deps.inboxAutoreply(ctx, job); err != nil {
		t.Fatal(err)
	}
	if smtp.count() != 1 {
		t.Fatalf("auto reply sent %d emails, want 1", smtp.count())
	}
	updated, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range updated.Messages {
		if strings.Contains(m.Body, "Fixed in 5.3.2") && strings.HasPrefix(m.ChannelMessageID, "auto:") {
			found = true
		}
	}
	if !found {
		t.Fatalf("auto reply message not stored: %+v", updated.Messages)
	}
}

func TestInboxNotifyAssigneeOnceAndRouteIdempotent(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true, settings=EXCLUDED.settings`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_inbox', 'agent@example.test', 'Agent', 'x', 'viewer');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_default', 'usr_inbox', 'admin');
		INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_inbox2', 'agent2@example.test', 'Agent Two', 'x', 'viewer');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_default', 'usr_inbox2', 'admin');`); err != nil {
		t.Fatal(err)
	}
	smtp := startFakeInboxSMTP(t)
	if _, err := st.CreateRoutingRule(ctx, "Team", 0, json.RawMessage(`{"keyword":"team"}`), json.RawMessage(`{"type":"assign_team","value":"support"}`), true); err != nil {
		t.Fatal(err)
	}
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Team issue", Body: "team please help", Email: "dave@example.test", ExternalID: "dave",
	})
	if err != nil {
		t.Fatal(err)
	}
	if conv.AssigneeUserID == nil || *conv.AssigneeUserID == "" {
		t.Fatalf("route did not assign: %+v", conv)
	}
	original := *conv.AssigneeUserID
	deps := Deps{Store: st, SMTPURL: "smtp://" + smtp.addr, SecretKey: "fixture-secret"}
	job := inboxJob(t, "inbox.route", map[string]any{"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID, "conversation_id": conv.ID})
	if err := deps.inboxRoute(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := deps.inboxRoute(ctx, job); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetConversation(ctx, conv.ID)
	if err != nil || after.AssigneeUserID == nil || *after.AssigneeUserID != original {
		t.Fatalf("route retry reassigned from %s to %+v (err=%v)", original, after.AssigneeUserID, err)
	}
	notifyJob := inboxJob(t, "inbox.notify", map[string]any{"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID, "conversation_id": conv.ID})
	if err := deps.inboxNotify(ctx, notifyJob); err != nil {
		t.Fatal(err)
	}
	if err := deps.inboxNotify(ctx, notifyJob); err != nil {
		t.Fatal(err)
	}
	if smtp.count() != 1 {
		t.Fatalf("notify sent %d emails, want 1", smtp.count())
	}
	if err := deps.inboxIdentify(ctx, inboxJob(t, "inbox.identify", map[string]any{"project_id": store.DefaultProjectID, "conversation_id": conv.ID})); err != nil {
		t.Fatal(err)
	}
	if err := deps.inboxContext(ctx, inboxJob(t, "inbox.context", map[string]any{"project_id": store.DefaultProjectID, "conversation_id": conv.ID})); err != nil {
		t.Fatal(err)
	}
}

func TestInboxRelinkFindsIncidentFromStoredContext(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true, settings=EXCLUDED.settings`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	mon, err := st.CreateMonitor(ctx, store.Monitor{Name: "Shop", Type: "http", Target: "https://shop.example/health", IntervalSeconds: 60, TimeoutSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO incidents (id, project_id, monitor_id, title, state) VALUES ('inc_inbox', $1, $2, 'Shop down', 'open')`, store.DefaultProjectID, mon.ID); err != nil {
		t.Fatal(err)
	}
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Checkout", Body: "Checkout is broken", Email: "erin@example.test", ExternalID: "erin",
	})
	if err != nil {
		t.Fatal(err)
	}
	updatedCtx, _ := json.Marshal(map[string]any{"url": "https://shop.example/checkout", "sessionId": "s-1"})
	if _, err := pool.Exec(ctx, `UPDATE conversations SET context = $2::jsonb WHERE id = $1`, conv.ID, string(updatedCtx)); err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st}
	if err := deps.inboxLink(ctx, inboxJob(t, "inbox.link", map[string]any{"project_id": store.DefaultProjectID, "conversation_id": conv.ID})); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LinkedIncidentID == nil || *loaded.LinkedIncidentID != "inc_inbox" {
		t.Fatalf("incident link = %v, want inc_inbox", loaded.LinkedIncidentID)
	}
	if err := deps.inboxLink(ctx, inboxJob(t, "inbox.link", map[string]any{"project_id": store.DefaultProjectID, "conversation_id": conv.ID})); err != nil {
		t.Fatal(err)
	}
}

func TestInboxIMAPPollIngestsAndMarksSeen(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'inbox',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled=true`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	addr, _, err := st.CreateOrRotateInboxAddress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	markSeen := 0
	raw := fmt.Sprintf("From: Imap User <imap@example.test>\r\nTo: %s\r\nSubject: IMAP help\r\nMessage-ID: <imap-1@example.test>\r\n\r\nCheckout broke https://shop.example/cart\r\n", addr.Address)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				fmt.Fprint(conn, "* OK fake ready\r\n")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					fields := strings.Fields(line)
					if len(fields) < 2 {
						continue
					}
					tag, cmd := fields[0], strings.ToUpper(fields[1])
					switch cmd {
					case "LOGIN", "SELECT":
						fmt.Fprintf(conn, "%s OK\r\n", tag)
					case "UID":
						upper := strings.ToUpper(line)
						if strings.Contains(upper, "SEARCH") {
							fmt.Fprintf(conn, "* SEARCH 11\r\n%s OK\r\n", tag)
						} else if strings.Contains(upper, "FETCH") {
							fmt.Fprintf(conn, "* 1 FETCH (UID 11 BODY[] {%d}\r\n%s)\r\n%s OK\r\n", len(raw), raw, tag)
						} else if strings.Contains(upper, "STORE") {
							mu.Lock()
							markSeen++
							mu.Unlock()
							fmt.Fprintf(conn, "%s OK\r\n", tag)
						} else {
							fmt.Fprintf(conn, "%s OK\r\n", tag)
						}
					case "LOGOUT":
						fmt.Fprintf(conn, "* BYE\r\n%s OK\r\n", tag)
						return
					default:
						fmt.Fprintf(conn, "%s OK\r\n", tag)
					}
				}
			}(conn)
		}
	}()
	deps := Deps{Store: st, InboxIMAPURL: "imap://user:pass@" + ln.Addr().String() + "/INBOX"}
	if err := deps.inboxIMAPPoll(ctx, jobs.Job{Kind: "inbox.imap.poll", Payload: json.RawMessage(`{}`), WorkspaceID: store.DefaultWorkspaceID}); err != nil {
		t.Fatal(err)
	}
	convs, err := st.ListConversations(ctx, "", "", "", "", 10)
	if err != nil || len(convs) != 1 || convs[0].Subject != "IMAP help" {
		t.Fatalf("conversations = %+v, err=%v", convs, err)
	}
	mu.Lock()
	marked := markSeen
	mu.Unlock()
	if marked != 1 {
		t.Fatalf("markSeen called %d times, want 1", marked)
	}
	// Re-delivering the same message is deduplicated by Message-ID.
	if err := deps.inboxIMAPPoll(ctx, jobs.Job{Kind: "inbox.imap.poll", Payload: json.RawMessage(`{}`), WorkspaceID: store.DefaultWorkspaceID}); err != nil {
		t.Fatal(err)
	}
	convs, _ = st.ListConversations(ctx, "", "", "", "", 10)
	if len(convs) != 1 {
		t.Fatalf("duplicate IMAP delivery created more conversations: %d", len(convs))
	}
}
