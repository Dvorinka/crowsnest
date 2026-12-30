package statuspage

import (
	"errors"
	"strings"
	"testing"
)

func TestSanitizeCustomCSSPreservesSafeRulesAndStripsActiveContent(t *testing.T) {
	safe := `:root { --sp-accent: #22c55e; } body { color: #111; background: var(--sp-bg); }`
	got, err := SanitizeCustomCSS(safe)
	if err != nil {
		t.Fatalf("safe CSS failed: %v", err)
	}
	if !strings.Contains(got, "--sp-accent") || !strings.Contains(got, "background: var(--sp-bg)") {
		t.Fatalf("safe CSS was altered: %q", got)
	}

	active := `<script>alert(1)</script>
	@import url("https://evil.example/x.css");
	.x { background: url(javascript:alert(1)); behavior: url(x.htc); color: red; }
	.y { width: expression(alert(1)); }
	/* comment */ .z { color: blue; }`
	got, err = SanitizeCustomCSS(active)
	if err != nil {
		t.Fatalf("sanitize active CSS: %v", err)
	}
	lower := strings.ToLower(got)
	for _, forbidden := range []string{"<", ">", "script", "@import", "url(", "javascript:", "expression(", "behavior:", "/*"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("sanitized CSS still contains %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, ".z") || !strings.Contains(got, "color: blue") {
		t.Errorf("sanitized CSS dropped safe rule: %q", got)
	}
	if !strings.Contains(got, "color: red") {
		t.Errorf("sanitized CSS dropped safe declaration beside dangerous one: %q", got)
	}

	// CSS escape sequences can hide url()/@import tokens; any declaration
	// carrying a backslash must be dropped, not passed to the browser.
	escaped := `.a { background: u\72 l(https://evil.example/x.png); color: green; }`
	got, err = SanitizeCustomCSS(escaped)
	if err != nil {
		t.Fatalf("sanitize escaped CSS: %v", err)
	}
	if strings.Contains(got, `\`) || strings.Contains(strings.ToLower(got), "evil.example") {
		t.Fatalf("escaped URL survived sanitizer: %q", got)
	}
	if !strings.Contains(got, "color: green") {
		t.Fatalf("safe declaration beside escaped one was dropped: %q", got)
	}
	fetch := `.b { background-image: image-set("https://evil.example/y.png" 1x); color: orange; }`
	got, err = SanitizeCustomCSS(fetch)
	if err != nil {
		t.Fatalf("sanitize image-set CSS: %v", err)
	}
	if strings.Contains(strings.ToLower(got), "image-set(") || strings.Contains(strings.ToLower(got), "evil.example") {
		t.Fatalf("image-set URL survived sanitizer: %q", got)
	}
}

func TestSanitizeCustomCSSEnforcesSizeCap(t *testing.T) {
	big := strings.Repeat("a", MaxCustomCSSBytes+1)
	if _, err := SanitizeCustomCSS(big); !errors.Is(err, ErrCustomCSSTooLarge) {
		t.Fatalf("oversize CSS error = %v, want ErrCustomCSSTooLarge", err)
	}
	ok := strings.Repeat("a", MaxCustomCSSBytes)
	if got, err := SanitizeCustomCSS(ok); err != nil || len(got) != MaxCustomCSSBytes {
		t.Fatalf("max-size CSS err=%v len=%d", err, len(got))
	}
}

func TestUnsubscribeTokenRoundTripAndTamper(t *testing.T) {
	token := UnsubscribeToken("secret-key", "stp_1", "sps_abc")
	id, ok := ParseUnsubscribeToken("secret-key", "stp_1", token)
	if !ok || id != "sps_abc" {
		t.Fatalf("token parse = %q %v", id, ok)
	}
	if _, ok := ParseUnsubscribeToken("other-secret", "stp_1", token); ok {
		t.Fatal("token accepted with the wrong secret")
	}
	if _, ok := ParseUnsubscribeToken("secret-key", "stp_2", token); ok {
		t.Fatal("token accepted for another page")
	}
	if _, ok := ParseUnsubscribeToken("secret-key", "stp_1", "sps_abc.bad"); ok {
		t.Fatal("tampered token accepted")
	}
}
