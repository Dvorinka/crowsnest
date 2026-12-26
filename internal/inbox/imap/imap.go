// Package imap is a small IMAP4rev1 poller for the optional Inbox email
// intake. It only supports login over TLS (or explicit plain imap:// for
// local fixtures), listing unseen messages and marking them seen after the
// caller has durably ingested them.
package imap

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Config is the parsed IMAP connection URL.
type Config struct {
	Host     string
	Port     string
	Username string
	Password string
	Mailbox  string
	UseTLS   bool
}

// ParseURL parses imaps://user:pass@host[:port]/mailbox or an explicit
// imap:// URL for local test fixtures. The mailbox defaults to INBOX.
func ParseURL(raw string) (Config, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Config{}, errors.New("IMAP URL is empty")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Config{}, fmt.Errorf("parse IMAP URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "imaps" && scheme != "imap" {
		return Config{}, errors.New("IMAP URL scheme must be imaps:// or imap://")
	}
	host := u.Hostname()
	if host == "" {
		return Config{}, errors.New("IMAP URL has no host")
	}
	port := u.Port()
	if port == "" {
		if scheme == "imaps" {
			port = "993"
		} else {
			port = "143"
		}
	}
	user := ""
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	if user == "" || pass == "" {
		return Config{}, errors.New("IMAP URL needs a username and password")
	}
	mailbox := strings.TrimPrefix(u.Path, "/")
	if mailbox == "" {
		mailbox = "INBOX"
	}
	return Config{Host: host, Port: port, Username: user, Password: pass, Mailbox: mailbox, UseTLS: scheme == "imaps"}, nil
}

// Message is one parsed unseen email message.
type Message struct {
	UID         string
	From        string
	To          []string
	Subject     string
	MessageID   string
	InReplyTo   string
	References  []string
	Body        string
	OccurredAt  time.Time
	RawToHeader []string
}

type client struct {
	conn net.Conn
	r    *bufio.Reader
	tag  int
}

func (c *client) nextTag() string {
	c.tag++
	return fmt.Sprintf("A%04d", c.tag)
}

func (c *client) write(format string, args ...any) error {
	_, err := fmt.Fprintf(c.conn, format+"\r\n", args...)
	return err
}

// command sends one command and reads until the tagged completion response.
// It returns all untagged response lines and any literal payloads in order.
func (c *client) command(format string, args ...any) ([]string, [][]byte, error) {
	tag := c.nextTag()
	if err := c.write(tag+" "+format, args...); err != nil {
		return nil, nil, err
	}
	var lines []string
	var literals [][]byte
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return nil, nil, err
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(trimmed, tag+" ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, tag+" "))
			if strings.HasPrefix(strings.ToUpper(rest), "NO") || strings.HasPrefix(strings.ToUpper(rest), "BAD") {
				return lines, literals, fmt.Errorf("IMAP command failed: %s", rest)
			}
			return lines, literals, nil
		}
		// Literal count at the end of the line: {123}
		if n := trailingLiteral(trimmed); n >= 0 {
			buf := make([]byte, n)
			if _, err := io.ReadFull(c.r, buf); err != nil {
				return nil, nil, err
			}
			lines = append(lines, trimmed)
			literals = append(literals, buf)
			continue
		}
		lines = append(lines, trimmed)
	}
}

func trailingLiteral(line string) int {
	if !strings.HasSuffix(line, "}") {
		return -1
	}
	open := strings.LastIndex(line, "{")
	if open < 0 {
		return -1
	}
	n, err := strconv.Atoi(line[open+1 : len(line)-1])
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func quoteIMAP(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// FetchUnseen logs in, selects the configured mailbox, fetches up to max
// unseen messages without marking them seen, and logs out.
func FetchUnseen(ctx context.Context, cfg Config, max int) ([]Message, error) {
	if max <= 0 || max > 200 {
		max = 50
	}
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	var conn net.Conn
	var err error
	if cfg.UseTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	c := &client{conn: conn, r: bufio.NewReader(conn)}
	greeting, err := c.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(greeting)), "* OK") {
		return nil, fmt.Errorf("IMAP greeting: %s", strings.TrimSpace(greeting))
	}
	// Capability check for LOGIN; some servers require it before login. A
	// continuation/untagged response is fine; command() reads to the tag.
	if _, _, err := c.command("LOGIN %s %s", quoteIMAP(cfg.Username), quoteIMAP(cfg.Password)); err != nil {
		return nil, err
	}
	defer func() { _, _, _ = c.command("LOGOUT") }()
	if _, _, err := c.command("SELECT %s", quoteIMAP(cfg.Mailbox)); err != nil {
		return nil, err
	}
	lines, _, err := c.command("UID SEARCH UNSEEN")
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, line := range lines {
		if strings.HasPrefix(strings.ToUpper(line), "* SEARCH") {
			fields := strings.Fields(line)
			if len(fields) > 2 {
				uids = append(uids, fields[2:]...)
			}
		}
	}
	if len(uids) > max {
		uids = uids[:max]
	}
	out := make([]Message, 0, len(uids))
	for _, uid := range uids {
		if _, err := strconv.ParseUint(uid, 10, 64); err != nil {
			continue
		}
		_, literals, err := c.command("UID FETCH %s BODY.PEEK[]", uid)
		if err != nil {
			return out, err
		}
		if len(literals) == 0 {
			continue
		}
		msg, perr := parseMessage(uid, literals[0])
		if perr != nil {
			// A malformed message is still advanced past by the caller only
			// when marked seen; keep it in the list with an empty body so the
			// caller can decide.
			msg = Message{UID: uid}
		}
		out = append(out, msg)
	}
	return out, nil
}

// MarkSeen stores \Seen on one UID after durable ingestion.
func MarkSeen(ctx context.Context, cfg Config, uid string) error {
	if _, err := strconv.ParseUint(uid, 10, 64); err != nil {
		return errors.New("invalid IMAP UID")
	}
	conn, c, err := dial(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, _, err := c.command("LOGIN %s %s", quoteIMAP(cfg.Username), quoteIMAP(cfg.Password)); err != nil {
		return err
	}
	defer func() { _, _, _ = c.command("LOGOUT") }()
	if _, _, err := c.command("SELECT %s", quoteIMAP(cfg.Mailbox)); err != nil {
		return err
	}
	_, _, err = c.command("UID STORE %s +FLAGS.SILENT (\\Seen)", uid)
	return err
}

func dial(ctx context.Context, cfg Config) (net.Conn, *client, error) {
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	var conn net.Conn
	var err error
	if cfg.UseTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(deadline)
	c := &client{conn: conn, r: bufio.NewReader(conn)}
	greeting, err := c.r.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(greeting)), "* OK") {
		conn.Close()
		return nil, nil, fmt.Errorf("IMAP greeting: %s", strings.TrimSpace(greeting))
	}
	return conn, c, nil
}

func parseMessage(uid string, raw []byte) (Message, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Message{}, err
	}
	dec := new(mime.WordDecoder)
	decodeHeader := func(key string) string {
		v := msg.Header.Get(key)
		if v == "" {
			return ""
		}
		if decoded, derr := dec.DecodeHeader(v); derr == nil {
			return decoded
		}
		return v
	}
	out := Message{
		UID:       uid,
		Subject:   strings.TrimSpace(decodeHeader("Subject")),
		MessageID: strings.TrimSpace(msg.Header.Get("Message-Id")),
		InReplyTo: strings.TrimSpace(msg.Header.Get("In-Reply-To")),
	}
	if from, err := mail.ParseAddress(msg.Header.Get("From")); err == nil {
		out.From = from.Address
	} else {
		out.From = strings.TrimSpace(msg.Header.Get("From"))
	}
	for _, header := range []string{"To", "Delivered-To", "X-Original-To"} {
		if raw := msg.Header.Get(header); raw != "" {
			if addrs, err := mail.ParseAddressList(raw); err == nil {
				for _, a := range addrs {
					out.To = append(out.To, strings.ToLower(a.Address))
				}
			}
		}
	}
	for _, ref := range strings.Fields(msg.Header.Get("References")) {
		if len(ref) <= 300 {
			out.References = append(out.References, ref)
		}
	}
	if date := msg.Header.Get("Date"); date != "" {
		if t, err := mail.ParseDate(date); err == nil {
			out.OccurredAt = t.UTC()
		}
	}
	body, err := readTextBody(msg)
	if err != nil {
		return Message{}, err
	}
	out.Body = strings.TrimSpace(body)
	sort.Strings(out.To)
	return out, nil
}

func readTextBody(msg *mail.Message) (string, error) {
	ctype := msg.Header.Get("Content-Type")
	if ctype == "" {
		ctype = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		mediaType = "text/plain"
		params = map[string]string{}
	}
	reader := decodeTransfer(msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(reader, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", err
			}
			header := textproto.MIMEHeader(part.Header)
			partType := strings.ToLower(header.Get("Content-Type"))
			if strings.HasPrefix(partType, "text/plain") || partType == "" {
				b, err := io.ReadAll(io.LimitReader(decodeTransfer(header.Get("Content-Transfer-Encoding"), part), 1<<20))
				if err != nil {
					return "", err
				}
				return string(b), nil
			}
		}
		return "", nil
	}
	b, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeTransfer(encoding string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, r)
	default:
		return r
	}
}
