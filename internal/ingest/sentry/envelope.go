// Package sentry decodes Sentry envelope and legacy store payloads from the
// public Sentry ingestion protocol. It holds no HTTP or storage policy.
package sentry

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// Protocol body limits shared with the receiver.
	MaxCompressedBody   = 20 << 20
	MaxDecompressedBody = 100 << 20
	maxEnvelopeItems    = 100
	maxItemHeaderBytes  = 64 << 10
)

var ErrMalformed = errors.New("malformed sentry envelope")

type EnvelopeHeader struct {
	EventID string          `json:"event_id,omitempty"`
	SentAt  json.RawMessage `json:"sent_at,omitempty"`
	DSN     string          `json:"dsn,omitempty"`
}

type ItemHeader struct {
	Type           string `json:"type"`
	Length         *int   `json:"length,omitempty"`
	ContentType    string `json:"content_type,omitempty"`
	Filename       string `json:"filename,omitempty"`
	AttachmentType string `json:"attachment_type,omitempty"`
	Encoding       string `json:"encoding,omitempty"`
}

type Item struct {
	Header  ItemHeader
	Payload []byte
}

type Envelope struct {
	Header EnvelopeHeader
	Items  []Item
}

// ParseEnvelope splits a Sentry envelope body into its header and items.
// Length-prefixed payloads are read verbatim; otherwise an item payload ends
// at the next newline. Trailing newlines between items are tolerated.
func ParseEnvelope(body []byte) (*Envelope, error) {
	if len(body) == 0 {
		return nil, fmt.Errorf("%w: empty body", ErrMalformed)
	}
	pos := 0
	headerLine, next, err := readLine(body, pos)
	if err != nil {
		return nil, err
	}
	pos = next
	var header EnvelopeHeader
	if len(bytes.TrimSpace(headerLine)) == 0 {
		return nil, fmt.Errorf("%w: missing header", ErrMalformed)
	}
	if err := json.Unmarshal(headerLine, &header); err != nil {
		return nil, fmt.Errorf("%w: header is not json", ErrMalformed)
	}
	env := &Envelope{Header: header}
	for pos < len(body) {
		// Skip blank lines between items.
		if body[pos] == '\n' || body[pos] == '\r' {
			pos++
			continue
		}
		if len(env.Items) >= maxEnvelopeItems {
			return nil, fmt.Errorf("%w: too many items", ErrMalformed)
		}
		itemHeaderLine, afterHeader, err := readLine(body, pos)
		if err != nil {
			return nil, err
		}
		pos = afterHeader
		if len(itemHeaderLine) > maxItemHeaderBytes {
			return nil, fmt.Errorf("%w: item header too large", ErrMalformed)
		}
		var ih ItemHeader
		if err := json.Unmarshal(itemHeaderLine, &ih); err != nil || strings.TrimSpace(ih.Type) == "" {
			return nil, fmt.Errorf("%w: invalid item header", ErrMalformed)
		}
		var payload []byte
		if ih.Length != nil {
			if *ih.Length < 0 || *ih.Length > len(body)-pos {
				return nil, fmt.Errorf("%w: item length out of range", ErrMalformed)
			}
			payload = body[pos : pos+*ih.Length]
			pos += *ih.Length
			// Optional separator newline after a length-prefixed payload.
			if pos < len(body) && body[pos] == '\n' {
				pos++
			} else if pos < len(body) && body[pos] == '\r' {
				pos++
				if pos < len(body) && body[pos] == '\n' {
					pos++
				}
			}
		} else {
			var line []byte
			line, next, err = readLine(body, pos)
			if err != nil {
				return nil, err
			}
			payload = line
			pos = next
		}
		env.Items = append(env.Items, Item{Header: ih, Payload: payload})
	}
	return env, nil
}

func readLine(body []byte, pos int) ([]byte, int, error) {
	if pos >= len(body) {
		return nil, pos, fmt.Errorf("%w: unexpected end", ErrMalformed)
	}
	idx := bytes.IndexByte(body[pos:], '\n')
	if idx < 0 {
		line := bytes.TrimSuffix(body[pos:], []byte("\r"))
		return line, len(body), nil
	}
	line := body[pos : pos+idx]
	line = bytes.TrimSuffix(line, []byte("\r"))
	return line, pos + idx + 1, nil
}

// ItemDisposition says whether the receiver accepts an item type or drops it
// as unsupported while still returning 200.
type ItemDisposition int

const (
	ItemAccepted ItemDisposition = iota
	ItemUnsupported
)

var acceptedItemTypes = map[string]bool{
	"event":         true,
	"transaction":   true,
	"attachment":    true,
	"session":       true,
	"sessions":      true,
	"client_report": true,
	"check_in":      true,
	"user_report":   true,
	"feedback":      true,
	"log":           true,
}

func ClassifyItem(itemType string) ItemDisposition {
	if acceptedItemTypes[strings.ToLower(strings.TrimSpace(itemType))] {
		return ItemAccepted
	}
	return ItemUnsupported
}

// EnvelopeEventID returns the envelope header event ID, falling back to the
// first event item's event_id, then to a new random ID.
func EnvelopeEventID(env *Envelope) string {
	if id := NormalizeEventID(env.Header.EventID); id != "" {
		return id
	}
	for _, item := range env.Items {
		if strings.EqualFold(item.Header.Type, "event") {
			var body struct {
				EventID string `json:"event_id"`
			}
			if json.Unmarshal(item.Payload, &body) == nil {
				if id := NormalizeEventID(body.EventID); id != "" {
					return id
				}
			}
			break
		}
	}
	return NewEventID()
}

// NormalizeEventID accepts 32-hex IDs or dashed UUIDs and returns lowercase
// 32-hex text, or "" when the input is not an event ID.
func NormalizeEventID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, "-", "")
	if len(raw) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return ""
	}
	return raw
}

func NewEventID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// DSNKey extracts the public key from a Sentry DSN URL
// (https://<public_key>@<host>/<dsn_project_id>).
func ParseDSN(dsn string) (publicKey, projectID string, err error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return "", "", errors.New("empty dsn")
	}
	at := strings.Index(dsn, "@")
	if at <= 0 {
		return "", "", errors.New("dsn has no public key")
	}
	scheme := strings.Index(dsn, "://")
	keyStart := 0
	if scheme >= 0 {
		keyStart = scheme + 3
	}
	if keyStart >= at {
		return "", "", errors.New("dsn has no public key")
	}
	publicKey = dsn[keyStart:at]
	if publicKey == "" {
		return "", "", errors.New("dsn has no public key")
	}
	rest := dsn[at+1:]
	slash := strings.IndexByte(rest, '/')
	if slash < 0 || slash == len(rest)-1 {
		return "", "", errors.New("dsn has no project id")
	}
	projectID = strings.Trim(rest[slash+1:], "/")
	if projectID == "" || strings.ContainsAny(projectID, "/?#") {
		return "", "", errors.New("dsn has an invalid project id")
	}
	return publicKey, projectID, nil
}

// KeyFromSentryAuth parses a standard X-Sentry-Auth header value of the form
// "Sentry sentry_version=7, sentry_key=abc, sentry_client=..."
func KeyFromSentryAuth(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	header = strings.TrimPrefix(header, "Sentry ")
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "sentry_key") {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}
