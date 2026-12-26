//go:build chtest

package telemetry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestReplaySessionsRoundTripAndDelete(t *testing.T) {
	svc := openProductCH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	project := productTestProject("proj_replay")
	other := productTestProject("proj_replay_other")
	now := time.Now().UTC().Truncate(time.Millisecond)
	start := now.Add(-30 * time.Minute)
	end := now.Add(time.Minute)

	s1Start := now.Add(-10 * time.Minute)
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: project, SessionID: "s1", DistinctID: "u1",
		StartedAt: s1Start, EndedAt: now.Add(-9 * time.Minute), DurationMs: 60000,
		PageCount: 3, ClickCount: 5, Browser: "Chrome", Device: "Desktop", Country: "US", ChunkCount: 2,
	}); err != nil {
		t.Fatalf("upsert s1 v1: %v", err)
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: project, SessionID: "s1", DistinctID: "u1",
		StartedAt: s1Start, EndedAt: now.Add(-8 * time.Minute), DurationMs: 120000,
		PageCount: 4, ClickCount: 7, ErrorCount: 1, RageClickCount: 1,
		Browser: "Chrome", Device: "Desktop", Country: "US", ChunkCount: 3,
	}); err != nil {
		t.Fatalf("upsert s1 v2: %v", err)
	}
	// Project carried by request context when ProjectID is empty.
	projectCtx := store.WithProject(ctx, project)
	if err := svc.UpsertReplaySession(projectCtx, ReplaySessionSummary{
		SessionID: "s2", DistinctID: "u2",
		StartedAt: now.Add(-5 * time.Minute), EndedAt: now.Add(-4 * time.Minute), DurationMs: 60000,
		PageCount: 1, ClickCount: 1, Browser: "Safari", Device: "Mobile", Country: "DE", ChunkCount: 1,
	}); err != nil {
		t.Fatalf("upsert s2 via context: %v", err)
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: project, SessionID: "s3", DistinctID: "u3",
		StartedAt: now.Add(-3 * time.Minute), EndedAt: now.Add(-2 * time.Minute), DurationMs: 60000,
		PageCount: 2, ClickCount: 3, RageClickCount: 2, Browser: "Firefox", Country: "FR", ChunkCount: 1,
	}); err != nil {
		t.Fatalf("upsert s3: %v", err)
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: other, SessionID: "os1", DistinctID: "u1",
		StartedAt: now.Add(-5 * time.Minute), EndedAt: now.Add(-4 * time.Minute), DurationMs: 60000,
	}); err != nil {
		t.Fatalf("upsert other: %v", err)
	}

	got, err := svc.GetReplaySession(ctx, project, "s1")
	if err != nil {
		t.Fatalf("get s1: %v", err)
	}
	if got.SessionID != "s1" || got.DistinctID != "u1" || got.PersonID != PersonID(project, "u1") ||
		got.DurationMs != 120000 || got.PageCount != 4 || got.ClickCount != 7 ||
		got.ErrorCount != 1 || got.RageClickCount != 1 || got.ChunkCount != 3 ||
		got.Browser != "Chrome" || got.Device != "Desktop" || got.Country != "US" {
		t.Fatalf("s1 latest row = %+v", got)
	}
	if d := got.EndedAt.Sub(now.Add(-8 * time.Minute)); d < -time.Millisecond || d > time.Millisecond {
		t.Fatalf("s1 endedAt = %v", got.EndedAt)
	}
	if _, err := svc.GetReplaySession(ctx, project, "missing"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing session err = %v, want ErrPersonNotFound", err)
	}
	if _, err := svc.GetReplaySession(ctx, other, "s1"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("cross-project get err = %v, want ErrPersonNotFound", err)
	}

	list, err := svc.ListReplaySessions(ctx, project, start, end, false, 50)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(list) != 3 || list[0].SessionID != "s3" || list[1].SessionID != "s2" || list[2].SessionID != "s1" {
		t.Fatalf("list order = %+v", list)
	}
	errorsOnly, err := svc.ListReplaySessions(ctx, project, start, end, true, 50)
	if err != nil {
		t.Fatalf("list errors: %v", err)
	}
	if len(errorsOnly) != 2 {
		t.Fatalf("errorsOnly sessions = %+v, want s1 and s3", errorsOnly)
	}
	for _, s := range errorsOnly {
		if s.SessionID == "s2" {
			t.Fatalf("errorsOnly included clean session: %+v", errorsOnly)
		}
	}
	limited, err := svc.ListReplaySessions(ctx, project, start, end, false, 1)
	if err != nil || len(limited) != 1 || limited[0].SessionID != "s3" {
		t.Fatalf("limited sessions = %+v err=%v", limited, err)
	}
	otherList, err := svc.ListReplaySessions(ctx, other, start, end, false, 50)
	if err != nil || len(otherList) != 1 || otherList[0].SessionID != "os1" {
		t.Fatalf("other project sessions = %+v err=%v", otherList, err)
	}
	emptyList, err := svc.ListReplaySessions(ctx, productTestProject("proj_replay_empty"), start, end, false, 50)
	if err != nil || emptyList == nil || len(emptyList) != 0 {
		t.Fatalf("empty project sessions = %+v err=%v", emptyList, err)
	}

	byU1, err := svc.ReplaySessionsByDistinctID(ctx, project, "u1", 10)
	if err != nil || len(byU1) != 1 || byU1[0].SessionID != "s1" {
		t.Fatalf("sessions by u1 = %+v err=%v", byU1, err)
	}
	byU2, err := svc.ReplaySessionsByDistinctID(ctx, project, "u2", 10)
	if err != nil || len(byU2) != 1 || byU2[0].SessionID != "s2" {
		t.Fatalf("sessions by u2 = %+v err=%v", byU2, err)
	}
	nobody, err := svc.ReplaySessionsByDistinctID(ctx, project, "nobody", 10)
	if err != nil || nobody == nil || len(nobody) != 0 {
		t.Fatalf("sessions by nobody = %+v err=%v", nobody, err)
	}

	// Alias mapping lets a session recorded under the alias resolve from the
	// original distinct ID.
	if err := svc.InsertProductEvents(ctx, []ProductEvent{{
		ProjectID: project, DistinctID: "alias_user", AliasDistinctID: "alias_login",
		Event: "$pageview", Timestamp: now.Add(-20 * time.Minute),
	}}); err != nil {
		t.Fatalf("insert alias event: %v", err)
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: project, SessionID: "s_alias", DistinctID: "alias_login",
		StartedAt: now.Add(-15 * time.Minute), EndedAt: now.Add(-14 * time.Minute), DurationMs: 60000,
	}); err != nil {
		t.Fatalf("upsert alias replay: %v", err)
	}
	aliasSessions, err := svc.ReplaySessionsByDistinctID(ctx, project, "alias_user", 10)
	if err != nil || len(aliasSessions) != 1 || aliasSessions[0].SessionID != "s_alias" {
		t.Fatalf("sessions by alias = %+v err=%v", aliasSessions, err)
	}

	deleted, err := svc.DeleteReplaySessionsByDistinctID(ctx, project, "u1")
	if err != nil || deleted != 1 {
		t.Fatalf("delete replay u1 = %d err=%v, want 1", deleted, err)
	}
	if _, err := svc.GetReplaySession(ctx, project, "s1"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("deleted session get err = %v, want ErrPersonNotFound", err)
	}
	if remaining, err := svc.ListReplaySessions(ctx, project, start, end, false, 50); err != nil || len(remaining) != 3 {
		t.Fatalf("remaining sessions = %+v err=%v, want s2 s3 s_alias", remaining, err)
	}
	// Other project session is untouched.
	if _, err := svc.GetReplaySession(ctx, other, "os1"); err != nil {
		t.Fatalf("other project session removed: %v", err)
	}
	// Deleting nothing is a no-op count.
	if n, err := svc.DeleteReplaySessionsByDistinctID(ctx, project, "nobody"); err != nil || n != 0 {
		t.Fatalf("delete nobody = %d err=%v, want 0", n, err)
	}

	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{SessionID: "no_project"}); err == nil {
		t.Fatal("expected error for missing project")
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{ProjectID: project}); err == nil {
		t.Fatal("expected error for missing session id")
	}
}
