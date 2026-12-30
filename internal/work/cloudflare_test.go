package work

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
	"github.com/Dvorinka/crowsnest/internal/track"
)

type fakeCFSyncAPI struct {
	mu      sync.Mutex
	records []cloudflare.DNSRecord
	calls   int
}

func (f *fakeCFSyncAPI) setRecords(recs []cloudflare.DNSRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = recs
}

func (f *fakeCFSyncAPI) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		recs := append([]cloudflare.DNSRecord(nil), f.records...)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records" {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": recs})
			return
		}
		http.NotFound(w, r)
	}
}

func TestCloudflareSyncUsesTwoObservationConfirmation(t *testing.T) {
	ctx := store.WithProject(context.Background(), store.DefaultProjectID)
	pool := testdb.New(t)
	st := store.New(pool).ForProject(store.DefaultProjectID).ForWorkspace(store.DefaultWorkspaceID)
	domain, err := st.CreateDomain(ctx, "sync.example.com", "sync.example.com", "example.com", "token-sync", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Initial confirmed DNS observation.
	initial := json.RawMessage(`{"records":[{"type":"A","name":"sync.example.com","value":"192.0.2.10","ttl":300}],"nameservers":["ns1.example.net"],"dnssec":false,"resolver":"cloudflare"}`)
	if _, _, err := track.ConfirmSnapshot(ctx, st, domain.ID, "dns", initial); err != nil {
		t.Fatal(err)
	}
	fake := &fakeCFSyncAPI{records: []cloudflare.DNSRecord{
		{ID: "r1", Type: "A", Name: "sync.example.com", Content: "192.0.2.10", TTL: 300},
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	secret := "0123456789abcdef0123456789abcdef"
	cipher, hint, err := cloudflare.EncryptToken(secret, "cf-sync-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertCloudflareCredential(ctx, cipher, hint, srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertCloudflareZone(ctx, store.CloudflareZone{
		ZoneID: "z1", ZoneName: "sync.example.com", Status: "active",
		NameServers: []string{"ns1.example.net"}, DomainID: domain.ID, Tracked: true,
	}); err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Store: st, SecretKey: secret, AllowPrivate: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	run := func() error {
		return deps.cloudflareSync(ctx, jobs.Job{
			Kind: "cloudflare.sync", WorkspaceID: store.DefaultWorkspaceID,
			Payload: json.RawMessage(`{"project_id":"proj_default"}`),
		})
	}

	// First sync matches the confirmed snapshot: confirmed, no pending change.
	if err := run(); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if _, err := st.LatestSnapshotState(ctx, domain.ID, "dns", "pending"); err == nil {
		t.Fatal("identical sync created a pending snapshot")
	}

	// Cloudflare DNS changes: first observation is pending only.
	fake.setRecords([]cloudflare.DNSRecord{
		{ID: "r1", Type: "A", Name: "sync.example.com", Content: "192.0.2.20", TTL: 300},
	})
	if err := run(); err != nil {
		t.Fatalf("change sync 1: %v", err)
	}
	if _, err := st.LatestSnapshotState(ctx, domain.ID, "dns", "pending"); err != nil {
		t.Fatalf("first changed observation was not pending: %v", err)
	}
	changes, err := st.ListDomainChanges(ctx, domain.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("one-off observation produced confirmed changes: %+v", changes)
	}
	// Second matching observation confirms the change through the existing path.
	if err := run(); err != nil {
		t.Fatalf("change sync 2: %v", err)
	}
	changes, err = st.ListDomainChanges(ctx, domain.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) == 0 {
		t.Fatal("second matching observation did not confirm a domain change")
	}
	found := false
	for _, c := range changes {
		if c.Section == "dns" && strings.Contains(c.Path, "records") {
			found = true
		}
	}
	if !found {
		t.Fatalf("dns change path missing: %+v", changes)
	}
	// A third identical sync produces no new change rows.
	before := len(changes)
	if err := run(); err != nil {
		t.Fatalf("change sync 3: %v", err)
	}
	after, err := st.ListDomainChanges(ctx, domain.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != before {
		t.Fatalf("unchanged sync added change rows: before=%d after=%d", before, len(after))
	}
	// Zone sync state recorded.
	zones, err := st.ListCloudflareZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].LastSyncedAt == nil {
		t.Fatalf("zone sync state = %+v err=%v", zones, err)
	}
}
