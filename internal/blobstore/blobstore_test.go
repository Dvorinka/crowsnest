package blobstore

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestLocalPutGetDeleteListAndTraversal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := Local(root)

	if err := store.Put(ctx, "replays/proj/sess/b.json.gz", []byte("bravo")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "replays/proj/sess/a.json.gz", []byte("alpha")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "other/item.txt", []byte("other")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "replays/proj/sess/a.json.gz")
	if err != nil || string(got) != "alpha" {
		t.Fatalf("get = %q, %v", got, err)
	}
	// Overwrite is atomic and returns the new content only.
	if err := store.Put(ctx, "replays/proj/sess/a.json.gz", []byte("alpha-2")); err != nil {
		t.Fatal(err)
	}
	got, err = store.Get(ctx, "replays/proj/sess/a.json.gz")
	if err != nil || string(got) != "alpha-2" {
		t.Fatalf("overwritten get = %q, %v", got, err)
	}
	if _, err := store.Get(ctx, "missing/key"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get err = %v, want ErrNotFound", err)
	}

	keys, err := store.List(ctx, "replays/proj/sess/")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"replays/proj/sess/a.json.gz", "replays/proj/sess/b.json.gz"}
	if fmt.Sprint(keys) != fmt.Sprint(want) {
		t.Fatalf("list = %v, want %v", keys, want)
	}
	if keys, err := store.List(ctx, "nope/"); err != nil || len(keys) != 0 {
		t.Fatalf("missing prefix list = %v, %v", keys, err)
	}

	for _, key := range []string{"", "/abs", "../escape", "a/../../escape", "a//b", "a/./b", "a/..", "a/", `a\b`, "a\x00b"} {
		if err := store.Put(ctx, key, []byte("x")); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("put key %q err = %v, want ErrInvalidKey", key, err)
		}
		if _, err := store.Get(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("get key %q err = %v, want ErrInvalidKey", key, err)
		}
		if err := store.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("delete key %q err = %v, want ErrInvalidKey", key, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "..", "escape")); err == nil {
		t.Fatal("traversal key created a file outside the root")
	}
	if _, err := os.Stat(filepath.Join(root, "replays", "proj", "sess", "a.json.gz")); err != nil {
		t.Fatalf("expected on-disk layout under root: %v", err)
	}

	if err := store.Delete(ctx, "replays/proj/sess/a.json.gz"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "replays/proj/sess/a.json.gz"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if _, err := store.Get(ctx, "replays/proj/sess/a.json.gz"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted get err = %v", err)
	}

	if err := store.DeletePrefix(ctx, "replays/proj/"); err != nil {
		t.Fatal(err)
	}
	if keys, _ := store.List(ctx, "replays/"); len(keys) != 0 {
		t.Fatalf("keys after prefix delete: %v", keys)
	}
	if _, err := os.Stat(filepath.Join(root, "replays", "proj", "sess")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty session dir not removed: %v", err)
	}
	if _, err := store.Get(ctx, "other/item.txt"); err != nil {
		t.Fatalf("unrelated key removed: %v", err)
	}
	// Traversal prefixes are rejected.
	for _, prefix := range []string{"/abs/", "../x/", "a/../b/"} {
		if _, err := store.List(ctx, prefix); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("list prefix %q err = %v", prefix, err)
		}
		if err := store.DeletePrefix(ctx, prefix); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("delete prefix %q err = %v", prefix, err)
		}
	}
}

func TestOpenEmptyReturnsLocal(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.(*LocalStore); !ok {
		t.Fatalf("Open empty = %T, want *LocalStore", store)
	}
	if err := store.Put(context.Background(), "a/b.txt", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "b.txt")); err != nil {
		t.Fatalf("local Open did not root at dataDir: %v", err)
	}
}

type fakeS3 struct {
	t         *testing.T
	access    string
	secret    string
	bucket    string
	region    string
	pageSize  int
	mu        sync.Mutex
	objects   map[string][]byte
	failPutAt int
	putCount  int
	requests  int
}

type listBucketResp struct {
	XMLName               xml.Name        `xml:"ListBucketResult"`
	IsTruncated           bool            `xml:"IsTruncated"`
	Contents              []listObjectXML `xml:"Contents"`
	NextContinuationToken string          `xml:"NextContinuationToken,omitempty"`
}

type listObjectXML struct {
	Key string `xml:"Key"`
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests++
	f.mu.Unlock()

	auth := r.Header.Get("Authorization")
	wantCred := "Credential=" + f.access + "/"
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") ||
		!strings.Contains(auth, wantCred) ||
		!strings.Contains(auth, "/"+f.region+"/s3/aws4_request") ||
		r.Header.Get("X-Amz-Date") == "" ||
		r.Header.Get("X-Amz-Content-Sha256") == "" {
		f.t.Errorf("invalid authorization header for %s %s: %q", r.Method, r.URL.String(), auth)
		http.Error(w, "bad auth", http.StatusForbidden)
		return
	}
	prefixPath := "/" + f.bucket
	if r.URL.Path != prefixPath && !strings.HasPrefix(r.URL.Path, prefixPath+"/") {
		f.t.Errorf("expected path-style bucket path %q, got %q", prefixPath, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefixPath)
	key = strings.TrimPrefix(key, "/")
	body, readErr := io.ReadAll(r.Body)
	if readErr != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	if r.Header.Get("X-Amz-Content-Sha256") != sha256Hex(body) {
		f.t.Errorf("payload hash mismatch for %s %s", r.Method, r.URL.Path)
		http.Error(w, "bad payload hash", http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		f.putCount++
		if f.failPutAt > 0 && f.putCount == f.failPutAt {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("secret " + f.secret + " bucket " + f.bucket))
			return
		}
		f.objects[key] = append([]byte(nil), body...)
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		if r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			keys := make([]string, 0, len(f.objects))
			for k := range f.objects {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			start := 0
			if tok := r.URL.Query().Get("continuation-token"); tok != "" {
				n, err := strconv.Atoi(tok)
				if err != nil || n < 0 || n > len(keys) {
					http.Error(w, "bad token", http.StatusBadRequest)
					return
				}
				start = n
			}
			pageSize := f.pageSize
			if pageSize <= 0 {
				pageSize = len(keys) + 1
			}
			end := start + pageSize
			if end > len(keys) {
				end = len(keys)
			}
			resp := listBucketResp{IsTruncated: end < len(keys)}
			for _, k := range keys[start:end] {
				resp.Contents = append(resp.Contents, listObjectXML{Key: k})
			}
			if resp.IsTruncated {
				resp.NextContinuationToken = strconv.Itoa(end)
			}
			w.Header().Set("Content-Type", "application/xml")
			_ = xml.NewEncoder(w).Encode(resp)
			return
		}
		val, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(val)
	case http.MethodDelete:
		if _, ok := f.objects[key]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func newFakeS3Server(t *testing.T, pageSize int) (*fakeS3, *httptest.Server) {
	t.Helper()
	fake := &fakeS3{
		t: t, access: "AKIAFIXTURE", secret: "s3-secret-value",
		bucket: "crowsnest-bucket", region: "eu-west-1",
		pageSize: pageSize, objects: map[string][]byte{},
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return fake, srv
}

func s3TestURL(srv *httptest.Server, fake *fakeS3) string {
	host := strings.TrimPrefix(srv.URL, "http://")
	return "s3://" + fake.access + ":" + fake.secret + "@" + host + "/" + fake.bucket + "?region=" + fake.region + "&path_style=1&insecure=1"
}

func TestS3RoundTripPaginationPrefixDeleteAndRedaction(t *testing.T) {
	ctx := context.Background()
	fake, srv := newFakeS3Server(t, 2)
	rawURL := s3TestURL(srv, fake)
	store, err := Open("/unused", rawURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.(*S3Store); !ok {
		t.Fatalf("Open s3 = %T", store)
	}
	for _, key := range []string{"a/1.txt", "a/2.txt", "a/3.txt", "a/4.txt", "a/5.txt", "b/1.txt", "space dir/a b.txt"} {
		if err := store.Put(ctx, key, []byte("value:"+key)); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	got, err := store.Get(ctx, "space dir/a b.txt")
	if err != nil || string(got) != "value:space dir/a b.txt" {
		t.Fatalf("get spaced key = %q, %v", got, err)
	}
	if _, err := store.Get(ctx, "a/missing.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get err = %v", err)
	}
	// Pagination: 7 total keys with pageSize 2 must return all 7.
	all, err := store.List(ctx, "")
	if err != nil || len(all) != 7 {
		t.Fatalf("list all = %v, %v", all, err)
	}
	prefixed, err := store.List(ctx, "a/")
	if err != nil || fmt.Sprint(prefixed) != "[a/1.txt a/2.txt a/3.txt a/4.txt a/5.txt]" {
		t.Fatalf("list prefix = %v, %v", prefixed, err)
	}
	if err := store.Put(ctx, "a/2.txt", []byte("updated")); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get(ctx, "a/2.txt"); string(got) != "updated" {
		t.Fatalf("overwritten s3 key = %q", got)
	}
	if err := store.Delete(ctx, "a/2.txt"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "a/2.txt"); err != nil {
		t.Fatalf("idempotent s3 delete: %v", err)
	}
	if err := store.DeletePrefix(ctx, "a/"); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.List(ctx, "")
	if err != nil || fmt.Sprint(remaining) != "[b/1.txt space dir/a b.txt]" {
		t.Fatalf("remaining = %v, %v", remaining, err)
	}
	for _, key := range []string{"../escape", "/abs", "a//b"} {
		if err := store.Put(ctx, key, []byte("x")); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("s3 invalid key %q err = %v", key, err)
		}
	}

	// Redaction: URL, invalid URL errors, transport errors and status bodies never leak secrets.
	redacted := RedactURL(rawURL)
	if strings.Contains(redacted, fake.secret) || strings.Contains(redacted, fake.access) || strings.Contains(redacted, fake.bucket) {
		t.Fatalf("RedactURL leaked credentials or bucket: %q", redacted)
	}
	if !strings.Contains(redacted, strings.TrimPrefix(srv.URL, "http://")) {
		t.Fatalf("RedactURL missing host: %q", redacted)
	}
	for _, bad := range []string{
		"s3://" + fake.access + ":" + fake.secret + "@host",
		"s3://" + fake.access + ":" + fake.secret + "@",
		"not-a-url:" + fake.secret,
	} {
		_, err := Open("", bad)
		if err == nil {
			t.Fatalf("Open(%q) succeeded", bad)
		}
		msg := err.Error()
		for _, leak := range []string{fake.secret, fake.access, fake.bucket} {
			if strings.Contains(msg, leak) {
				t.Fatalf("Open error leaked %q: %q", leak, msg)
			}
		}
	}

	fake.mu.Lock()
	fake.failPutAt = fake.putCount + 1
	fake.mu.Unlock()
	if err := store.Put(ctx, "fail/key.txt", []byte("x")); err == nil {
		t.Fatal("expected failing put error")
	} else {
		for _, leak := range []string{fake.secret, fake.access, fake.bucket, "secret ", "bucket "} {
			if strings.Contains(err.Error(), leak) {
				t.Fatalf("status error leaked %q: %q", leak, err.Error())
			}
		}
	}

	// Closed endpoint transport error must not reveal credentials or bucket.
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := strings.Replace(rawURL, strings.TrimPrefix(srv.URL, "http://"), strings.TrimPrefix(closed.URL, "http://"), 1)
	closed.Close()
	badStore, err := Open("", closedURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := badStore.Put(ctx, "a/b.txt", []byte("x")); err == nil {
		t.Fatal("expected transport error")
	} else {
		for _, leak := range []string{fake.secret, fake.access, fake.bucket} {
			if strings.Contains(err.Error(), leak) {
				t.Fatalf("transport error leaked %q: %q", leak, err.Error())
			}
		}
	}
}
