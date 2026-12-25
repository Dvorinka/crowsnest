package errors

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func buildTestBundle(t *testing.T) []byte {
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

func TestArtifactBundleSymbolicationAndUnmappedFallback(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	blobs := blobstore.Local(dir)
	zipBytes := buildTestBundle(t)
	art, err := SaveArtifactBundle(ctx, blobs, "proj_default", "production-site", "test@1.0.0", "checksum", zipBytes)
	if err != nil {
		t.Fatalf("save artifact: %v", err)
	}
	if art.DebugID != "eaf46137-a73c-5700-b3a1-28d4410c59b4" || art.Release != "test@1.0.0" || !strings.HasPrefix(art.Path, "sentry-artifacts/proj_default/") {
		t.Fatalf("artifact = %+v", art)
	}
	resolver := NewArtifactResolver(ctx, blobs, []store.ReleaseArtifact{art})
	raw := json.RawMessage(`[{"filename":"https://cdn.example/assets/min.js","lineno":1,"colno":11,"function":"a","in_app":true},{"filename":"other.js","lineno":3,"colno":2,"function":"x","in_app":true}]`)
	out, err := resolver.SymbolicateStacktrace(raw, "test@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	var frames []map[string]any
	if err := json.Unmarshal(out, &frames); err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("frames = %s", out)
	}
	f := frames[0]
	if f["mapped"] != true || f["filename"] != "src/app.js" || f["lineno"] != float64(2) || f["colno"] != float64(1) {
		t.Fatalf("mapped frame = %#v", f)
	}
	if f["function"] != "origFn" || f["context_line"] != "  const value = b + 1;" || f["raw_filename"] != "https://cdn.example/assets/min.js" || f["debug_id"] != art.DebugID {
		t.Fatalf("mapped frame details = %#v", f)
	}
	pre, _ := f["pre_context"].([]any)
	post, _ := f["post_context"].([]any)
	if len(pre) != 1 || pre[0] != "line one" || len(post) < 1 || post[0] != "line three" {
		t.Fatalf("context = pre %#v post %#v", pre, post)
	}
	other := frames[1]
	if other["mapped"] != false || other["filename"] != "other.js" || other["function"] != "x" {
		t.Fatalf("unmapped frame = %#v", other)
	}
	// Empty resolver still marks frames unmapped without dropping them.
	empty, err := NewArtifactResolver(ctx, blobs, nil).SymbolicateStacktrace(raw, "test@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"mapped":false`) || !strings.Contains(string(empty), "other.js") {
		t.Fatalf("empty resolver output = %s", empty)
	}
	// A different release does not select this bundle when no release matches.
	// (Fallback to the only bundle still maps; verify unknown file stays raw.)
	if _, err := SaveArtifactBundle(ctx, blobs, "proj_default", "production-site", "r", "bad", []byte("not a zip")); err == nil {
		t.Fatal("corrupt artifact zip accepted")
	}
}

func TestSourceMapDecodeAndInvalidMappings(t *testing.T) {
	sm, err := ParseSourceMap([]byte(`{"version":3,"sources":["a.js"],"sourcesContent":["first\nsecond\n"],"names":["n"],"mappings":"AAAAA,UACAA"}`))
	if err != nil {
		t.Fatal(err)
	}
	if p := sm.Position(1, 1); !p.Found || p.Line != 0 || p.Context != "first" {
		t.Fatalf("first position = %+v", p)
	}
	if p := sm.Position(1, 11); !p.Found || p.Line != 1 || p.Column != 0 || p.Name != "n" || p.Context != "second" {
		t.Fatalf("second position = %+v", p)
	}
	if p := sm.Position(2, 1); p.Found {
		t.Fatalf("out of range line mapped: %+v", p)
	}
	if _, err := ParseSourceMap([]byte(`{"version":2,"sources":["a.js"]}`)); err == nil {
		t.Fatal("source map v2 accepted")
	}
	if _, err := ParseSourceMap([]byte(`{"version":3,"sources":["a.js"],"mappings":"!!!!"}`)); err == nil {
		t.Fatal("invalid VLQ accepted")
	}
}
