// Package statuspage holds custom CSS sanitization and subscriber email
// composition for public status pages.
package statuspage

import (
	"errors"
	"strings"
	"unicode"
)

// MaxCustomCSSBytes is the accepted custom CSS size cap (20 KiB).
const MaxCustomCSSBytes = 20 * 1024

// ErrCustomCSSTooLarge is returned when custom CSS exceeds the cap.
var ErrCustomCSSTooLarge = errors.New("custom CSS is larger than 20 KiB")

var dangerousCSS = []string{
	"@import",
	"javascript:",
	"vbscript:",
	"expression(",
	"behavior:",
	"-moz-binding",
	"url(",
	// CSS escapes can spell dangerous tokens such as u\72 l(<url>) after the
	// browser decodes them, so any declaration containing a backslash is
	// dropped. image-set/cross-fade can fetch URLs without url().
	"\\",
	"image-set(",
	"-webkit-image-set(",
	"cross-fade(",
}

// SanitizeCustomCSS enforces the size cap and strips dangerous CSS constructs.
// It removes angle brackets (no HTML tags), comments, at-rules and declarations
// containing script-capable or external-fetching functions. The result is safe
// to serve inside an isolated <style> block.
func SanitizeCustomCSS(raw string) (string, error) {
	if len(raw) > MaxCustomCSSBytes {
		return "", ErrCustomCSSTooLarge
	}
	cleaned := strings.ToValidUTF8(raw, "")
	cleaned = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		if r == '<' || r == '>' {
			return -1
		}
		return r
	}, cleaned)
	// Remove comments so dangerous tokens cannot hide across segments.
	for {
		start := strings.Index(cleaned, "/*")
		if start < 0 {
			break
		}
		end := strings.Index(cleaned[start+2:], "*/")
		if end < 0 {
			cleaned = cleaned[:start]
			break
		}
		cleaned = cleaned[:start] + cleaned[start+2+end+2:]
	}
	var out strings.Builder
	for len(cleaned) > 0 {
		idx := strings.IndexAny(cleaned, "{};")
		var segment, delim string
		if idx < 0 {
			segment, cleaned = cleaned, ""
		} else {
			segment, delim, cleaned = cleaned[:idx], string(cleaned[idx]), cleaned[idx+1:]
		}
		lower := strings.ToLower(strings.TrimSpace(segment))
		danger := false
		for _, token := range dangerousCSS {
			if strings.Contains(lower, token) {
				danger = true
				break
			}
		}
		if !danger {
			out.WriteString(segment)
		}
		out.WriteString(delim)
	}
	return strings.TrimSpace(out.String()), nil
}
