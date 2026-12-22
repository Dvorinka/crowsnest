package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
)

type heraldConfig struct {
	APIKey  string   `json:"apiKey"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	Project string   `json:"project"`
}

func parseEmailAddress(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 320 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	_, err := mail.ParseAddress(s)
	return err == nil
}

// ValidateHeraldConfig validates a Herald notification channel configuration.
// API keys stay in channel config and are never echoed in error text.
func ValidateHeraldConfig(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return fmt.Errorf("herald channels need config.apiKey, config.from and config.to")
	}
	var cfg heraldConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("herald config must be a JSON object")
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return fmt.Errorf("herald channels need config.apiKey")
	}
	if len(apiKey) > 2048 {
		return fmt.Errorf("config.apiKey is not a valid Herald API key")
	}
	for i := 0; i < len(apiKey); i++ {
		if apiKey[i] < 33 || apiKey[i] > 126 {
			return fmt.Errorf("config.apiKey is not a valid Herald API key")
		}
	}
	if !parseEmailAddress(cfg.From) {
		return fmt.Errorf("config.from must be a valid email address")
	}
	if len(cfg.To) == 0 || len(cfg.To) > 50 {
		return fmt.Errorf("config.to must contain 1 to 50 email addresses")
	}
	for _, addr := range cfg.To {
		if !parseEmailAddress(addr) {
			return fmt.Errorf("config.to contains an invalid email address")
		}
	}
	project := strings.TrimSpace(cfg.Project)
	if len(project) > 120 || strings.ContainsAny(project, "\r\n") {
		return fmt.Errorf("config.project must be up to 120 characters without newlines")
	}
	return nil
}

func heraldEndpoint(target string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("herald target must be a clean http(s) origin URL")
	}
	return strings.TrimRight(u.String(), "/") + "/v1/emails", nil
}

func randomIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate Herald idempotency key: %w", err)
	}
	return "crowsnest-" + hex.EncodeToString(b[:]), nil
}

func (s *Sender) sendHerald(ctx context.Context, ch Channel, subject, body string) error {
	if s.HTTPClient == nil {
		return fmt.Errorf("herald HTTP client is not configured")
	}
	if err := ValidateHeraldConfig(ch.Config); err != nil {
		return err
	}
	var cfg heraldConfig
	if err := json.Unmarshal(ch.Config, &cfg); err != nil {
		return err
	}
	endpoint, err := heraldEndpoint(ch.Target)
	if err != nil {
		return err
	}
	htmlBody, err := renderEmailHTML(subject, body)
	if err != nil {
		return err
	}
	recipients := make([]string, len(cfg.To))
	for i, addr := range cfg.To {
		recipients[i] = strings.TrimSpace(addr)
	}
	envelope, err := json.Marshal(map[string]any{
		"from":    strings.TrimSpace(cfg.From),
		"to":      recipients,
		"subject": sanitizeHeader(subject),
		"text":    body,
		"html":    htmlBody,
	})
	if err != nil {
		return err
	}
	idempotencyKey := strings.TrimSpace(ch.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey, err = randomIdempotencyKey()
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(envelope))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "crowsnest-herald/0.1")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	req.Header.Set("Idempotency-Key", idempotencyKey)
	if project := strings.TrimSpace(cfg.Project); project != "" {
		req.Header.Set("Herald-Project", project)
	}
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("herald returned HTTP %d", resp.StatusCode)
	}
	return nil
}
