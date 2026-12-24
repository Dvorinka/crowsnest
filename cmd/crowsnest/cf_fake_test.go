package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type fakeCloudflare struct {
	mu          sync.Mutex
	records     []cloudflare.DNSRecord
	calls       []string
	failContent string
	zoneStatus  string
}

func (f *fakeCloudflare) addCall(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeCloudflare) snapshot() ([]cloudflare.DNSRecord, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]cloudflare.DNSRecord(nil), f.records...), append([]string(nil), f.calls...)
}

func (f *fakeCloudflare) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		success := func(result any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
		}
		failure := func(code int, message string) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []map[string]any{{"code": code, "message": message}},
			})
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			f.mu.Lock()
			status := f.zoneStatus
			f.mu.Unlock()
			if status == "" {
				status = "active"
			}
			success([]cloudflare.Zone{{ID: "z1", Name: "example.com", Status: status}})
		case r.Method == http.MethodPost && r.URL.Path == "/zones":
			f.addCall("POST /zones")
			success(cloudflare.Zone{ID: "z-new", Name: "new.example.com", Status: "pending"})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			f.mu.Lock()
			records := append([]cloudflare.DNSRecord(nil), f.records...)
			f.mu.Unlock()
			success(records)
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			var rec cloudflare.DNSRecord
			if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
				t.Errorf("decode create record: %v", err)
				failure(1, "bad request")
				return
			}
			f.addCall("POST dns " + rec.Name + " " + rec.Content)
			if f.failContent != "" && rec.Content == f.failContent {
				failure(1004, "injected partial failure")
				return
			}
			f.mu.Lock()
			rec.ID = "r-created-" + strings.ReplaceAll(rec.Name, ".", "-")
			f.records = append(f.records, rec)
			f.mu.Unlock()
			success(rec)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records/"):
			id := strings.TrimPrefix(r.URL.Path, "/zones/z1/dns_records/")
			var rec cloudflare.DNSRecord
			if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
				t.Errorf("decode patch record: %v", err)
				failure(1, "bad request")
				return
			}
			f.addCall("PATCH dns " + id + " " + rec.Content)
			f.mu.Lock()
			found := false
			for i := range f.records {
				if f.records[i].ID == id {
					rec.ID = id
					f.records[i] = rec
					found = true
				}
			}
			f.mu.Unlock()
			if !found {
				failure(81044, "record not found")
				return
			}
			success(rec)
		case r.Method == http.MethodDelete:
			f.addCall("DELETE " + r.URL.Path)
			failure(1, "delete should never be called")
		default:
			http.NotFound(w, r)
		}
	}
}

func TestCFSyncFakeAPIDryRunPaginationPartialFailure(t *testing.T) {
	pool := testdb.New(t)
	baseURL, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse DATABASE_URL: %v", err)
	}
	baseURL.Path = "/" + pool.Config().ConnConfig.Database
	scratchURL := baseURL.String()
	getenv := func(key string) string {
		if key == "DATABASE_URL" {
			return scratchURL
		}
		return os.Getenv(key)
	}
	st := store.New(pool).ForProject(store.DefaultProjectID).ForWorkspace(store.DefaultWorkspaceID)
	ctx := store.WithWorkspace(store.WithProject(t.Context(), store.DefaultProjectID), store.DefaultWorkspaceID)
	domain, err := st.CreateDomain(ctx, "app.example.com", "app.example.com", "example.com", "verify-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	dnsData := `{"records":[
		{"type":"A","name":"app.example.com","value":"192.0.2.10","ttl":300},
		{"type":"A","name":"www.example.com","value":"192.0.2.20","ttl":300},
		{"type":"TXT","name":"app.example.com","value":"v=keep","ttl":300},
		{"type":"A","name":"fail.example.com","value":"192.0.2.30","ttl":300}
	]}`
	if _, err := st.InsertSnapshot(ctx, domain.ID, "dns", "confirmed", json.RawMessage(dnsData), "hash-cf", ""); err != nil {
		t.Fatal(err)
	}

	fake := &fakeCloudflare{
		zoneStatus: "pending",
		records: []cloudflare.DNSRecord{
			{ID: "r-www", Type: "A", Name: "www.example.com", Content: "192.0.2.99", TTL: 300},
			{ID: "r-keep", Type: "TXT", Name: "app.example.com", Content: "v=keep", TTL: 300},
			{ID: "r-extra", Type: "A", Name: "extra.example.com", Content: "192.0.2.50", TTL: 300},
		},
		failContent: "192.0.2.30",
	}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-token")
	t.Setenv("CLOUDFLARE_API_URL", srv.URL)

	var dryOut bytes.Buffer
	if err := cfCommand(t.Context(), []string{"sync", "app.example.com", "--dry-run"}, getenv, &dryOut); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if _, calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("dry run wrote to the fake API: %v", calls)
	}
	dryText := dryOut.String()
	for _, want := range []string{
		"would create A app -> 192.0.2.10",
		"would update A www -> 192.0.2.20",
		"TXT app -> v=keep unchanged",
		"would create A fail -> 192.0.2.30",
		"dry run: would change 3 dns record(s) across 1 domain(s)",
	} {
		if !strings.Contains(dryText, want) {
			t.Errorf("dry-run output missing %q:\n%s", want, dryText)
		}
	}

	var setupOut bytes.Buffer
	if err := cfCommand(t.Context(), []string{"setup", "new.example.com", "--dry-run"}, getenv, &setupOut); err != nil {
		t.Fatalf("setup dry run: %v", err)
	}
	if !strings.Contains(setupOut.String(), "would create zone new.example.com") {
		t.Errorf("setup dry-run output = %q", setupOut.String())
	}
	if _, calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("setup dry run wrote to the fake API: %v", calls)
	}

	var out bytes.Buffer
	err = cfCommand(t.Context(), []string{"sync", "app.example.com"}, getenv, &out)
	if err == nil || !strings.Contains(err.Error(), "one or more domains failed to sync") {
		t.Fatalf("partial failure error = %v, want domain failure", err)
	}
	if !strings.Contains(out.String(), "synced 2 dns record(s) across 1 domain(s)") {
		t.Errorf("partial failure output = %q", out.String())
	}
	records, calls := fake.snapshot()
	for _, call := range calls {
		if strings.HasPrefix(call, "DELETE") {
			t.Errorf("sync attempted a delete: %q", call)
		}
	}
	byID := map[string]cloudflare.DNSRecord{}
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	if rec := byID["r-www"]; rec.Content != "192.0.2.20" {
		t.Errorf("www record content = %q, want updated 192.0.2.20", rec.Content)
	}
	if rec := byID["r-keep"]; rec.Content != "v=keep" {
		t.Errorf("unchanged record = %+v", rec)
	}
	if rec, ok := byID["r-extra"]; !ok || rec.Content != "192.0.2.50" {
		t.Errorf("extra record was modified or deleted: %+v", byID["r-extra"])
	}
	if _, ok := byID["r-created-app"]; !ok {
		t.Errorf("created app record missing: %+v", records)
	}
	if _, ok := byID["r-created-fail"]; ok {
		t.Errorf("failed record was created: %+v", records)
	}

	// An active Cloudflare zone serves the detected answers itself; syncing
	// them back would create apex A/AAAA records pointing at Cloudflare edge
	// IPs. Both dry-run and live sync refuse without writing.
	fake.mu.Lock()
	fake.zoneStatus = "active"
	fake.mu.Unlock()
	beforeActive := len(calls)
	for _, args := range [][]string{{"sync", "app.example.com", "--dry-run"}, {"sync", "app.example.com"}} {
		var activeOut bytes.Buffer
		err := cfCommand(t.Context(), args, getenv, &activeOut)
		if err == nil || !strings.Contains(err.Error(), "one or more domains failed to sync") || !strings.Contains(err.Error(), "active on Cloudflare") || !strings.Contains(err.Error(), "refusing to write") {
			t.Errorf("active zone %v err = %v, want refusal cause", args, err)
		}
		if !strings.Contains(activeOut.String(), "0 dns record(s)") {
			t.Errorf("active zone %v output = %q, want zero changed records", args, activeOut.String())
		}
	}
	if _, afterCalls := fake.snapshot(); len(afterCalls) != beforeActive {
		t.Errorf("active zone sync wrote to the API: before=%d after=%d", beforeActive, len(afterCalls))
	}
}
