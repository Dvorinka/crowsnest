// Package events turns event payloads from PostHog, Segment and crowsnest's own
// HTTP API into one shape. Any property is accepted; nothing here knows what
// an app measures. Parsing is pure so every protocol is tested without a database.
package events

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits. A batch over MaxBatch or a body over MaxBody is refused whole (413);
// a single bad event is dropped and counted, so one bug in an app does not lose the rest.
const (
	MaxBatch      = 2000
	MaxBody       = 10 << 20 // decompressed
	MaxEventBytes = 64 << 10 // properties of one event, as JSON
	MaxProps      = 500      // top-level properties per event
	MaxNameLen    = 200
	MaxKeyLen     = 200
	MaxIDLen      = 200
	// Clocks drift; a timestamp further ahead than this is replaced by the receive time.
	MaxFutureSkew = time.Hour
)

var (
	ErrEmpty    = errors.New("the payload has no events")
	ErrTooMany  = fmt.Errorf("a batch holds at most %d events", MaxBatch)
	ErrTooLarge = fmt.Errorf("the body is over %d MB after decompression", MaxBody>>20)
	ErrFormat   = errors.New("send JSON, gzip-compressed JSON, or the PostHog form encoding")
)

// Event is one thing that happened in an app, with whatever properties it carries.
type Event struct {
	// DedupeID makes retries safe: PostHog uuid, Segment messageId or the native id.
	DedupeID   string
	Name       string
	Time       time.Time
	DistinctID string
	Props      map[string]any
}

// Result of parsing a payload: the events that passed, how many were dropped and
// the first reason, and the key found inside the payload (PostHog and Segment carry it there).
type Result struct {
	Events  []Event
	Dropped int
	Reason  string
	Key     string
}

func (r *Result) drop(reason string) {
	r.Dropped++
	if r.Reason == "" {
		r.Reason = reason
	}
}

// Decode reads a request body: plain JSON, gzip (Content-Encoding or PostHog's
// ?compression=gzip-js), base64 (?compression=base64) or PostHog's form
// encoding (data=<base64 JSON>). It never reads more than MaxBody bytes.
func Decode(body io.Reader, contentType, contentEncoding string, query url.Values) ([]byte, error) {
	r := io.LimitReader(body, MaxBody+1)
	compression := query.Get("compression")
	if strings.EqualFold(contentEncoding, "gzip") || compression == "gzip-js" || compression == "gzip" {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, ErrFormat
		}
		defer func() { _ = zr.Close() }()
		r = io.LimitReader(zr, MaxBody+1)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, ErrFormat
	}
	if len(raw) > MaxBody {
		return nil, ErrTooLarge
	}
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		form, err := url.ParseQuery(string(raw))
		if err != nil || form.Get("data") == "" {
			return nil, ErrFormat
		}
		raw = []byte(form.Get("data"))
		compression = "base64"
	}
	if compression == "base64" {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return nil, ErrFormat
		}
		raw = decoded
	}
	if compression == "lz64" {
		return nil, ErrFormat // legacy posthog-js; current versions send gzip-js
	}
	return raw, nil
}

// PostHog parses /batch, /capture, /e and /i/v0/e bodies: {api_key, batch:[...]},
// a single {api_key, event, properties}, or a JSON array of events with
// properties.token, as posthog-js sends it.
func PostHog(raw []byte, now time.Time) (Result, error) {
	var res Result
	type phEvent struct {
		Event      string         `json:"event"`
		Properties map[string]any `json:"properties"`
		Timestamp  string         `json:"timestamp"`
		UUID       string         `json:"uuid"`
		DistinctID any            `json:"distinct_id"`
		APIKey     string         `json:"api_key"`
		Token      string         `json:"token"`
	}
	var items []phEvent
	raw = bytes.TrimSpace(raw)
	switch {
	case len(raw) == 0:
		return res, ErrEmpty
	case raw[0] == '[':
		if err := json.Unmarshal(raw, &items); err != nil {
			return res, ErrFormat
		}
	default:
		var envelope struct {
			phEvent
			Batch []phEvent `json:"batch"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return res, ErrFormat
		}
		res.Key = first(envelope.APIKey, envelope.Token)
		switch {
		case envelope.Batch != nil:
			items = envelope.Batch
		default:
			items = []phEvent{envelope.phEvent}
		}
	}
	if len(items) == 0 {
		return res, ErrEmpty
	}
	if len(items) > MaxBatch {
		return res, ErrTooMany
	}
	for _, it := range items {
		props := it.Properties
		if props == nil {
			props = map[string]any{}
		}
		if res.Key == "" {
			res.Key = first(it.APIKey, it.Token, str(props["token"]))
		}
		delete(props, "token") // the write key never lands in storage
		distinct := first(str(it.DistinctID), str(props["distinct_id"]), str(props["$device_id"]))
		delete(props, "distinct_id")
		ev, reason := normalize(it.UUID, it.Event, it.Timestamp, distinct, props, now)
		if reason != "" {
			res.drop(reason)
			continue
		}
		res.Events = append(res.Events, ev)
	}
	return res, nil
}

// Segment parses the Tracking API: /v1/batch {batch:[...]} or one message on
// /v1/track, /v1/page, /v1/screen, /v1/identify, /v1/group, /v1/alias.
// typeHint is the message type taken from the path for single-message calls.
func Segment(raw []byte, typeHint string, now time.Time) (Result, error) {
	var res Result
	type segMessage struct {
		Type        string         `json:"type"`
		Event       string         `json:"event"`
		Name        string         `json:"name"`
		Properties  map[string]any `json:"properties"`
		Traits      map[string]any `json:"traits"`
		Context     map[string]any `json:"context"`
		Timestamp   string         `json:"timestamp"`
		SentAt      string         `json:"sentAt"`
		MessageID   string         `json:"messageId"`
		UserID      any            `json:"userId"`
		AnonymousID any            `json:"anonymousId"`
		GroupID     any            `json:"groupId"`
		WriteKey    string         `json:"writeKey"`
	}
	var envelope struct {
		segMessage
		Batch []segMessage `json:"batch"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &envelope); err != nil {
		return res, ErrFormat
	}
	res.Key = envelope.WriteKey
	items := envelope.Batch
	if items == nil {
		items = []segMessage{envelope.segMessage}
	}
	if len(items) == 0 {
		return res, ErrEmpty
	}
	if len(items) > MaxBatch {
		return res, ErrTooMany
	}
	for _, m := range items {
		if res.Key == "" {
			res.Key = m.WriteKey
		}
		kind := strings.ToLower(first(m.Type, typeHint, "track"))
		props := map[string]any{}
		for k, v := range m.Properties {
			props[k] = v
		}
		var name string
		switch kind {
		case "track":
			name = m.Event
		case "page":
			name = "Page viewed"
			if m.Name != "" {
				props["name"] = m.Name
			}
		case "screen":
			name = "Screen viewed"
			if m.Name != "" {
				props["name"] = m.Name
			}
		case "identify", "group", "alias":
			name = strings.ToUpper(kind[:1]) + kind[1:]
			if m.Traits != nil {
				props["traits"] = m.Traits
			}
			if g := str(m.GroupID); g != "" {
				props["groupId"] = g
			}
		default:
			res.drop("unknown Segment message type " + kind)
			continue
		}
		if m.Context != nil {
			props["context"] = m.Context
		}
		ev, reason := normalize(m.MessageID, name, first(m.Timestamp, m.SentAt), first(str(m.UserID), str(m.AnonymousID)), props, now)
		if reason != "" {
			res.drop(reason)
			continue
		}
		res.Events = append(res.Events, ev)
	}
	return res, nil
}

// Native parses crowsnest's own format: {events:[{name, time, distinctId, id, properties}]}
// or one such event on its own.
func Native(raw []byte, now time.Time) (Result, error) {
	var res Result
	type nativeEvent struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		Time       string         `json:"time"`
		DistinctID any            `json:"distinctId"`
		Properties map[string]any `json:"properties"`
	}
	var envelope struct {
		nativeEvent
		Events []nativeEvent `json:"events"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &envelope); err != nil {
		return res, ErrFormat
	}
	items := envelope.Events
	if items == nil {
		items = []nativeEvent{envelope.nativeEvent}
	}
	if len(items) == 0 {
		return res, ErrEmpty
	}
	if len(items) > MaxBatch {
		return res, ErrTooMany
	}
	for _, it := range items {
		props := it.Properties
		if props == nil {
			props = map[string]any{}
		}
		ev, reason := normalize(it.ID, it.Name, it.Time, str(it.DistinctID), props, now)
		if reason != "" {
			res.drop(reason)
			continue
		}
		res.Events = append(res.Events, ev)
	}
	return res, nil
}

func normalize(id, name, ts, distinct string, props map[string]any, now time.Time) (Event, string) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return Event{}, "an event has no name"
	case utf8.RuneCountInString(name) > MaxNameLen:
		return Event{}, fmt.Sprintf("an event name is over %d characters", MaxNameLen)
	case !utf8.ValidString(name) || strings.ContainsRune(name, 0):
		return Event{}, "an event name is not valid UTF-8"
	case len(props) > MaxProps:
		return Event{}, fmt.Sprintf("an event has more than %d properties", MaxProps)
	}
	for k := range props {
		if k == "" || utf8.RuneCountInString(k) > MaxKeyLen || strings.ContainsRune(k, 0) {
			return Event{}, fmt.Sprintf("a property name is empty or over %d characters", MaxKeyLen)
		}
	}
	encoded, err := json.Marshal(props)
	if err != nil {
		return Event{}, "properties are not valid JSON"
	}
	if len(encoded) > MaxEventBytes {
		return Event{}, fmt.Sprintf("an event's properties are over %d KB", MaxEventBytes>>10)
	}
	if bytes.Contains(encoded, []byte(`\u0000`)) {
		return Event{}, "properties contain a NUL character, which Postgres cannot store"
	}
	at := now
	if ts != "" {
		parsed, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			return Event{}, "a timestamp is not RFC 3339"
		}
		if !parsed.After(now.Add(MaxFutureSkew)) {
			at = parsed
		}
	}
	if len(id) > MaxIDLen {
		id = id[:MaxIDLen]
	}
	if len(distinct) > MaxIDLen {
		distinct = distinct[:MaxIDLen]
	}
	return Event{DedupeID: id, Name: name, Time: at.UTC(), DistinctID: distinct, Props: props}, ""
}

func first(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// str renders an id that SDKs send as a string or a number.
func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", t), "0"), ".")
	case json.Number:
		return t.String()
	default:
		return ""
	}
}
