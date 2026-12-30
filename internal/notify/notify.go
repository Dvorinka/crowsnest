// Package notify delivers the notification outbox. Email uses operator SMTP;
// webhooks use safenet and an HMAC signature. There is no hosted provider in
// the core path.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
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
	Kind           string
	Target         string
	Config         json.RawMessage
	IdempotencyKey string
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
	case "matrix":
		return s.sendMatrix(ctx, ch, subject, body)
	case "herald":
		return s.sendHerald(ctx, ch, subject, body)
	case "mattermost":
		return s.sendTextWebhook(ctx, ch, subject, body, "mattermost")
	case "googlechat":
		return s.sendTextWebhook(ctx, ch, subject, body, "googlechat")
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
	message, err := buildEmailMessage(from, to, subject, body)
	if err != nil {
		_ = w.Close()
		return err
	}
	if _, err := io.WriteString(w, message); err != nil {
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
	Provider string            `json:"provider"`
	ChatID   string            `json:"chatId"`
	Token    string            `json:"token"`
	User     string            `json:"user"`
	Secret   string            `json:"secret"`
	Headers  map[string]string `json:"headers"`
}

// Providers are the payload shapes a webhook channel can speak. The empty
// provider is the generic signed envelope. Matrix and Web Push are not
// listed: both need a session/VAPID flow a plain POST cannot provide, so
// they stay on the generic webhook instead of pretending to be native.
var Providers = map[string]bool{
	"": true, "slack": true, "discord": true, "teams": true,
	"telegram": true, "ntfy": true, "gotify": true, "pushover": true,
}

// ValidateProviderConfig rejects shapes Send would silently misdeliver.
func ValidateProviderConfig(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var cfg webhookConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("config must be a JSON object")
	}
	if !Providers[strings.ToLower(cfg.Provider)] {
		return fmt.Errorf("unsupported webhook provider %q", cfg.Provider)
	}
	switch strings.ToLower(cfg.Provider) {
	case "telegram":
		if strings.TrimSpace(cfg.ChatID) == "" {
			return fmt.Errorf("telegram channels need config.chatId")
		}
	case "pushover":
		if strings.TrimSpace(cfg.Token) == "" || strings.TrimSpace(cfg.User) == "" {
			return fmt.Errorf("pushover channels need config.token and config.user")
		}
	}
	return nil
}

// shapeWebhook renders subject/body for the configured provider. The second
// return value is false for providers that do not take the signed envelope
// (ntfy plain text, pushover form posts).
func shapeWebhook(cfg webhookConfig, subject, body string, payload json.RawMessage) (data []byte, contentType string, headers map[string]string, signed bool, err error) {
	text := subject + "\n\n" + body
	switch strings.ToLower(cfg.Provider) {
	case "":
		envelope, err := json.Marshal(map[string]any{
			"subject": subject, "body": body, "payload": json.RawMessage(payload), "sentAt": time.Now().UTC(),
		})
		return envelope, "application/json", nil, true, err
	case "slack":
		data, err = json.Marshal(map[string]any{"text": text})
		return data, "application/json", nil, true, err
	case "discord":
		if len(text) > 2000 {
			text = text[:2000]
		}
		data, err = json.Marshal(map[string]any{"content": text})
		return data, "application/json", nil, true, err
	case "teams":
		data, err = json.Marshal(map[string]any{
			"@type": "MessageCard", "@context": "http://schema.org/extensions",
			"themeColor": "dc2626", "summary": subject,
			"sections": []map[string]any{{"activityTitle": subject, "text": body}},
		})
		return data, "application/json", nil, true, err
	case "telegram":
		data, err = json.Marshal(map[string]any{"chat_id": cfg.ChatID, "text": text})
		return data, "application/json", nil, true, err
	case "gotify":
		data, err = json.Marshal(map[string]any{"title": subject, "message": body, "priority": 5})
		return data, "application/json", nil, true, err
	case "ntfy":
		return []byte(text), "text/plain; charset=utf-8", map[string]string{"Title": subject, "Tags": "warning"}, false, nil
	case "pushover":
		form := url.Values{}
		form.Set("token", cfg.Token)
		form.Set("user", cfg.User)
		form.Set("title", subject)
		form.Set("message", body)
		return []byte(form.Encode()), "application/x-www-form-urlencoded", nil, false, nil
	default:
		return nil, "", nil, false, fmt.Errorf("unsupported webhook provider %q", cfg.Provider)
	}
}

func (s *Sender) sendWebhook(ctx context.Context, ch Channel, subject, body string, payload json.RawMessage) error {
	if s.HTTPClient == nil {
		return fmt.Errorf("webhook HTTP client is not configured")
	}
	cfg := webhookConfig{}
	if len(ch.Config) > 0 {
		_ = json.Unmarshal(ch.Config, &cfg)
	}
	envelope, contentType, extraHeaders, signed, err := shapeWebhook(cfg, subject, body, payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ch.Target, bytes.NewReader(envelope))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "crowsnest-webhook/0.1")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	if signed {
		secret := cfg.Secret
		if secret == "" {
			secret = s.SecretKey
		}
		if secret == "" {
			return fmt.Errorf("webhook signing secret is not configured")
		}
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(timestamp + "."))
		_, _ = mac.Write(envelope)
		req.Header.Set("X-Crowsnest-Timestamp", timestamp)
		req.Header.Set("X-Crowsnest-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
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

// sendTextWebhook posts the simple {"text": "..."} payload used by Mattermost
// incoming webhooks and Google Chat incoming webhooks. The operator-supplied
// URL goes through the configured safenet HTTP client.
func (s *Sender) sendTextWebhook(ctx context.Context, ch Channel, subject, body, label string) error {
	if s.HTTPClient == nil {
		return fmt.Errorf("%s HTTP client is not configured", label)
	}
	envelope, err := json.Marshal(map[string]string{"text": subject + "\n\n" + body})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ch.Target, bytes.NewReader(envelope))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "crowsnest-"+label+"/0.1")
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s webhook returned HTTP %d", label, resp.StatusCode)
	}
	return nil
}

type matrixConfig struct {
	RoomID      string `json:"roomId"`
	AccessToken string `json:"accessToken"`
}

// ValidateMatrixConfig rejects Matrix channels that cannot send. Room IDs
// (not aliases) are required because the send endpoint addresses the canonical
// room ID. Access tokens stay in channel config and are never put in errors.
func ValidateMatrixConfig(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return fmt.Errorf("matrix channels need config.roomId and config.accessToken")
	}
	var cfg matrixConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("matrix config must be a JSON object")
	}
	roomID := strings.TrimSpace(cfg.RoomID)
	token := strings.TrimSpace(cfg.AccessToken)
	if roomID == "" || token == "" {
		return fmt.Errorf("matrix channels need config.roomId and config.accessToken")
	}
	if !strings.HasPrefix(roomID, "!") || strings.ContainsAny(roomID, " \t\r\n") || len(roomID) > 255 {
		return fmt.Errorf("config.roomId must be a Matrix room ID such as !abc:example.org")
	}
	if len(token) > 2048 {
		return fmt.Errorf("config.accessToken is not a valid Matrix access token")
	}
	for i := 0; i < len(token); i++ {
		if token[i] < 33 || token[i] > 126 {
			return fmt.Errorf("config.accessToken is not a valid Matrix access token")
		}
	}
	return nil
}

// ValidateChannelConfig applies the config shape for the channel kind.
func ValidateChannelConfig(kind string, raw json.RawMessage) error {
	switch strings.ToLower(kind) {
	case "matrix":
		return ValidateMatrixConfig(raw)
	case "herald":
		return ValidateHeraldConfig(raw)
	case "webpush":
		return ValidateWebPushConfig(raw)
	case "mattermost", "googlechat":
		if len(raw) == 0 || string(raw) == "null" {
			return nil
		}
		var cfg map[string]any
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return fmt.Errorf("config must be a JSON object")
		}
		if len(cfg) > 0 {
			return fmt.Errorf("%s channels keep credentials in the webhook URL and need no config", strings.ToLower(kind))
		}
		return nil
	default:
		return ValidateProviderConfig(raw)
	}
}

func matrixTxnID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate Matrix transaction id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func matrixEndpoint(target, roomID string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("matrix target must be a clean http(s) homeserver URL")
	}
	txn, err := matrixTxnID()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(u.String(), "/") + "/_matrix/client/v3/rooms/" + url.PathEscape(roomID) + "/send/m.room.message/" + txn, nil
}

func (s *Sender) sendMatrix(ctx context.Context, ch Channel, subject, body string) error {
	if s.HTTPClient == nil {
		return fmt.Errorf("matrix HTTP client is not configured")
	}
	if err := ValidateMatrixConfig(ch.Config); err != nil {
		return err
	}
	var cfg matrixConfig
	if err := json.Unmarshal(ch.Config, &cfg); err != nil {
		return err
	}
	endpoint, err := matrixEndpoint(ch.Target, strings.TrimSpace(cfg.RoomID))
	if err != nil {
		return err
	}
	envelope, err := json.Marshal(map[string]string{
		"msgtype": "m.notice",
		"body":    subject + "\n\n" + body,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(envelope))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "crowsnest-matrix/0.1")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.AccessToken))
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("matrix homeserver returned HTTP %d", resp.StatusCode)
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
