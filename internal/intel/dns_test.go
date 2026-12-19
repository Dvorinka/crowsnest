package intel

import "testing"

func TestDNSTargetPreservesNullMXRootLabel(t *testing.T) {
	if got := dnsTarget("."); got != "." {
		t.Fatalf("dnsTarget(.) = %q, want root label", got)
	}
	if got := dnsTarget("MX.Example.COM."); got != "mx.example.com" {
		t.Fatalf("dnsTarget normalizes case and trailing dot, got %q", got)
	}
}
