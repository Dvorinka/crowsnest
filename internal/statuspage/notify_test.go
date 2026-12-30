package statuspage

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type testSMTP struct {
	addr     string
	mu       sync.Mutex
	messages []string
	rcpts    []string
}

func startTestSMTP(t *testing.T) *testSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &testSMTP{addr: ln.Addr().String()}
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

func (f *testSMTP) handle(conn net.Conn) {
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

func (f *testSMTP) snapshot() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.messages...), append([]string(nil), f.rcpts...)
}

func seedSubscriber(t *testing.T, st *store.Store, page store.StatusPage, email string) store.StatusPageSubscriber {
	t.Helper()
	sub, err := st.SubscribeStatusPage(context.Background(), page.ID, email, "", true)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	return sub
}

func TestNotifierEmailsSubscribersAndAuditsSkippedSMTP(t *testing.T) {
	pool := testdb.New(t)
	if _, err := pool.Exec(context.Background(), `UPDATE project_module SET enabled = true
		WHERE project_id = 'proj_default' AND module = 'status_pages'`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool).ForProject("proj_default").ForWorkspace("ws_default")
	ctx := context.Background()
	page, err := st.UpsertStatusPageSettings(ctx, "notify-demo", "Demo Status",
		json.RawMessage(`[{"name":"Web","monitorIds":["mon_notify_1"]}]`), "", "", false)
	if err != nil {
		t.Fatalf("upsert page: %v", err)
	}
	seedSubscriber(t, st, page, "alice@example.test")

	smtp := startTestSMTP(t)
	notifier := &Notifier{Store: st, SMTPURL: "smtp://" + smtp.addr, SecretKey: "secret", PublicURL: "https://status.example.test"}

	// Incident open sends one HTML+text email with an unsubscribe link.
	if err := notifier.NotifyIncident(ctx, "mon_notify_1", "inc_1", "incident_open", "Web is down", "Check failed"); err != nil {
		t.Fatalf("notify incident open: %v", err)
	}
	msgs, rcpts := smtp.snapshot()
	if len(msgs) != 1 || len(rcpts) != 1 || rcpts[0] != "alice@example.test" {
		t.Fatalf("messages=%d rcpts=%v", len(msgs), rcpts)
	}
	if !strings.Contains(msgs[0], "Incident - Web is down") || !strings.Contains(msgs[0], "Unsubscribe: https://status.example.test/api/v1/public/status/notify-demo/unsubscribe?token=") {
		t.Fatalf("incident email missing subject/unsubscribe: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "text/html") || !strings.Contains(msgs[0], "text/plain") {
		t.Fatalf("email should contain HTML and plain text parts: %s", msgs[0])
	}

	// Duplicate incident open still records an audit row (no duplicate suppression at notify layer).
	var delivered, skipped int
	if err := pool.QueryRow(ctx, `SELECT delivered, skipped FROM status_page_notifications
		WHERE status_page_id = $1 AND kind = 'incident_open' AND subject_id = 'inc_1'`, page.ID).Scan(&delivered, &skipped); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if delivered != 1 || skipped != 0 {
		t.Fatalf("audit delivered=%d skipped=%d, want 1/0", delivered, skipped)
	}

	// Resolution also emails.
	if err := notifier.NotifyIncident(ctx, "mon_notify_1", "inc_1", "incident_resolve", "Web is down", "Recovered"); err != nil {
		t.Fatalf("notify resolve: %v", err)
	}
	msgs, _ = smtp.snapshot()
	if len(msgs) != 2 || !strings.Contains(msgs[1], "Resolved - Web is down") {
		t.Fatalf("resolve email missing: %v", msgs)
	}

	// Maintenance start and end email.
	window := store.MaintenanceWindow{ID: "mnt_1", Title: "DB upgrade", MonitorID: strPtr("mon_notify_1")}
	start := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	end := start.Add(time.Hour)
	if err := notifier.NotifyMaintenance(ctx, window, "start", start, end); err != nil {
		t.Fatalf("notify maintenance start: %v", err)
	}
	if err := notifier.NotifyMaintenance(ctx, window, "end", start, end); err != nil {
		t.Fatalf("notify maintenance end: %v", err)
	}
	msgs, _ = smtp.snapshot()
	if len(msgs) != 4 || !strings.Contains(msgs[2], "Maintenance started - DB upgrade") || !strings.Contains(msgs[3], "Maintenance ended - DB upgrade") {
		t.Fatalf("maintenance emails missing: %d %v", len(msgs), msgs)
	}

	// Without SMTP, delivery is skipped silently with an audit count.
	noMail := &Notifier{Store: st, SMTPURL: "", SecretKey: "secret", PublicURL: "https://status.example.test"}
	if err := noMail.NotifyIncident(ctx, "mon_notify_1", "inc_2", "incident_update", "Web is down", "Still looking"); err != nil {
		t.Fatalf("notify without smtp: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT delivered, skipped FROM status_page_notifications
		WHERE status_page_id = $1 AND kind = 'incident_update' AND subject_id = 'inc_2'`, page.ID).Scan(&delivered, &skipped); err != nil {
		t.Fatalf("read skipped audit: %v", err)
	}
	if delivered != 0 || skipped != 1 {
		t.Fatalf("no-SMTP audit delivered=%d skipped=%d, want 0/1", delivered, skipped)
	}
	msgs, _ = smtp.snapshot()
	if len(msgs) != 4 {
		t.Fatalf("no-SMTP notifier sent %d messages, want 4", len(msgs))
	}

	// Disabled module suppresses all subscriber email.
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false
		WHERE project_id = 'proj_default' AND module = 'status_pages'`); err != nil {
		t.Fatal(err)
	}
	if err := notifier.NotifyIncident(ctx, "mon_notify_1", "inc_3", "incident_open", "Ignored", "Disabled module"); err != nil {
		t.Fatalf("disabled module notify: %v", err)
	}
	msgs, _ = smtp.snapshot()
	if len(msgs) != 4 {
		t.Fatalf("disabled module sent %d messages, want 0 new", len(msgs)-4)
	}
}

func strPtr(v string) *string { return &v }
