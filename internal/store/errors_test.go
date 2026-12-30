package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestErrorKeysLifecycleAndLookup(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	k, err := s.CreateErrorKey(ctx, "", 120)
	if err != nil {
		t.Fatal(err)
	}
	if k.ID == "" || k.DSNProjectID == 0 || len(k.PublicKey) != 32 || !k.Enabled || k.RateLimitPerMin != 120 {
		t.Fatalf("created key = %+v", k)
	}
	looked, err := s.LookupErrorKey(ctx, k.DSNProjectID, k.PublicKey)
	if err != nil || looked.ID != k.ID || looked.WorkspaceID != DefaultWorkspaceID {
		t.Fatalf("lookup = %+v (%v)", looked, err)
	}
	rot, err := s.RotateErrorKey(ctx, k.ID, "")
	if err != nil || rot.PublicKey == k.PublicKey || rot.DSNProjectID != k.DSNProjectID {
		t.Fatalf("rotated = %+v (%v)", rot, err)
	}
	if _, err := s.LookupErrorKey(ctx, k.DSNProjectID, k.PublicKey); err == nil {
		t.Fatal("old key still authenticates")
	}
	off := false
	if _, err := s.UpdateErrorKey(ctx, k.ID, &off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupErrorKey(ctx, k.DSNProjectID, rot.PublicKey); err == nil {
		t.Fatal("disabled key authenticates")
	}
	list, err := s.ListErrorKeys(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v (%v)", list, err)
	}
	if err := s.DeleteErrorKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
}

func TestIssueLifecycleEventsAndRegression(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	now := time.Now().UTC()
	tags := json.RawMessage(`{"service":"checkout"}`)
	first, created, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-1", GroupKey: "exc:boom", Title: "TypeError: boom", Culprit: "checkout.js",
		Level: "error", Release: "1.0.0", Environment: "prod", DistinctID: "user-1",
		OccurredAt: now, ReceivedAt: now, Tags: tags, Message: "boom",
	})
	if err != nil || !created || first.EventCount != 1 || first.UserCount != 1 || first.Status != "unresolved" {
		t.Fatalf("first insert = %+v created=%v err=%v", first, created, err)
	}
	dup, created, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-1", GroupKey: "exc:boom", Title: "TypeError: boom", Level: "error",
		Release: "1.0.0", Environment: "prod", DistinctID: "user-1", OccurredAt: now, ReceivedAt: now,
	})
	if err != nil || created || dup.ID != first.ID || dup.EventCount != 1 {
		t.Fatalf("duplicate = %+v created=%v err=%v", dup, created, err)
	}
	second, created, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-2", GroupKey: "exc:boom", Title: "TypeError: boom", Level: "error",
		Release: "1.0.0", Environment: "prod", DistinctID: "user-2", OccurredAt: now.Add(time.Minute),
		ReceivedAt: now.Add(time.Minute), Tags: tags,
	})
	if err != nil || created || second.ID != first.ID || second.EventCount != 2 || second.UserCount != 2 {
		t.Fatalf("second = %+v created=%v err=%v", second, created, err)
	}
	resolved := "resolved"
	rel := "1.1.0"
	updated, err := s.UpdateIssue(ctx, first.ID, IssueUpdate{Status: &resolved, ResolvedInRelease: &rel})
	if err != nil || updated.Status != "resolved" || updated.ResolvedAt == nil || updated.ResolvedInRelease != "1.1.0" {
		t.Fatalf("resolved = %+v (%v)", updated, err)
	}
	regressed, created, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-3", GroupKey: "exc:boom", Title: "TypeError: boom", Level: "error",
		Release: "1.1.0", Environment: "prod", DistinctID: "user-1", OccurredAt: now.Add(2 * time.Minute),
		ReceivedAt: now.Add(2 * time.Minute), Tags: tags,
	})
	if err != nil || created || regressed.Status != "regressed" || regressed.RegressedAt == nil || regressed.EventCount != 3 {
		t.Fatalf("regressed = %+v created=%v err=%v", regressed, created, err)
	}
	events, err := s.ListErrorEvents(ctx, first.ID, 10)
	if err != nil || len(events) != 3 || events[0].EventID != "evt-3" {
		t.Fatalf("events = %+v (%v)", events, err)
	}

	// Filters and cursor pagination.
	for i, key := range []string{"exc:one", "exc:two", "exc:three"} {
		if _, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
			EventID: "evt-p" + key, GroupKey: key, Title: "Issue " + key, Level: "warning",
			Environment: "staging", DistinctID: "u", OccurredAt: now.Add(time.Duration(10+i) * time.Minute),
			ReceivedAt: now.Add(time.Duration(10+i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	all, next, err := s.ListIssues(ctx, IssueFilter{Limit: 2})
	if err != nil || len(all) != 2 || next == "" {
		t.Fatalf("page1 = %d next=%q err=%v", len(all), next, err)
	}
	page2, _, err := s.ListIssues(ctx, IssueFilter{Limit: 2, Cursor: next})
	if err != nil || len(page2) != 2 {
		t.Fatalf("page2 = %d err=%v", len(page2), err)
	}
	for _, it := range all {
		if it.ID == page2[0].ID {
			t.Fatalf("cursor returned duplicate issue %s", it.ID)
		}
	}
	filtered, _, err := s.ListIssues(ctx, IssueFilter{Environment: "staging", Level: "warning", Search: "Issue"})
	if err != nil || len(filtered) != 3 {
		t.Fatalf("filtered = %d (%v)", len(filtered), err)
	}
}

func TestReleasesAndSessionHealth(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	rel, created, err := s.EnsureRelease(ctx, "2.0.0")
	if err != nil || !created || rel.Version != "2.0.0" {
		t.Fatalf("ensure = %+v created=%v err=%v", rel, created, err)
	}
	if _, created, err := s.EnsureRelease(ctx, "2.0.0"); err != nil || created {
		t.Fatalf("repeat ensure created=%v err=%v", created, err)
	}
	now := time.Now().UTC()
	for i, sess := range []ReleaseSession{
		{Release: "2.0.0", SessionID: "s1", DistinctID: "u1", Status: "ok", StartedAt: now, ReceivedAt: now},
		{Release: "2.0.0", SessionID: "s2", DistinctID: "u2", Status: "crashed", StartedAt: now.Add(time.Minute), ReceivedAt: now},
		{Release: "2.0.0", SessionID: "s3", DistinctID: "u1", Status: "crashed", StartedAt: now.Add(2 * time.Minute), ReceivedAt: now},
		{Release: "2.0.0", SessionID: "s4", DistinctID: "u3", Status: "errored", StartedAt: now.Add(3 * time.Minute), ReceivedAt: now},
	} {
		_ = i
		if err := s.UpsertReleaseSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	// An older replayed update must not overwrite a newer session state.
	if err := s.UpsertReleaseSession(ctx, ReleaseSession{Release: "2.0.0", SessionID: "s2", DistinctID: "u2", Status: "ok", StartedAt: now.Add(time.Minute), ReceivedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	stats, err := s.ReleaseHealth(ctx, "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Sessions != 4 || stats.CrashedSessions != 2 || stats.TotalUsers != 3 || stats.CrashedUsers != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if strings.TrimSpace(strings.Join([]string{rel.Version}, "")) == "" {
		t.Fatal("unreachable")
	}
	if stats.CrashFreeSessions != 0.5 || stats.CrashFreeUsers < 0.333 || stats.CrashFreeUsers > 0.334 {
		t.Fatalf("crash-free = %+v", stats)
	}
}

func TestPruneErrorEventsByModule(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	old := time.Now().UTC().AddDate(0, 0, -120)
	if _, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "old-evt", GroupKey: "old", Title: "Old", OccurredAt: old, ReceivedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	fresh := time.Now().UTC()
	if _, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "new-evt", GroupKey: "new", Title: "New", OccurredAt: fresh, ReceivedAt: fresh,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1, 'issues', true, '{}'::jsonb, 30) ON CONFLICT (project_id, module) DO UPDATE SET retention_days = 30`, DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneErrorEventsByModule(ctx, 90); err != nil {
		t.Fatal(err)
	}
	var oldCount, newCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM error_events WHERE event_id = 'old-evt'`).Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM error_events WHERE event_id = 'new-evt'`).Scan(&newCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 || newCount != 1 {
		t.Fatalf("pruned counts old=%d new=%d", oldCount, newCount)
	}
}

func TestErrorEventPartitionBoundsFollowUTC(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	// Thirty minutes before a UTC month boundary. Partition bounds parsed in a
	// non-UTC session time zone shift the edge and would reject this row.
	at := time.Date(2030, 3, 31, 23, 30, 0, 0, time.UTC)
	if _, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "boundary-evt", GroupKey: "boundary", Title: "Boundary", OccurredAt: at, ReceivedAt: at,
	}); err != nil {
		t.Fatalf("month-boundary insert: %v", err)
	}
}
