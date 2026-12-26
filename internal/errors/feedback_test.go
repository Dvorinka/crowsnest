package errors

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestDrainerTurnsSentryFeedbackIntoInboxConversation(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'inbox'`); err != nil {
		t.Fatal(err)
	}
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	payload := `{"event_id":"ffffffffffffffffffffffffffffffff","contexts":{"feedback":{"message":"Checkout button does nothing","name":"Alice","contact_email":"alice@example.test","session_id":"sess-1","url":"https://shop.example/checkout"}}}`
	if err := sp.Append(SentryRecord{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "feedback", EventID: "ffffffffffffffffffffffffffffffff", ReceivedAt: now, Payload: json.RawMessage(payload)}); err != nil {
		t.Fatal(err)
	}
	d := &Drainer{Store: st}
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	scoped := st.ForProject(store.DefaultProjectID)
	convs, err := scoped.ListConversations(ctx, "", "", "", "", 10)
	if err != nil || len(convs) != 1 {
		t.Fatalf("conversations = %+v (%v)", convs, err)
	}
	conv, err := scoped.GetConversation(ctx, convs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.Channel != "sentry_feedback" || conv.Subject != "Sentry feedback from Alice" || len(conv.Messages) != 1 {
		t.Fatalf("feedback conversation = %+v", conv)
	}
	if conv.Messages[0].Body != "Checkout button does nothing" || conv.Messages[0].AuthorKind != "customer" {
		t.Fatalf("feedback message = %+v", conv.Messages[0])
	}
	if conv.Customer == nil || conv.Customer.Email != "alice@example.test" {
		t.Fatalf("feedback customer = %+v", conv.Customer)
	}
	// A second identical feedback envelope is deduplicated by feedback id.
	if err := sp.Append(SentryRecord{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "feedback", EventID: "ffffffffffffffffffffffffffffffff", ReceivedAt: now.Add(time.Minute), Payload: json.RawMessage(payload)}); err != nil {
		t.Fatal(err)
	}
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain duplicate n=%d err=%v", n, err)
	}
	conv, _ = scoped.GetConversation(ctx, convs[0].ID)
	if len(conv.Messages) != 1 {
		t.Fatalf("duplicate feedback stored: %d messages", len(conv.Messages))
	}
}
