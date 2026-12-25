package errors

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
)

type failPutStore struct {
	blobstore.Store
	puts   int
	failAt int
}

func (s *failPutStore) Put(ctx context.Context, key string, data []byte) error {
	s.puts++
	if s.failAt > 0 && s.puts == s.failAt {
		return errors.New("injected put failure")
	}
	return s.Store.Put(ctx, key, data)
}

func TestSaveArtifactBundleKeepsOldBundleOnPartialFailure(t *testing.T) {
	ctx := context.Background()
	base := blobstore.Local(t.TempDir())
	fail := &failPutStore{Store: base}
	oldZip := buildTestBundle(t)
	oldArt, err := SaveArtifactBundle(ctx, fail, "proj_default", "production-site", "test@1.0.0", "checksum-old", oldZip)
	if err != nil {
		t.Fatal(err)
	}
	oldLookup, err := LoadArtifactLookup(ctx, base, oldArt.Path)
	if err != nil || len(oldLookup.Minified) == 0 {
		t.Fatalf("old lookup = %+v err=%v", oldLookup, err)
	}
	oldData, err := ReadArtifactFile(ctx, base, oldArt.Path, "files/assets/min.js.map")
	if err != nil || len(oldData) == 0 {
		t.Fatalf("old file missing before replacement: %v", err)
	}

	for failAt := 1; failAt <= 5; failAt++ {
		store := &failPutStore{Store: base, failAt: failAt}
		if _, err := SaveArtifactBundle(ctx, store, "proj_default", "production-site", "test@1.0.0", "checksum-new", oldZip); err == nil {
			t.Fatalf("failAt=%d: save succeeded despite injected failure", failAt)
		}
		lookup, err := LoadArtifactLookup(ctx, base, oldArt.Path)
		if err != nil || len(lookup.Minified) != len(oldLookup.Minified) {
			t.Fatalf("failAt=%d destroyed old lookup: %+v err=%v", failAt, lookup, err)
		}
		data, err := ReadArtifactFile(ctx, base, oldArt.Path, "files/assets/min.js.map")
		if err != nil || len(data) == 0 {
			t.Fatalf("failAt=%d destroyed old bundle file: %v", failAt, err)
		}
	}
	// A complete save atomically switches the pointer and removes old generations.
	ok := &failPutStore{Store: base}
	newArt, err := SaveArtifactBundle(ctx, ok, "proj_default", "production-site", "test@1.0.0", "checksum-new", oldZip)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadArtifactLookup(ctx, base, newArt.Path); err != nil {
		t.Fatalf("new lookup unreadable: %v", err)
	}
	keys, _ := base.List(ctx, "sentry-artifacts/proj_default/eaf46137-a73c-5700-b3a1-28d4410c59b4/generations/")
	gens := map[string]bool{}
	for _, key := range keys {
		rest := strings.TrimPrefix(key, "sentry-artifacts/proj_default/eaf46137-a73c-5700-b3a1-28d4410c59b4/generations/")
		if idx := strings.Index(rest, "/"); idx > 0 {
			gens[rest[:idx]] = true
		}
	}
	if len(gens) != 1 {
		t.Fatalf("generations after complete save = %d (%v), want 1", len(gens), gens)
	}
}
