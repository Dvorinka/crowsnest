// Package errors implements Sentry error event scrubbing, grouping and issue
// identity helpers shared by the error receiver and drain worker.
package errors

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ScrubConfig controls optional scrubbing beyond always-on secret masking.
type ScrubConfig struct {
	// TruncateIP removes the host part of common client IP fields.
	TruncateIP bool
}

var (
	sensitiveKeyRE = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|authorization|cookie|api[_-]?key|private[_-]?key|session[_-]?(id|key)?$|credit[_-]?card|card[_-]?number|ssn|social[_-]?security)`)
	cardRE         = regexp.MustCompile(`(?:\b(?:\d[ -]*?){13,19}\b)`)
	bearerRE       = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]{8,}`)
	secretPairRE   = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|authorization|cookie|session[_-]?id)(\s*[=:]\s*)([^\s&,;"]+)`)
	ipv4RE         = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}$`)
)

const redacted = "[Filtered]"

// ScrubJSON parses raw JSON and returns a scrubbed copy. Nested objects whose
// key names look sensitive are replaced wholesale; card-like numbers and
// bearer credentials inside other strings are masked as well.
func ScrubJSON(raw []byte, cfg ScrubConfig) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	v = scrubValue(v, cfg, "")
	out, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func scrubValue(v any, cfg ScrubConfig, parentKey string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if SensitiveKey(k) {
				x[k] = redacted
				continue
			}
			if cfg.TruncateIP && isIPKey(k) {
				if s, ok := child.(string); ok {
					x[k] = TruncateIP(s)
					continue
				}
			}
			x[k] = scrubValue(child, cfg, k)
		}
		return x
	case []any:
		for i := range x {
			x[i] = scrubValue(x[i], cfg, parentKey)
		}
		return x
	case string:
		return ScrubString(x)
	default:
		return v
	}
}

// SensitiveKey reports whether a field name should have its value masked.
func SensitiveKey(key string) bool {
	return sensitiveKeyRE.MatchString(strings.TrimSpace(key))
}

func isIPKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "ip_address" || k == "ip" || k == "client_ip" || k == "remote_addr" || k == "remoteaddr"
}

// ScrubString masks card-like digit sequences and bearer/basic credentials.
func ScrubString(s string) string {
	s = bearerRE.ReplaceAllString(s, "${1} "+redacted)
	s = secretPairRE.ReplaceAllString(s, "${1}${2}"+redacted)
	s = cardRE.ReplaceAllStringFunc(s, func(match string) string {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, match)
		if luhnValid(digits) {
			return redacted
		}
		return match
	})
	return s
}

func luhnValid(digits string) bool {
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		n := int(digits[i] - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

// TruncateIP removes the last octet of IPv4 addresses or keeps only the /64
// prefix of IPv6 addresses. Non-IP strings are returned unchanged.
func TruncateIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	if ipv4RE.MatchString(raw) {
		parts := strings.Split(raw, ".")
		if len(parts) == 4 {
			return parts[0] + "." + parts[1] + "." + parts[2] + ".0"
		}
	}
	if strings.Contains(raw, ":") {
		parts := strings.Split(raw, ":")
		if len(parts) >= 3 {
			return strings.Join(parts[:3], ":") + "::"
		}
	}
	return raw
}
