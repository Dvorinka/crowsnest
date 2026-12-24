package errors

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// GroupingVersion is stored on issues. A version change must never re-split
// existing issues; new events keep their issue through issue_event_links.
const GroupingVersion = 1

var (
	uuidPattern  = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	hexPattern   = regexp.MustCompile(`(?i)\b(?:0x)?[0-9a-f]{8,}\b`)
	digitPattern = regexp.MustCompile(`\d+`)
	spacePattern = regexp.MustCompile(`\s+`)
)

// GroupKey returns a stable grouping key for an error event.
// Order: SDK fingerprint, in-app stack frames, exception type plus normalised
// message, then log message template. The returned reason names the rule.
func GroupKey(event map[string]any) (key, reason string) {
	if fp := stringSlice(event["fingerprint"]); len(fp) > 0 {
		return hashKey("fp", strings.Join(fp, "\x00")), "fingerprint"
	}
	if basis := inAppFrames(event); basis != "" {
		return hashKey("stack", basis), "in_app_frames"
	}
	excType, excMessage, ok := firstException(event)
	if ok {
		return hashKey("exc", strings.ToLower(excType)+"\x00"+NormalizeMessage(excMessage)), "exception"
	}
	if msg := eventMessage(event); msg != "" {
		return hashKey("log", NormalizeTemplate(msg)), "log_template"
	}
	return hashKey("unknown", ""), "unknown"
}

func hashKey(prefix, basis string) string {
	sum := sha256.Sum256([]byte(basis))
	return prefix + ":" + hex.EncodeToString(sum[:20])
}

// NormalizeMessage collapses identifiers and numbers in an exception message.
func NormalizeMessage(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = uuidPattern.ReplaceAllString(s, "<id>")
	s = hexPattern.ReplaceAllString(s, "<id>")
	s = digitPattern.ReplaceAllString(s, "<n>")
	return spacePattern.ReplaceAllString(s, " ")
}

// NormalizeTemplate collapses request-specific values in a log message while
// keeping words and punctuation that identify the template.
func NormalizeTemplate(s string) string {
	s = strings.TrimSpace(s)
	s = uuidPattern.ReplaceAllString(s, "<*>")
	s = hexPattern.ReplaceAllString(s, "<*>")
	s = digitPattern.ReplaceAllString(s, "<*>")
	return spacePattern.ReplaceAllString(s, " ")
}

func inAppFrames(event map[string]any) string {
	var frames []any
	for _, exc := range exceptionValues(event) {
		st, ok := exc["stacktrace"].(map[string]any)
		if !ok {
			continue
		}
		list, _ := st["frames"].([]any)
		for _, raw := range list {
			frame, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if inApp, _ := frame["in_app"].(bool); inApp {
				frames = append(frames, frame)
			}
		}
		if len(frames) > 0 {
			break
		}
	}
	if len(frames) == 0 {
		return ""
	}
	parts := make([]string, 0, len(frames))
	for _, raw := range frames {
		frame, _ := raw.(map[string]any)
		module := firstString(frame, "module", "package")
		fn := firstString(frame, "function", "symbol")
		file := firstString(frame, "filename", "abs_path")
		part := strings.TrimSpace(strings.Join([]string{module, fn, file}, "|"))
		if part != "" && part != "||" {
			parts = append(parts, strings.ToLower(part))
		}
	}
	return strings.Join(parts, "\n")
}

func exceptionValues(event map[string]any) []map[string]any {
	exc, _ := event["exception"].(map[string]any)
	values, _ := exc["values"].([]any)
	out := make([]map[string]any, 0, len(values))
	for _, raw := range values {
		if m, ok := raw.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func firstException(event map[string]any) (typ, message string, ok bool) {
	values := exceptionValues(event)
	if len(values) == 0 {
		return "", "", false
	}
	// Sentry appends chained exceptions; the last value is the outermost.
	// The first value is the root cause and keeps grouping stable.
	v := values[0]
	typ = strings.TrimSpace(stringValue(v["type"]))
	message = stringValue(v["value"])
	if typ == "" && message == "" {
		return "", "", false
	}
	return typ, message, true
}

func eventMessage(event map[string]any) string {
	if s := strings.TrimSpace(stringValue(event["message"])); s != "" {
		return s
	}
	if logentry, ok := event["logentry"].(map[string]any); ok {
		if s := firstString(logentry, "formatted", "message"); strings.TrimSpace(s) != "" {
			return s
		}
	}
	if log, ok := event["log"].(map[string]any); ok {
		if s := firstString(log, "formatted", "message", "body"); strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func stringSlice(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := strings.TrimSpace(stringValue(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := strings.TrimSpace(stringValue(m[k])); s != "" {
			return s
		}
	}
	return ""
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}
