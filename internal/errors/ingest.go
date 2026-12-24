package errors

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// EventFromPayload scrubs and normalises one Sentry event JSON payload into
// the store input written by the errors drain worker. Secrets are removed
// before the event leaves this function, so the worker never persists raw
// credentials. fallbackID supplies the envelope event_id when the event body
// omits it.
func EventFromPayload(raw []byte, eventID string, receivedAt time.Time, cfg ScrubConfig) (store.ErrorEventInput, error) {
	scrubbed, err := ScrubJSON(raw, cfg)
	if err != nil {
		return store.ErrorEventInput{}, fmt.Errorf("decode error event: %w", err)
	}
	var event map[string]any
	if err := json.Unmarshal(scrubbed, &event); err != nil {
		return store.ErrorEventInput{}, fmt.Errorf("decode scrubbed error event: %w", err)
	}
	id := normalizeEventID(stringField(event, "event_id"))
	if id == "" {
		id = normalizeEventID(eventID)
	}
	if id == "" {
		return store.ErrorEventInput{}, store.ErrInvalid
	}
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	occurred := ParseEventTime(event["timestamp"])
	if occurred.IsZero() {
		occurred = receivedAt.UTC()
	}
	key, _ := GroupKey(event)
	title := IssueTitle(event)
	culprit := eventCulprit(event)
	stack := exceptionStacktrace(event)
	breadcrumbs, _ := json.Marshal(arrayOrEmpty(event["breadcrumbs"], "values"))
	if rawBreadcrumbs, ok := event["breadcrumbs"]; ok {
		if b, err := json.Marshal(rawBreadcrumbs); err == nil {
			breadcrumbs = b
		}
	}
	tags, _ := json.Marshal(tagsFromEvent(event))
	request, _ := json.Marshal(defaultObject(event["request"]))
	userCtx, _ := json.Marshal(defaultObject(event["user"]))
	sdk, _ := json.Marshal(defaultObject(event["sdk"]))
	level := strings.ToLower(stringField(event, "level"))
	if level == "" {
		level = "error"
	}
	release, environment := ReleaseFromEvent(event)
	return store.ErrorEventInput{
		EventID: id, GroupKey: key, GroupingVersion: GroupingVersion, Title: title, Culprit: culprit,
		Level: level, Platform: stringField(event, "platform"), Transaction: stringField(event, "transaction"),
		Message: eventMessage(event), ExceptionType: exceptionType(event), ExceptionValue: exceptionValue(event),
		Release: release, Environment: environment, DistinctID: eventDistinctID(event),
		OccurredAt: occurred, ReceivedAt: receivedAt.UTC(),
		Stacktrace: json.RawMessage(stack), Breadcrumbs: json.RawMessage(breadcrumbs),
		Tags: json.RawMessage(tags), Request: json.RawMessage(request), UserContext: json.RawMessage(userCtx),
		SDK: json.RawMessage(sdk), Payload: json.RawMessage(scrubbed), Source: "sentry",
	}, nil
}

// IssueTitle produces a short readable issue title from the event.
func IssueTitle(event map[string]any) string {
	if msg := strings.TrimSpace(eventMessage(event)); msg != "" {
		return truncateRunes(msg, 160)
	}
	typ := strings.TrimSpace(exceptionType(event))
	if typ != "" {
		return truncateRunes(typ, 160)
	}
	if culprit := eventCulprit(event); culprit != "" {
		return truncateRunes(culprit, 160)
	}
	return "Error"
}

func eventCulprit(event map[string]any) string {
	if c := strings.TrimSpace(stringField(event, "culprit")); c != "" {
		return truncateRunes(c, 240)
	}
	frames := allExceptionFrames(event)
	for i := len(frames) - 1; i >= 0; i-- {
		f := frames[i]
		if inApp, _ := f["in_app"].(bool); !inApp && i > 0 {
			continue
		}
		fn := firstStringField(f, "function", "symbol")
		file := firstStringField(f, "filename", "abs_path", "module")
		if fn != "" && file != "" {
			return truncateRunes(file+": "+fn, 240)
		}
		if fn != "" {
			return truncateRunes(fn, 240)
		}
		if file != "" {
			return truncateRunes(file, 240)
		}
	}
	if tx := strings.TrimSpace(stringField(event, "transaction")); tx != "" {
		return truncateRunes(tx, 240)
	}
	return ""
}

func exceptionStacktrace(event map[string]any) string {
	frames := allExceptionFrames(event)
	if len(frames) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(frames)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func allExceptionFrames(event map[string]any) []map[string]any {
	var out []map[string]any
	exc, _ := event["exception"].(map[string]any)
	values, _ := exc["values"].([]any)
	for _, item := range values {
		val, ok := item.(map[string]any)
		if !ok {
			continue
		}
		st, ok := val["stacktrace"].(map[string]any)
		if !ok {
			continue
		}
		frames, _ := st["frames"].([]any)
		for _, frame := range frames {
			if m, ok := frame.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func exceptionType(event map[string]any) string {
	exc, _ := event["exception"].(map[string]any)
	values, _ := exc["values"].([]any)
	if len(values) > 0 {
		if val, ok := values[0].(map[string]any); ok {
			if typ := strings.TrimSpace(stringField(val, "type")); typ != "" {
				return typ
			}
		}
	}
	return stringField(event, "type")
}

func exceptionValue(event map[string]any) string {
	exc, _ := event["exception"].(map[string]any)
	values, _ := exc["values"].([]any)
	if len(values) > 0 {
		if val, ok := values[0].(map[string]any); ok {
			if v := strings.TrimSpace(stringField(val, "value")); v != "" {
				return v
			}
		}
	}
	return stringField(event, "message")
}

func eventDistinctID(event map[string]any) string {
	if user, ok := event["user"].(map[string]any); ok {
		for _, key := range []string{"id", "email", "username", "ip_address"} {
			if v := strings.TrimSpace(stringField(user, key)); v != "" {
				sum := sha256.Sum256([]byte(v))
				return hex.EncodeToString(sum[:8])
			}
		}
	}
	return ""
}

func tagsFromEvent(event map[string]any) map[string]any {
	out := map[string]any{}
	switch tags := event["tags"].(type) {
	case map[string]any:
		for k, v := range tags {
			out[k] = v
		}
	case []any:
		for _, item := range tags {
			if pair, ok := item.([]any); ok && len(pair) == 2 {
				if k, ok := pair[0].(string); ok {
					out[k] = pair[1]
				}
			} else if s, ok := item.(string); ok {
				if k, v, ok := strings.Cut(s, ":"); ok {
					out[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
		}
	}
	return out
}

func defaultObject(v any) map[string]any {
	if m, ok := v.(map[string]any); ok && m != nil {
		return m
	}
	return map[string]any{}
}

func arrayOrEmpty(v any, key string) any {
	if m, ok := v.(map[string]any); ok && key != "" {
		if a, ok := m[key]; ok && a != nil {
			return a
		}
	}
	if v != nil {
		return v
	}
	return []any{}
}

// ParseEventTime accepts Sentry's numeric unix seconds or RFC3339 timestamps.
func ParseEventTime(v any) time.Time {
	switch x := v.(type) {
	case float64:
		if x <= 0 {
			return time.Time{}
		}
		if x > 1e12 {
			return time.UnixMilli(int64(x)).UTC()
		}
		sec := math.Floor(x)
		return time.Unix(int64(sec), int64((x-sec)*1e9)).UTC()
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return time.Time{}
		}
		return ParseEventTime(f)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return ParseEventTime(f)
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
	}
	return time.Time{}
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max-1]) + "…"
}

func normalizeEventID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, "-", "")
	if len(raw) != 32 {
		return ""
	}
	for _, r := range raw {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return ""
		}
	}
	return raw
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func firstStringField(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := stringField(m, key); s != "" {
			return s
		}
	}
	return ""
}
