package api

import (
	"strings"
	"testing"
)

func TestStatusBadgeState(t *testing.T) {
	cases := []struct {
		name        string
		down        bool
		degraded    bool
		maintenance bool
		any         bool
		wantValue   string
		wantColor   string
	}{
		{name: "no data", wantValue: "no data", wantColor: badgeGrey},
		{name: "operational", any: true, wantValue: "operational", wantColor: badgeGreen},
		{name: "degraded", degraded: true, any: true, wantValue: "degraded", wantColor: badgeAmber},
		{name: "maintenance", maintenance: true, any: true, wantValue: "maintenance", wantColor: badgeBlue},
		{name: "outage wins over maintenance and degradation", down: true, degraded: true, maintenance: true, any: true, wantValue: "outage", wantColor: badgeRed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value, color := statusBadgeState(tc.down, tc.degraded, tc.maintenance, tc.any)
			if value != tc.wantValue || color != tc.wantColor {
				t.Fatalf("statusBadgeState() = %q, %q; want %q, %q", value, color, tc.wantValue, tc.wantColor)
			}
		})
	}
}

func TestBadgeThresholdColors(t *testing.T) {
	for _, tc := range []struct {
		avg  int
		want string
	}{{400, badgeGreen}, {401, badgeAmber}, {1000, badgeAmber}, {1001, badgeRed}} {
		if got := responseBadgeColor(tc.avg); got != tc.want {
			t.Errorf("responseBadgeColor(%d) = %q, want %q", tc.avg, got, tc.want)
		}
	}
	for _, tc := range []struct {
		pct  float64
		want string
	}{{94.99, badgeRed}, {95, badgeAmber}, {99.89, badgeAmber}, {99.9, badgeGreen}, {100, badgeGreen}} {
		if got := uptimeBadgeColor(tc.pct); got != tc.want {
			t.Errorf("uptimeBadgeColor(%v) = %q, want %q", tc.pct, got, tc.want)
		}
	}
	for _, tc := range []struct {
		days int
		want string
	}{{-1, badgeRed}, {14, badgeRed}, {15, badgeAmber}, {45, badgeAmber}, {46, badgeGreen}} {
		if got := expiryBadgeColor(tc.days); got != tc.want {
			t.Errorf("expiryBadgeColor(%d) = %q, want %q", tc.days, got, tc.want)
		}
	}
}

func TestRenderBadgePennantVariants(t *testing.T) {
	if badgeGreen != "#22c55e" || badgeAmber != "#f7b32b" || badgeRed != "#ff5a52" || badgeGrey != "#8a958d" {
		t.Fatal("badge status colors must match the Pennant dark tokens")
	}
	cases := []struct {
		label string
		value string
		color string
	}{
		{"status", "operational", badgeGreen},
		{"status", "outage", badgeRed},
		{"uptime 24h", "99.9%", badgeAmber},
		{"response", "850 ms", badgeAmber},
		{"example.com", "30 d left", badgeAmber},
		{"status", "no data", badgeGrey},
	}
	for _, tc := range cases {
		svg := renderBadge(tc.label, tc.value, tc.color)
		for _, want := range []string{
			`role="img"`,
			`aria-label="` + tc.label + `: ` + tc.value + `"`,
			`height="20"`,
			`fill="` + tc.color + `"`,
			`fill="` + badgeGround + `"`,
			`fill="` + badgeText + `"`,
			`font-family="Geist,Verdana,Geneva,sans-serif"`,
			`>` + tc.value + `</text>`,
		} {
			if !strings.Contains(svg, want) {
				t.Errorf("badge %s/%s missing %q: %s", tc.label, tc.value, want, svg)
			}
		}
	}
}
