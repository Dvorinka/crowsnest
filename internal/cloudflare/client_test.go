package cloudflare

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientOperations(t *testing.T) {
	if _, err := NewClientWithConfig("   ", "", nil); err == nil {
		t.Fatal("expected error for empty token")
	}

	var methods []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
		}
		methods = append(methods, r.Method)
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []Zone{
					{ID: "z1", Name: "example.com", Status: "active"},
					{ID: "z2", Name: "sub.example.com", Status: "active"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/zones":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  Zone{ID: "z3", Name: body["name"].(string), Status: "pending", NameServers: []string{"ns1.example.net"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []DNSRecord{
					{ID: "r1", Type: "A", Name: "example.com", Content: "192.0.2.1", TTL: 300},
					{ID: "r2", Type: "TXT", Name: "old.example.com", Content: "v=old", TTL: 300},
				},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/zones/z1/dns_records/r2":
			var rec DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&rec)
			rec.ID = "r2"
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rec})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			var rec DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&rec)
			rec.ID = "r3"
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rec})
		case r.Method == http.MethodDelete && r.URL.Path == "/zones/z1/dns_records/r2":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": "r2"}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/bad/dns_records":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []apiError{{Code: 10000, Message: "Authentication error"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl, err := NewClientWithConfig("test-token", srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}

	z, err := cl.FindZone(t.Context(), "EXAMPLE.COM.")
	if err != nil || z == nil || z.ID != "z1" {
		t.Fatalf("FindZone = %+v err=%v, want z1", z, err)
	}
	z, err = cl.FindZoneForRecord(t.Context(), "api.sub.example.com.")
	if err != nil || z == nil || z.ID != "z2" {
		t.Fatalf("FindZoneForRecord = %+v err=%v, want longest suffix z2", z, err)
	}
	created, err := cl.CreateZone(t.Context(), "new.example.org")
	if err != nil || created.ID != "z3" || created.Name != "new.example.org" {
		t.Fatalf("CreateZone = %+v err=%v", created, err)
	}

	// Identical apex record via "@" is a no-op (no POST/PATCH).
	before := len(methods)
	same, err := cl.UpsertDNSRecord(t.Context(), "z1", "example.com", DNSRecord{Type: "A", Name: "@", Content: "192.0.2.1", TTL: 300})
	if err != nil || same.ID != "r1" || len(methods) != before+1 {
		t.Fatalf("identical upsert: rec=%+v err=%v calls=%d", same, err, len(methods)-before)
	}

	// Same name+type with different content patches existing record.
	patched, err := cl.UpsertDNSRecord(t.Context(), "z1", "example.com", DNSRecord{Type: "TXT", Name: "old", Content: "v=new", TTL: 300})
	if err != nil || patched.ID != "r2" || patched.Content != "v=new" {
		t.Fatalf("patch upsert: rec=%+v err=%v", patched, err)
	}

	// Missing record creates a new record.
	added, err := cl.UpsertDNSRecord(t.Context(), "z1", "example.com", DNSRecord{Type: "CNAME", Name: "www", Content: "example.com", TTL: 1})
	if err != nil || added.ID != "r3" {
		t.Fatalf("create upsert: rec=%+v err=%v", added, err)
	}

	if err := cl.DeleteDNSRecord(t.Context(), "z1", "r2"); err != nil {
		t.Fatalf("DeleteDNSRecord: %v", err)
	}

	_, err = cl.ListDNSRecords(t.Context(), "bad")
	if err == nil || !strings.Contains(err.Error(), "code 10000") {
		t.Fatalf("expected cloudflare api error, got %v", err)
	}
	if got := paths[len(paths)-1]; got != "/zones/bad/dns_records" {
		t.Fatalf("last path = %q", got)
	}
}

func TestRelativeNameAndClampTTL(t *testing.T) {
	tests := []struct {
		zone, rec, want string
	}{
		{"example.com", "example.com", "@"},
		{"example.com.", "EXAMPLE.COM.", "@"},
		{"example.com", "api.example.com", "api"},
		{"example.com", "a.b.example.com.", "a.b"},
		{"example.com", "other.org", "other.org"},
	}
	for _, tc := range tests {
		if got := RelativeName(tc.zone, tc.rec); got != tc.want {
			t.Errorf("RelativeName(%q, %q) = %q, want %q", tc.zone, tc.rec, got, tc.want)
		}
	}

	ttlTests := []struct {
		in   uint32
		want int
	}{
		{0, 1},
		{1, 60},
		{30, 60},
		{300, 300},
		{86400, 86400},
		{999999, 86400},
	}
	for _, tc := range ttlTests {
		if got := ClampTTL(tc.in); got != tc.want {
			t.Errorf("ClampTTL(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
