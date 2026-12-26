package api

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func sourceMapBundleZip(t *testing.T) []byte {
	t.Helper()
	manifest := `{"files":{
		"files/_/_/assets/min.js":{"type":"minified_source","url":"~/assets/min.js","headers":{"sourcemap":"min.js.map"}},
		"files/_/_/assets/min.js.map":{"type":"source_map","url":"~/assets/min.js.map"}},
		"debug_id":"eaf46137-a73c-5700-b3a1-28d4410c59b4","org":"o","project":"production-site","release":"test@1.0.0"}`
	sourceMap := `{"version":3,"file":"min.js","sources":["src/app.js"],"sourcesContent":["line one\n  const value = b + 1;\nline three\n"],"names":["origFn"],"mappings":"AAAAA,UACAA"}`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, body string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", manifest)
	write("files/_/_/assets/min.js", "function a(b){return b+1}\n")
	write("files/_/_/assets/min.js.map", sourceMap)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func doMultipartChunk(t *testing.T, ts testServer, token, filename string, payload []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file_gzip", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/0/chunk-upload/", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	ts.engine.ServeHTTP(w, req)
	return w
}

func TestSentryCLIArtifactBundleUploadAndResymbolication(t *testing.T) {
	pool, st, ts, cookies := newHostsIsolationServer(t)
	// Register the CLI routes on the test engine through the real router is
	// what production uses; ts.engine is replaced below.
	blobs := &replayMemoryBlobs{}
	ts.engine = New(Deps{DB: pool, Store: st, PublicURL: "http://127.0.0.1:8080", DataDir: t.TempDir(), Blobs: blobs, Log: nil})
	write := hostsMutationHeaders(cookies, "proj_default")
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"sentry-cli","scopes":["monitors:write"]}`, write, cookies)
	token := keyResp["token"].(string)
	_, readKeyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"reader","scopes":["monitors:read"]}`, write, cookies)
	readToken := readKeyResp["token"].(string)

	// Seed an event with a minified frame before any map is uploaded.
	scope := st.ForProject("proj_default")
	issue, _, err := scope.InsertErrorEvent(context.Background(), store.ErrorEventInput{
		EventID: "dddddddddddddddddddddddddddddddd", OccurredAt: time.Now().UTC(), ReceivedAt: time.Now().UTC(),
		Level: "error", Release: "test@1.0.0", Environment: "production", Message: "minified boom",
		GroupKey: "exc:minified", GroupingVersion: 1, Title: "TypeError: minified boom", DistinctID: "u1",
		Stacktrace: json.RawMessage(`[{"filename":"https://cdn.example/assets/min.js","lineno":1,"colno":11,"function":"a","in_app":true}]`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated and read-only uploads are rejected.
	w, _ := ts.do(http.MethodGet, "/api/0/organizations/o/chunk-upload/", "", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated chunk info status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodGet, "/api/0/organizations/o/chunk-upload/", "", map[string]string{"Authorization": "Bearer " + readToken}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only chunk info status = %d", w.Code)
	}
	// Chunk upload config advertises the chunk URL and SHA-1 gzip protocol.
	w, body := ts.do(http.MethodGet, "/api/0/organizations/o/chunk-upload/", "", map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusOK || body["url"] == "" || body["hashAlgorithm"] != "sha1" || body["compression"] == nil {
		t.Fatalf("chunk info: %d %s", w.Code, w.Body.String())
	}

	zipData := sourceMapBundleZip(t)
	sum := sha1.Sum(zipData)
	checksum := hex.EncodeToString(sum[:])
	gz := gzipBytes(t, zipData)
	resp := doMultipartChunk(t, ts, token, checksum, gz)
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"state":"ok"`) {
		t.Fatalf("chunk upload: %d %s", resp.Code, resp.Body.String())
	}
	// Wrong checksum is rejected.
	resp = doMultipartChunk(t, ts, token, strings.Repeat("0", 40), gz)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("bad chunk checksum status = %d", resp.Code)
	}
	if resp := doMultipartChunk(t, ts, readToken, checksum, gz); resp.Code != http.StatusForbidden {
		t.Fatalf("read-only chunk upload status = %d", resp.Code)
	}

	auth := map[string]string{"Authorization": "Bearer " + token}
	// Missing chunk reports not_found/missingChunks.
	w, body = ts.do(http.MethodPost, "/api/0/organizations/o/artifactbundle/assemble/", `{"checksum":"`+strings.Repeat("a", 40)+`","chunks":["`+strings.Repeat("a", 40)+`"],"projects":["production-site"],"version":"test@1.0.0"}`, auth, nil)
	if w.Code != http.StatusOK || body["state"] != "not_found" {
		t.Fatalf("missing chunk assemble: %d %s", w.Code, w.Body.String())
	}
	// Wrong project and bad checksum are refused.
	w, _ = ts.do(http.MethodPost, "/api/0/organizations/o/artifactbundle/assemble/", `{"checksum":"`+checksum+`","chunks":["`+checksum+`"],"projects":["missing"],"version":"test@1.0.0"}`, auth, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown project status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/0/organizations/o/artifactbundle/assemble/", `{"checksum":"`+strings.Repeat("b", 40)+`","chunks":["`+checksum+`"],"projects":["production-site"],"version":"test@1.0.0"}`, auth, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad bundle checksum status = %d", w.Code)
	}
	// Successful assemble stores the bundle, creates release metadata and
	// re-symbolicates the waiting event.
	w, body = ts.do(http.MethodPost, "/api/0/organizations/o/artifactbundle/assemble/", `{"checksum":"`+checksum+`","chunks":["`+checksum+`"],"projects":["production-site"],"version":"test@1.0.0"}`, auth, nil)
	if w.Code != http.StatusOK || body["state"] != "created" {
		t.Fatalf("assemble: %d %s", w.Code, w.Body.String())
	}
	arts, err := scope.ListReleaseArtifacts(context.Background(), "artifact_bundle")
	if err != nil || len(arts) != 1 || arts[0].DebugID != "eaf46137-a73c-5700-b3a1-28d4410c59b4" || arts[0].Release != "test@1.0.0" {
		t.Fatalf("artifacts = %+v (%v)", arts, err)
	}
	events, err := scope.ListErrorEvents(context.Background(), issue.ID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %+v (%v)", events, err)
	}
	var frames []map[string]any
	if err := json.Unmarshal(events[0].Stacktrace, &frames); err != nil || len(frames) != 1 {
		t.Fatalf("stacktrace = %s (%v)", events[0].Stacktrace, err)
	}
	if frames[0]["mapped"] != true || frames[0]["filename"] != "src/app.js" || frames[0]["lineno"] != float64(2) || frames[0]["context_line"] != "  const value = b + 1;" {
		t.Fatalf("symbolicated frame = %#v", frames[0])
	}
	rels, err := scope.ListReleases(context.Background())
	if err != nil || len(rels) == 0 {
		t.Fatalf("releases = %+v (%v)", rels, err)
	}
	// No upload credentials leak into response bodies.
	if strings.Contains(w.Body.String(), token) {
		t.Fatal("token leaked in assemble response")
	}
	// Chunks and artifact bundle files went through the configured blob store.
	if _, ok := blobs.data["sentry-chunks/"+checksum]; !ok {
		t.Fatalf("chunk missing from configured blob store; keys = %v", blobs.putKeys)
	}
	artifactPrefix := "sentry-artifacts/proj_default/eaf46137-a73c-5700-b3a1-28d4410c59b4/"
	if _, ok := blobs.data[artifactPrefix+"current"]; !ok {
		t.Fatalf("artifact pointer missing; keys = %v", blobs.putKeys)
	}
	for _, suffix := range []string{"/manifest.json", "/lookup.json", "/files/assets/min.js.map"} {
		found := false
		for key := range blobs.data {
			if strings.HasPrefix(key, artifactPrefix+"generations/") && strings.HasSuffix(key, suffix) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("artifact blob %s missing; keys = %v", suffix, blobs.putKeys)
		}
	}
}
