package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestIssueAttachmentsEndpoint(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	engine := New(Deps{DB: pool, Store: st, DataDir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ts := testServer{t: t, engine: engine, pool: pool}
	cookies := setupOwner(t, ts)

	issue, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "dddddddddddddddddddddddddddddddd", OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(),
		Level: "error", Message: "Attachment issue", GroupKey: "exc:attachment", GroupingVersion: 1, Title: "Attachment issue",
	})
	if err != nil {
		t.Fatal(err)
	}
	blob := []byte("attachment blob bytes")
	hash, rel, err := apperrors.SaveAttachmentBlob(ctx, blobstore.Local(dir), store.DefaultProjectID, blob)
	if err != nil {
		t.Fatal(err)
	}
	att, err := st.SaveErrorAttachment(ctx, store.ErrorAttachmentInput{
		EventID: "dddddddddddddddddddddddddddddddd", Filename: "screen.png", ContentType: "image/png",
		AttachmentType: "event.attachment", SizeBytes: int64(len(blob)), SHA256: hash, BlobPath: rel,
	})
	if err != nil {
		t.Fatal(err)
	}

	w, body := ts.do(http.MethodGet, "/api/v1/issues/"+issue.ID+"/attachments", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list attachments status=%d body=%s", w.Code, w.Body.String())
	}
	list := body["attachments"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["filename"] != "screen.png" {
		t.Fatalf("attachments = %#v", list)
	}
	if _, leaked := list[0].(map[string]any)["blobPath"]; leaked {
		t.Fatal("attachment response leaked blob path")
	}

	srv := httptest.NewServer(engine)
	defer srv.Close()
	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	resp, raw := get("/api/v1/attachments/" + att.ID)
	if resp.StatusCode != http.StatusOK || string(raw) != string(blob) {
		t.Fatalf("download status=%d body=%q", resp.StatusCode, raw)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download headers = %v", resp.Header)
	}
	if resp.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("download content type = %q", resp.Header.Get("Content-Type"))
	}

	// Missing issue and unknown attachment return 404.
	if w, _ := ts.do(http.MethodGet, "/api/v1/issues/issue_missing/attachments", "", nil, cookies); w.Code != http.StatusNotFound {
		t.Fatalf("missing issue status=%d", w.Code)
	}
	if resp, _ := get("/api/v1/attachments/att_missing"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing attachment status=%d", resp.StatusCode)
	}

	// A removed blob returns 404 without disclosing paths.
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
	if resp, _ := get("/api/v1/attachments/" + att.ID); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing blob status=%d", resp.StatusCode)
	}

	// Unauthenticated access is denied.
	resp, _ = http.Get(srv.URL + "/api/v1/attachments/" + att.ID)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous attachment status=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestIssueAttachmentDownloadUsesConfiguredBlobStore(t *testing.T) {
	ctx := context.Background()
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	if _, err := ts.pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	blobs := &replayMemoryBlobs{}
	ts.engine = New(Deps{DB: ts.pool, Store: store.New(ts.pool), Blobs: blobs, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	st := store.New(ts.pool)
	issue, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "dddddddddddddddddddddddddddddd01", OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(),
		Level: "error", Message: "Blob attachment issue", GroupKey: "exc:blob-attachment", GroupingVersion: 1, Title: "Blob attachment issue",
	})
	if err != nil {
		t.Fatal(err)
	}
	blob := []byte("remote attachment bytes")
	hash, rel, err := apperrors.SaveAttachmentBlob(ctx, blobs, store.DefaultProjectID, blob)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := blobs.data[rel]; !ok {
		t.Fatalf("attachment not written through configured blob store: %v", blobs.putKeys)
	}
	att, err := st.SaveErrorAttachment(ctx, store.ErrorAttachmentInput{
		EventID: "dddddddddddddddddddddddddddddd01", Filename: "screen.png", ContentType: "image/png",
		AttachmentType: "event.attachment", SizeBytes: int64(len(blob)), SHA256: hash, BlobPath: rel,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()
	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}
	resp, raw := get("/api/v1/attachments/" + att.ID)
	if resp.StatusCode != http.StatusOK || string(raw) != string(blob) {
		t.Fatalf("remote attachment download status=%d body=%q", resp.StatusCode, raw)
	}
	// Removing the blob from the configured store makes the download 404.
	if err := blobs.Delete(ctx, rel); err != nil {
		t.Fatal(err)
	}
	if resp, _ := get("/api/v1/attachments/" + att.ID); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing blob download status=%d, want 404", resp.StatusCode)
	}
	_ = issue
}
