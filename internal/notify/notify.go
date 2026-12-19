// Package notify delivers the notification outbox. Email uses operator SMTP;
// webhooks use safenet and an HMAC signature. There is no hosted provider in
// the core path.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Sender struct {
	SMTPURL    string
	SecretKey  string
	HTTPClient *http.Client
}

type Channel struct {
	Kind   string
	Target string
	Config json.RawMessage
}

func New(smtpURL, secretKey string, client *http.Client) *Sender {
	return &Sender{SMTPURL: smtpURL, SecretKey: secretKey, HTTPClient: client}
}

func (s *Sender) Send(ctx context.Context, ch Channel, subject, body string, payload json.RawMessage) error {
	switch ch.Kind {
	case "email":
		if strings.TrimSpace(s.SMTPURL) == "" {
			return fmt.Errorf("SMTP_URL is not configured")
		}
		return s.sendEmail(ch.Target, subject, body)
	case "webhook":
		return s.sendWebhook(ctx, ch, subject, body, payload)
	default:
		return fmt.Errorf("unsupported notification channel kind %q", ch.Kind)
	}
}

func parseSMTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "smtp" && u.Scheme != "smtps" {
		return nil, fmt.Errorf("SMTP_URL scheme must be smtp:// or smtps://")
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("SMTP_URL has no host")
	}
	return u, nil
}

func smtpPort(u *url.URL) int {
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		return n
	}
	if u.Scheme == "smtps" {
		return 465
	}
	return 587
}

func (s *Sender) sendEmail(to, subject, body string) error {
	u, err := parseSMTPURL(s.SMTPURL)
	if err != nil {
		return err
	}
	host := u.Hostname()
	port := smtpPort(u)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var conn net.Conn
	if u.Scheme == "smtps" {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = net.DialTimeout("tcp", addr, 10*time.Second)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if u.Scheme == "smtp" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				return err
			}
		}
	}
	password, _ := u.User.Password()
	if u.User != nil && u.User.Username() != "" {
		if err := client.Auth(smtp.PlainAuth("", u.User.Username(), password, host)); err != nil {
			return err
		}
	}
	from := u.Query().Get("from")
	if from == "" {
		from = u.User.Username()
	}
	if from == "" {
		from = "crowsnest@localhost"
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	message := strings.Builder{}
	fmt.Fprintf(&message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", from, to, sanitizeHeader(subject), body)
	if _, err := io.WriteString(w, message.String()); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func sanitizeHeader(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, s)
}

type webhookConfig struct {
	Secret  string            `json:"secret"`
	Headers map[string]string `json:"headers"`
}

func (s *Sender) sendWebhook(ctx context.Context, ch Channel, subject, body string, payload json.RawMessage) error {
	if s.HTTPClient == nil {
		return fmt.Errorf("webhook HTTP client is not configured")
	}
	cfg := webhookConfig{}
	if len(ch.Config) > 0 {
		_ = json.Unmarshal(ch.Config, &cfg)
	}
	secret := cfg.Secret
	if secret == "" {
		secret = s.SecretKey
	}
	if secret == "" {
		return fmt.Errorf("webhook signing secret is not configured")
	}
	envelope, err := json.Marshal(map[string]any{
		"subject": subject,
		"body":    body,
		"payload": json.RawMessage(payload),
		"sentAt":  time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ch.Target, bytes.NewReader(envelope))
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(envelope)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "crowsnest-webhook/0.1")
	req.Header.Set("X-Crowsnest-Timestamp", timestamp)
	req.Header.Set("X-Crowsnest-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

type QuietHours struct {
	Enabled  bool   `json:"enabled"`
	Start    string `json:"start"` // HH:MM local time
	End      string `json:"end"`
	Timezone string `json:"timezone"`
}

func ParseQuietHours(raw json.RawMessage) QuietHours {
	var q QuietHours
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &q)
	}
	return q
}

// ValidateQuietHours rejects shapes the dispatcher would silently ignore.
func ValidateQuietHours(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var q QuietHours
	if err := decoder.Decode(&q); err != nil {
		return fmt.Errorf("quietHours accepts only enabled, start, end and timezone")
	}
	if !q.Enabled {
		return nil
	}
	if _, ok := minuteOfDay(q.Start); !ok {
		return fmt.Errorf("quietHours.start must be HH:MM")
	}
	if _, ok := minuteOfDay(q.End); !ok {
		return fmt.Errorf("quietHours.end must be HH:MM")
	}
	if q.Start == q.End {
		return fmt.Errorf("quietHours.start and quietHours.end must differ")
	}
	if q.Timezone != "" {
		if _, err := time.LoadLocation(q.Timezone); err != nil {
			return fmt.Errorf("quietHours.timezone is unknown")
		}
	}
	return nil
}

func minuteOfDay(s string) (int, bool) {
	hour, minute, ok := strings.Cut(s, ":")
	if !ok {
		return 0, false
	}
	h, err1 := strconv.Atoi(hour)
	m, err2 := strconv.Atoi(minute)
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// QuietDelay returns how long a notification should wait. Zero means send now.
func QuietDelay(raw json.RawMessage, now time.Time) time.Duration {
	q := ParseQuietHours(raw)
	if !q.Enabled {
		return 0
	}
	start, ok1 := minuteOfDay(q.Start)
	end, ok2 := minuteOfDay(q.End)
	if !ok1 || !ok2 || start == end {
		return 0
	}
	loc := time.Local
	if q.Timezone != "" {
		if loaded, err := time.LoadLocation(q.Timezone); err == nil {
			loc = loaded
		}
	}
	local := now.In(loc)
	minute := local.Hour()*60 + local.Minute()
	inWindow := false
	if start < end {
		inWindow = minute >= start && minute < end
	} else {
		inWindow = minute >= start || minute < end
	}
	if !inWindow {
		return 0
	}
	endTime := time.Date(local.Year(), local.Month(), local.Day(), end/60, end%60, 0, 0, loc)
	if !endTime.After(local) {
		endTime = endTime.Add(24 * time.Hour)
	}
	return endTime.Sub(local)
}
