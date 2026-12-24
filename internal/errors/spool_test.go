package errors

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/spool"
)

func TestSentrySpoolScrubsBeforeDiskAndSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	sp, err := OpenSentrySpool(dir, 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	rec := SentryRecord{
		ProjectID: "proj_default", WorkspaceID: "ws_default", KeyID: "errk_1", Kind: "event",
		EventID: "evt-1", ReceivedAt: time.Now().UTC(),
		Payload: json.RawMessage(`{"event_id":"evt-1","message":"login","request":{"headers":{"Authorization":"Bearer topsecretvalue","Cookie":"sid=secretcookie"}},"extra":{"password":"hunter2"}}`),
	}
	if err := sp.Append(rec); err != nil {
		t.Fatal(err)
	}
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}
	// No raw secret may appear in any spool segment file.
	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, secret := range []string{"topsecretvalue", "secretcookie", "hunter2"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("spool file %s contains secret %q", path, secret)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sp2, err := OpenSentrySpool(dir, 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp2.Close()
	var got []SentryRecord
	n, err := sp2.Drain(context.Background(), func(r SentryRecord) error {
		got = append(got, r)
		return nil
	})
	if err != nil || n != 1 || len(got) != 1 {
		t.Fatalf("drain n=%d got=%d err=%v", n, len(got), err)
	}
	if got[0].EventID != "evt-1" || got[0].ProjectID != "proj_default" || strings.Contains(string(got[0].Payload), "topsecretvalue") {
		t.Fatalf("record = %+v payload=%s", got[0], got[0].Payload)
	}
	n, err = sp2.Drain(context.Background(), func(SentryRecord) error { return nil })
	if err != nil || n != 0 {
		t.Fatalf("second drain n=%d err=%v", n, err)
	}
}

func TestSentrySpoolFullAndFailedDrainKeepRecord(t *testing.T) {
	dir := t.TempDir()
	// Open a deliberately tiny spool: one record fits, a second triggers full.
	sp, err := OpenSentrySpool(dir, 900, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	msg := strings.Repeat("x", 350)
	payload, _ := json.Marshal(map[string]any{"event_id": "evt-a", "message": msg})
	rec := SentryRecord{ProjectID: "proj_default", Kind: "event", EventID: "evt-a", Payload: payload}
	if err := sp.Append(rec); err != nil {
		t.Fatal(err)
	}
	if err := sp.Append(rec); !errorsIs(err, spool.ErrFull) {
		t.Fatalf("second append error = %v, want spool.ErrFull", err)
	}
	// A failing handler does not consume the record.
	if _, err := sp.Drain(context.Background(), func(SentryRecord) error { return context.DeadlineExceeded }); err == nil {
		t.Fatal("failing drain returned nil")
	}
	n, err := sp.Drain(context.Background(), func(SentryRecord) error { return nil })
	if err != nil || n != 1 {
		t.Fatalf("after failed drain n=%d err=%v", n, err)
	}
}

func errorsIs(err, target error) bool {
	return err == target || (err != nil && strings.Contains(err.Error(), target.Error()))
}
