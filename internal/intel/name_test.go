package intel

import "testing"

func TestNormalizeDomain(t *testing.T) {
	tests := []struct{ in, name, unicode, registrable string }{
		{"Example.COM", "example.com", "example.com", "example.com"},
		{"https://www.example.co.uk/path?q=1", "www.example.co.uk", "www.example.co.uk", "example.co.uk"},
		{"bücher.de", "xn--bcher-kva.de", "bücher.de", "xn--bcher-kva.de"},
	}
	for _, tt := range tests {
		got, err := NormalizeDomain(tt.in)
		if err != nil {
			t.Fatalf("NormalizeDomain(%q): %v", tt.in, err)
		}
		if got.Name != tt.name || got.UnicodeName != tt.unicode || got.Registrable != tt.registrable {
			t.Fatalf("NormalizeDomain(%q) = %#v", tt.in, got)
		}
	}
}

func TestNormalizeDomainRejects(t *testing.T) {
	for _, in := range []string{"", "not a domain", "localhost", "127.0.0.1", "under_score.example"} {
		if _, err := NormalizeDomain(in); err == nil {
			t.Fatalf("NormalizeDomain(%q) unexpectedly succeeded", in)
		}
	}
}
