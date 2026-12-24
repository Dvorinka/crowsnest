package errors

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestSaveAttachmentBlobIsDeduplicatedAndConfined(t *testing.T) {
	dir := t.TempDir()
	data := []byte("screenshot bytes")
	hash, rel, err := SaveAttachmentBlob(dir, "proj_default", data)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if hash != hex.EncodeToString(sum[:]) || !strings.HasPrefix(rel, "attachments/proj_default/") {
		t.Fatalf("hash=%s rel=%s", hash, rel)
	}
	abs, err := ResolveAttachmentPath(dir, rel)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(abs)
	if err != nil || string(got) != string(data) {
		t.Fatalf("blob = %q (%v)", got, err)
	}
	info, err := os.Stat(abs)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("blob mode = %v (%v)", info.Mode(), err)
	}
	hash2, rel2, err := SaveAttachmentBlob(dir, "proj_default", data)
	if err != nil || hash2 != hash || rel2 != rel {
		t.Fatalf("dedupe = %s %s (%v)", hash2, rel2, err)
	}
	for _, bad := range []string{"../secret", "/etc/passwd", "attachments/../escape", "sentry-chunks/x"} {
		if _, err := ResolveAttachmentPath(dir, bad); err == nil {
			t.Errorf("path %q should be rejected", bad)
		}
	}
	if _, _, err := SaveAttachmentBlob(dir, "../escape", data); err == nil {
		t.Fatal("unsafe project segment accepted")
	}
	if _, _, err := SaveAttachmentBlob(dir, "proj_default", make([]byte, store.MaxErrorAttachmentBytes+1)); err != ErrAttachmentTooLarge {
		t.Fatalf("oversize err = %v", err)
	}
	if got := sanitizeAttachmentFilename(`..\..\secret\shot.png`); got != "shot.png" {
		t.Fatalf("sanitized filename = %q", got)
	}
}

func TestDrainerStoresSentryAttachmentBlobAndLinksIssue(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	dir := t.TempDir()
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	eventID := "cccccccccccccccccccccccccccccccc"
	event := `{"event_id":"` + eventID + `","message":"Checkout crashed","level":"error"}`
	attachmentBytes := []byte("minidump-bytes")
	attPayload, _ := json.Marshal(map[string]any{
		"filename": "../dump.bin", "contentType": "application/octet-stream", "attachmentType": "event.attachment",
		"size": len(attachmentBytes), "base64": base64.StdEncoding.EncodeToString(attachmentBytes),
	})
	// The attachment arrives before the event to prove it links when the event
	// is stored, and replays are idempotent.
	for _, rec := range []SentryRecord{
		{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "attachment", EventID: eventID, ReceivedAt: now, Payload: attPayload},
		{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "event", EventID: eventID, ReceivedAt: now, Payload: json.RawMessage(event)},
		{ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, Kind: "attachment", EventID: eventID, ReceivedAt: now, Payload: attPayload},
	} {
		if err := sp.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	d := &Drainer{Store: st, DataDir: dir}
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 3 {
		t.Fatalf("drain n=%d err=%v", n, err)
	}
	scoped := st.ForProject(store.DefaultProjectID)
	var issueID, eventDBID string
	if err := pool.QueryRow(ctx, `SELECT id FROM issues WHERE project_id = $1 AND last_event_id = $2`, store.DefaultProjectID, eventID).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM error_events WHERE project_id = $1 AND event_id = $2`, store.DefaultProjectID, eventID).Scan(&eventDBID); err != nil {
		t.Fatal(err)
	}
	attachments, err := scoped.ListErrorAttachments(ctx, issueID)
	if err != nil || len(attachments) != 1 {
		t.Fatalf("attachments = %+v (%v)", attachments, err)
	}
	att := attachments[0]
	if att.IssueID == nil || *att.IssueID != issueID || att.EventID != eventID || att.Filename != "dump.bin" || att.SizeBytes != int64(len(attachmentBytes)) {
		t.Fatalf("attachment = %+v", att)
	}
	sum := sha256.Sum256(attachmentBytes)
	if att.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha = %s", att.SHA256)
	}
	abs, err := ResolveAttachmentPath(dir, att.BlobPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(abs)
	if err != nil || string(got) != string(attachmentBytes) {
		t.Fatalf("stored blob = %q (%v)", got, err)
	}
	// Another project cannot read the metadata or resolve another project's attachment.
	other := st.ForProject("proj_other_attachments")
	if _, err := other.GetErrorAttachment(ctx, att.ID); err == nil {
		t.Fatal("foreign project loaded attachment metadata")
	}
	if list, err := other.ListErrorAttachments(ctx, issueID); err != nil || len(list) != 0 {
		t.Fatalf("foreign project list = %+v (%v)", list, err)
	}
	// Blob path does not escape the data directory.
	if _, err := ResolveAttachmentPath(dir, filepath.Join("..", "escape")); err == nil {
		t.Fatal("traversal blob path resolved")
	}
}
