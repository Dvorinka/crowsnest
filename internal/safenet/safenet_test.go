package safenet

import (
	"net/netip"
	"testing"
)

func TestBlockedIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "::ffff:127.0.0.1", "10.1.2.3", "192.168.1.1", "169.254.169.254", "172.16.0.1", "::1", "fc00::1", "fe80::1"} {
		if !BlockedIP(netip.MustParseAddr(raw)) {
			t.Fatalf("%s should be blocked", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if BlockedIP(netip.MustParseAddr(raw)) {
			t.Fatalf("%s should be allowed", raw)
		}
	}
}
