package imap

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestParseURL(t *testing.T) {
	cfg, err := ParseURL("imaps://user:pass@mail.example.test/INBOX")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseTLS || cfg.Host != "mail.example.test" || cfg.Port != "993" || cfg.Username != "user" || cfg.Password != "pass" || cfg.Mailbox != "INBOX" {
		t.Fatalf("cfg = %+v", cfg)
	}
	cfg, err = ParseURL("imap://user:p%40ss@127.0.0.1:1143/Support")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseTLS || cfg.Port != "1143" || cfg.Password != "p@ss" || cfg.Mailbox != "Support" {
		t.Fatalf("cfg = %+v", cfg)
	}
	for _, bad := range []string{"", "http://u:p@h", "imaps://h", "imaps://user@h", "imaps://user:pass@/INBOX"} {
		if _, err := ParseURL(bad); err == nil {
			t.Fatalf("ParseURL(%q) accepted", bad)
		}
	}
}

func TestParseMessageMultipartAndReferences(t *testing.T) {
	raw := "From: Alice Example <alice@example.test>\r\n" +
		"To: inbox-abc@inbox.crowsnest.local\r\n" +
		"Subject: =?UTF-8?B?SGVscCBib28=?=\r\n" +
		"Message-ID: <m1@example.test>\r\n" +
		"In-Reply-To: <m0@example.test>\r\n" +
		"References: <m0@example.test> <m-1@example.test>\r\n" +
		"Date: Fri, 25 Dec 2026 10:00:00 +0000\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=xyz\r\n\r\n" +
		"--xyz\r\nContent-Type: text/html\r\n\r\n<b>html</b>\r\n" +
		"--xyz\r\nContent-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString([]byte("Plain body https://shop.example/checkout")) + "\r\n--xyz--\r\n"
	msg, err := parseMessage("42", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.From != "alice@example.test" || msg.Subject != "Help boo" || msg.MessageID != "<m1@example.test>" ||
		msg.InReplyTo != "<m0@example.test>" || len(msg.References) != 2 ||
		!strings.Contains(msg.Body, "https://shop.example/checkout") || len(msg.To) != 1 || msg.To[0] != "inbox-abc@inbox.crowsnest.local" {
		t.Fatalf("msg = %+v", msg)
	}
	if msg.OccurredAt.IsZero() || msg.OccurredAt.Year() != 2026 {
		t.Fatalf("occurredAt = %s", msg.OccurredAt)
	}
}

func TestFetchUnseenAndMarkSeen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	raw := "From: Bob <bob@example.test>\r\nTo: inbox-abc@inbox.crowsnest.local\r\nSubject: Hello\r\nMessage-ID: <m9@example.test>\r\n\r\nBody text\r\n"
	seen := make(chan string, 4)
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
					case "LOGIN":
						fmt.Fprintf(conn, "%s OK logged in\r\n", tag)
					case "SELECT":
						fmt.Fprintf(conn, "%s OK [READ-WRITE] selected\r\n", tag)
					case "UID":
						if strings.HasPrefix(strings.ToUpper(line), strings.ToUpper(tag)+" UID SEARCH") {
							fmt.Fprintf(conn, "* SEARCH 9\r\n%s OK search done\r\n", tag)
						} else if strings.Contains(strings.ToUpper(line), "FETCH") {
							fmt.Fprintf(conn, "* 1 FETCH (UID 9 BODY[] {%d}\r\n%s)\r\n%s OK fetch done\r\n", len(raw), raw, tag)
						} else if strings.Contains(strings.ToUpper(line), "STORE") {
							seen <- line
							fmt.Fprintf(conn, "%s OK stored\r\n", tag)
						} else {
							fmt.Fprintf(conn, "%s OK\r\n", tag)
						}
					case "LOGOUT":
						fmt.Fprintf(conn, "* BYE bye\r\n%s OK logout\r\n", tag)
						return
					default:
						fmt.Fprintf(conn, "%s OK\r\n", tag)
					}
				}
			}(conn)
		}
	}()
	cfg := Config{Host: "127.0.0.1", Port: fmt.Sprint(ln.Addr().(*net.TCPAddr).Port), Username: "u", Password: "p", Mailbox: "INBOX"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	msgs, err := FetchUnseen(ctx, cfg, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].UID != "9" || msgs[0].Subject != "Hello" || !strings.Contains(msgs[0].Body, "Body text") {
		t.Fatalf("msgs = %+v", msgs)
	}
	if err := MarkSeen(ctx, cfg, "9"); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-seen:
		if !strings.Contains(line, "UID STORE 9 +FLAGS") || !strings.Contains(line, `\Seen`) {
			t.Fatalf("store line = %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no UID STORE received")
	}
	if err := MarkSeen(ctx, cfg, "bad"); err == nil {
		t.Fatal("bad UID accepted")
	}
}
