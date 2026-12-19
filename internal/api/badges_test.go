package api

import (
	"strings"
	"testing"
)

func TestRenderBadge(t *testing.T) {
	svg := renderBadge("status", "operational", badgeGreen)
	if !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, ">operational</text>") {
		t.Fatalf("unexpected badge: %s", svg)
	}
	esc := renderBadge("a<b", "x&y", badgeGrey)
	if strings.Contains(esc, "<b</text>") || !strings.Contains(esc, "a&lt;b") || !strings.Contains(esc, "x&amp;y") {
		t.Fatalf("badge text not escaped: %s", esc)
	}
	wide := renderBadge("status", "operational", badgeGreen)
	narrow := renderBadge("uptime", "100%", badgeGreen)
	if len(wide) <= len(narrow) {
		t.Fatal("longer value should produce a wider badge file")
	}
}

func TestFormatPct(t *testing.T) {
	cases := map[float64]string{100: "100%", 99.9: "99.9%", 99.95: "99.95%", 87.5: "87.5%", 0: "0%"}
	for in, want := range cases {
		if got := formatPct(in); got != want {
			t.Errorf("formatPct(%v) = %q, want %q", in, got, want)
		}
	}
}
