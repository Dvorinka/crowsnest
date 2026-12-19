package track

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestConfirmSnapshotNeedsTwoMatchingObservations(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	d, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	one := json.RawMessage(`{"records":[{"type":"A","name":"example.com","value":"192.0.2.1","ttl":300}]}`)
	two := json.RawMessage(`{"records":[{"type":"A","name":"example.com","value":"192.0.2.2","ttl":300}]}`)
	twoOtherTTL := json.RawMessage(`{"records":[{"type":"A","name":"example.com","value":"192.0.2.2","ttl":30}]}`)

	if _, changed, err := ConfirmSnapshot(ctx, st, d.ID, "dns", one); err != nil || changed {
		t.Fatalf("baseline changed=%v err=%v", changed, err)
	}
	if _, changed, err := ConfirmSnapshot(ctx, st, d.ID, "dns", two); err != nil || changed {
		t.Fatalf("first differing observation must stay pending changed=%v err=%v", changed, err)
	}
	snap, err := st.LatestSnapshot(ctx, d.ID, "dns")
	if err != nil || snap.State != "pending" {
		t.Fatalf("latest snapshot state %#v err=%v", snap, err)
	}
	if _, changed, err := ConfirmSnapshot(ctx, st, d.ID, "dns", twoOtherTTL); err != nil || !changed {
		t.Fatalf("second matching observation (TTL ignored) changed=%v err=%v", changed, err)
	}
	changes, err := st.ListDomainChanges(ctx, d.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "records" {
		t.Fatalf("changes %#v", changes)
	}
}

func TestCanonicalDropsAcmeChallengeAndDynamicHeaders(t *testing.T) {
	a := json.RawMessage(`{"records":[{"type":"TXT","name":"_acme-challenge.example.com","value":"one"},{"type":"A","name":"example.com","value":"192.0.2.1","ttl":300}]}`)
	b := json.RawMessage(`{"records":[{"type":"TXT","name":"_acme-challenge.example.com","value":"two"},{"type":"A","name":"example.com","value":"192.0.2.1","ttl":30}]}`)
	_, ha, err := Canonical("dns", a)
	if err != nil {
		t.Fatal(err)
	}
	_, hb, err := Canonical("dns", b)
	if err != nil {
		t.Fatal(err)
	}
	if ha != hb {
		t.Fatalf("ACME challenge and TTL noise changed hash: %s != %s", ha, hb)
	}
}
