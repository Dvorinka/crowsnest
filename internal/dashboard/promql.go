// Package dashboard holds pure dashboard helpers shared by the API: PromQL
// variable substitution and fixed share variable resolution.
package dashboard

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/store"
)

var (
	varRefPattern   = regexp.MustCompile(`^\$(\{[A-Za-z_][A-Za-z0-9_]*\}|[A-Za-z_][A-Za-z0-9_]*)`)
	safeBareValue   = regexp.MustCompile(`^([A-Za-z_:][A-Za-z0-9_:]*|-?[0-9]+(\.[0-9]+)?(ms|s|m|h|d|w|y)?)$`)
	labelValuesExpr = regexp.MustCompile(`^label_values\(\s*([^,()]+?)\s*(?:,\s*([A-Za-z_][A-Za-z0-9_]*)\s*)?\)$`)
)

// LabelValuesQuery parses a label_values(metric, label) variable query.
type LabelValuesQuery struct {
	Match string
	Label string
}

// ParseLabelValues extracts the label and optional metric selector from a
// label_values(...) variable query.
func ParseLabelValues(query string) (LabelValuesQuery, bool) {
	query = strings.TrimSpace(query)
	if m := labelValuesExpr.FindStringSubmatch(query); m != nil {
		match := strings.TrimSpace(m[1])
		if strings.ContainsAny(match, "\"`\n\r") || len(match) > 300 {
			return LabelValuesQuery{}, false
		}
		label := strings.TrimSpace(m[2])
		if label == "" {
			if strings.HasPrefix(match, "label_values(") {
				return LabelValuesQuery{}, false
			}
			// label_values(label) form has only one argument; the regex puts it in m[1].
			if regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(match) {
				return LabelValuesQuery{Label: match}, true
			}
			return LabelValuesQuery{}, false
		}
		return LabelValuesQuery{Match: match, Label: label}, true
	}
	return LabelValuesQuery{}, false
}

func escapeQuoted(value string, quote byte) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func validVariableValue(value string) bool {
	if utf8.RuneCountInString(value) > 200 {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Substitute replaces $name and ${name} references in a PromQL expression
// with values escaped for their position. Inside quoted strings values are
// string-escaped; outside quotes only identifiers, numbers and durations are
// allowed so a value can never change the query structure.
func Substitute(query string, vars map[string]string) (string, error) {
	var b strings.Builder
	var quote byte
	escaped := false
	for i := 0; i < len(query); {
		c := query[i]
		if quote != 0 {
			if quote != '`' && escaped {
				escaped = false
				b.WriteByte(c)
				i++
				continue
			}
			if quote != '`' && c == '\\' {
				escaped = true
				b.WriteByte(c)
				i++
				continue
			}
			if c == quote {
				quote = 0
				b.WriteByte(c)
				i++
				continue
			}
		} else if c == '"' || c == '\'' || c == '`' {
			quote = c
			b.WriteByte(c)
			i++
			continue
		}
		if c == '$' {
			loc := varRefPattern.FindStringSubmatch(query[i:])
			if loc != nil {
				name := loc[1]
				name = strings.TrimSuffix(strings.TrimPrefix(name, "{"), "}")
				if value, ok := vars[name]; ok {
					if !validVariableValue(value) {
						return "", fmt.Errorf("variable %s has an invalid value", name)
					}
					if quote == '`' {
						if strings.ContainsRune(value, '`') || strings.ContainsAny(value, "\n\r") {
							return "", fmt.Errorf("variable %s cannot be placed inside a raw string", name)
						}
						b.WriteString(value)
					} else if quote != 0 {
						b.WriteString(escapeQuoted(value, quote))
					} else {
						if !safeBareValue.MatchString(value) {
							return "", fmt.Errorf("variable %s value is not valid outside a quoted string", name)
						}
						b.WriteString(value)
					}
					i += len(loc[0])
					continue
				}
			}
		}
		b.WriteByte(c)
		i++
	}
	if quote != 0 {
		return "", errors.New("unterminated string literal in query")
	}
	return b.String(), nil
}

// ResolveShareVariables returns the fixed variable map for a share: dashboard
// defaults merged with validated overrides stored on the share.
func ResolveShareVariables(defs []store.DashboardVariable, fixed map[string]string) (map[string]string, error) {
	out := map[string]string{}
	allowed := map[string]store.DashboardVariable{}
	for _, v := range defs {
		allowed[v.Name] = v
		switch v.Type {
		case "custom", "interval":
			if v.Default != "" {
				out[v.Name] = v.Default
			} else if len(v.Options) > 0 {
				out[v.Name] = v.Options[0]
			}
		default:
			if v.Default != "" {
				out[v.Name] = v.Default
			}
		}
	}
	for name, value := range fixed {
		if _, ok := allowed[name]; !ok {
			return nil, fmt.Errorf("unknown dashboard variable %q", name)
		}
		if !validVariableValue(value) {
			return nil, fmt.Errorf("dashboard variable %q has an invalid value", name)
		}
		out[name] = value
	}
	return out, nil
}

// RangeSeconds maps the fixed dashboard range selectors to durations.
func RangeSeconds(sel string) (int64, bool) {
	switch sel {
	case "1h":
		return 3600, true
	case "6h":
		return 6 * 3600, true
	case "24h":
		return 24 * 3600, true
	case "7d":
		return 7 * 86400, true
	case "30d":
		return 30 * 86400, true
	default:
		return 0, false
	}
}

// StepSeconds chooses a bounded step for one range inside maxPoints.
func StepSeconds(rangeSeconds int64, maxPoints int) int64 {
	if maxPoints <= 1 {
		maxPoints = 2
	}
	step := rangeSeconds / int64(maxPoints-1)
	if step < 1 {
		step = 1
	}
	return step
}
