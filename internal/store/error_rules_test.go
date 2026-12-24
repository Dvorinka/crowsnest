package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestErrorRuleCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)

	// Create a notification channel in the default workspace for channel tests.
	wsCtx := WithWorkspace(ctx, DefaultWorkspaceID)
	ch, err := s.CreateNotificationChannel(wsCtx, NotificationChannel{
		Name: "err-channel", Kind: "webhook", Target: "https://hooks.example.test/err",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Valid create with defaults.
	rule, err := s.CreateErrorRule(ctx, ErrorRule{Name: "  New Issue Alert  ", Kind: "new_issue", Enabled: true})
	if err != nil {
		t.Fatalf("create new_issue: %v", err)
	}
	if rule.ID == "" || rule.ProjectID != DefaultProjectID || rule.Name != "New Issue Alert" ||
		rule.Kind != "new_issue" || !rule.Enabled || rule.Severity != "warning" ||
		rule.Threshold != 0 || rule.WindowMinutes != 60 || rule.State != "inactive" ||
		rule.ChannelID != nil || rule.LastFiredAt != nil {
		t.Fatalf("created rule = %+v", rule)
	}

	// Frequency rule with threshold and channel.
	freq, err := s.CreateErrorRule(ctx, ErrorRule{
		Name: "Freq", Kind: "frequency", Threshold: 5, WindowMinutes: 30,
		Severity: "critical", ChannelID: &ch.ID, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create frequency: %v", err)
	}
	if freq.Threshold != 5 || freq.WindowMinutes != 30 || freq.Severity != "critical" ||
		freq.ChannelID == nil || *freq.ChannelID != ch.ID {
		t.Fatalf("frequency rule = %+v", freq)
	}

	// Crash-free rule with percent threshold.
	cf, err := s.CreateErrorRule(ctx, ErrorRule{Name: "CF", Kind: "crash_free", Threshold: 99.5, Enabled: true})
	if err != nil {
		t.Fatalf("create crash_free: %v", err)
	}
	if cf.Threshold != 99.5 {
		t.Fatalf("crash_free threshold = %v", cf.Threshold)
	}

	// new_issue and regression force threshold 0.
	reg, err := s.CreateErrorRule(ctx, ErrorRule{Name: "Reg", Kind: "regression", Threshold: 99, Enabled: true})
	if err != nil {
		t.Fatalf("create regression: %v", err)
	}
	if reg.Threshold != 0 {
		t.Fatalf("regression threshold = %v, want 0", reg.Threshold)
	}

	// List returns all rules ordered by name.
	list, err := s.ListErrorRules(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("list = %d (%v)", len(list), err)
	}

	// Get by ID.
	got, err := s.GetErrorRule(ctx, rule.ID)
	if err != nil || got.ID != rule.ID || got.Name != "New Issue Alert" {
		t.Fatalf("get = %+v (%v)", got, err)
	}

	// Duplicate name -> ErrExists.
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "New Issue Alert", Kind: "new_issue", Enabled: true}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate name error = %v, want ErrExists", err)
	}

	// Validation failures.
	for _, tc := range []struct {
		name string
		rule ErrorRule
	}{
		{"empty name", ErrorRule{Name: "", Kind: "new_issue", Enabled: true}},
		{"long name", ErrorRule{Name: strings.Repeat("x", 121), Kind: "new_issue", Enabled: true}},
		{"bad kind", ErrorRule{Name: "x", Kind: "nope", Enabled: true}},
		{"bad severity", ErrorRule{Name: "x", Kind: "new_issue", Severity: "urgent", Enabled: true}},
		{"frequency threshold too low", ErrorRule{Name: "x", Kind: "frequency", Threshold: 0.5, Enabled: true}},
		{"crash_free threshold negative", ErrorRule{Name: "x", Kind: "crash_free", Threshold: -1, Enabled: true}},
		{"crash_free threshold over 100", ErrorRule{Name: "x", Kind: "crash_free", Threshold: 101, Enabled: true}},
		{"window too large", ErrorRule{Name: "x", Kind: "frequency", Threshold: 1, WindowMinutes: 1441, Enabled: true}},
	} {
		if _, err := s.CreateErrorRule(ctx, tc.rule); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", tc.name, err)
		}
	}

	// Unknown channel -> ErrNotFound.
	badChannel := "chn_nonexistent"
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "x", Kind: "new_issue", ChannelID: &badChannel, Enabled: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown channel error = %v, want ErrNotFound", err)
	}

	// Empty string channelID -> nil.
	empty := ""
	r2, err := s.CreateErrorRule(ctx, ErrorRule{Name: "EmptyChan", Kind: "new_issue", ChannelID: &empty, Enabled: true})
	if err != nil || r2.ChannelID != nil {
		t.Fatalf("empty channel rule = %+v (%v)", r2, err)
	}

	// Update: patch name, severity, threshold.
	newName := "Renamed"
	newSev := "info"
	newThreshold := 10.0
	updated, err := s.UpdateErrorRule(ctx, freq.ID, ErrorRulePatch{
		Name: &newName, Severity: &newSev, Threshold: &newThreshold,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Renamed" || updated.Severity != "info" || updated.Threshold != 10 {
		t.Fatalf("updated = %+v", updated)
	}
	// Untouched fields preserved.
	if updated.Kind != "frequency" || updated.WindowMinutes != 30 || updated.ChannelID == nil {
		t.Fatalf("updated preserved fields = %+v", updated)
	}

	// Update: clear channel via HasChannelID.
	cleared, err := s.UpdateErrorRule(ctx, freq.ID, ErrorRulePatch{HasChannelID: true, ChannelID: nil})
	if err != nil || cleared.ChannelID != nil {
		t.Fatalf("cleared channel = %+v (%v)", cleared, err)
	}

	// Update: set channel back.
	setBack, err := s.UpdateErrorRule(ctx, freq.ID, ErrorRulePatch{HasChannelID: true, ChannelID: &ch.ID})
	if err != nil || setBack.ChannelID == nil || *setBack.ChannelID != ch.ID {
		t.Fatalf("set channel = %+v (%v)", setBack, err)
	}

	// Update with invalid kind -> ErrInvalid.
	badKind := "nope"
	if _, err := s.UpdateErrorRule(ctx, freq.ID, ErrorRulePatch{Kind: &badKind}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("update bad kind error = %v, want ErrInvalid", err)
	}

	// Update to duplicate name -> ErrExists.
	dupName := "CF"
	if _, err := s.UpdateErrorRule(ctx, freq.ID, ErrorRulePatch{Name: &dupName}); !errors.Is(err, ErrExists) {
		t.Fatalf("update duplicate name error = %v, want ErrExists", err)
	}

	// Update nonexistent -> ErrNotFound.
	if _, err := s.UpdateErrorRule(ctx, "erul_missing", ErrorRulePatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing error = %v, want ErrNotFound", err)
	}

	// Delete.
	if err := s.DeleteErrorRule(ctx, r2.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetErrorRule(ctx, r2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete error = %v, want ErrNotFound", err)
	}
	if err := s.DeleteErrorRule(ctx, r2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing error = %v, want ErrNotFound", err)
	}
}

func TestErrorRuleProjectIsolation(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	if _, err := db.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_er_other', 'Other', 'er-other');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_er_other', 'ws_er_other', 'Other', 'er-other');`); err != nil {
		t.Fatal(err)
	}
	s := New(db)

	rule, err := s.CreateErrorRule(ctx, ErrorRule{Name: "IsoRule", Kind: "new_issue", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	// A store scoped to another project cannot see, update or delete the rule.
	other := s.ForProject("proj_er_other")
	otherCtx := WithProject(ctx, "proj_er_other")
	if _, err := other.GetErrorRule(otherCtx, rule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project get error = %v, want ErrNotFound", err)
	}
	list, err := other.ListErrorRules(otherCtx)
	if err != nil || len(list) != 0 {
		t.Fatalf("cross-project list = %d (%v)", len(list), err)
	}
	name := "Hijacked"
	if _, err := other.UpdateErrorRule(otherCtx, rule.ID, ErrorRulePatch{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project update error = %v, want ErrNotFound", err)
	}
	if err := other.DeleteErrorRule(otherCtx, rule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project delete error = %v, want ErrNotFound", err)
	}

	// Original is untouched.
	got, err := s.GetErrorRule(ctx, rule.ID)
	if err != nil || got.Name != "IsoRule" {
		t.Fatalf("original after cross-project attempts = %+v (%v)", got, err)
	}

	// Channel in another workspace is rejected.
	otherWsCtx := WithWorkspace(ctx, "ws_er_other")
	otherCh, err := s.CreateNotificationChannel(otherWsCtx, NotificationChannel{
		Name: "other-ch", Kind: "webhook", Target: "https://hooks.example.test/other",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "x", Kind: "new_issue", ChannelID: &otherCh.ID, Enabled: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace channel error = %v, want ErrNotFound", err)
	}
}

func TestErrorRuleStateTransitions(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)

	rule, err := s.CreateErrorRule(ctx, ErrorRule{Name: "StateRule", Kind: "frequency", Threshold: 3, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if rule.State != "inactive" || rule.LastFiredAt != nil {
		t.Fatalf("initial state = %+v", rule)
	}

	// Transition to firing: changed=true, last_fired_at set.
	changed, err := s.SetErrorRuleState(ctx, rule.ID, "firing")
	if err != nil || !changed {
		t.Fatalf("set firing: changed=%v err=%v", changed, err)
	}
	got, err := s.GetErrorRule(ctx, rule.ID)
	if err != nil || got.State != "firing" || got.LastFiredAt == nil {
		t.Fatalf("after firing = %+v (%v)", got, err)
	}

	// Same state again: changed=false, last_fired_at unchanged.
	firstFiredAt := *got.LastFiredAt
	changed, err = s.SetErrorRuleState(ctx, rule.ID, "firing")
	if err != nil || changed {
		t.Fatalf("set firing again: changed=%v err=%v", changed, err)
	}
	got2, _ := s.GetErrorRule(ctx, rule.ID)
	if !got2.LastFiredAt.Equal(firstFiredAt) {
		t.Fatalf("last_fired_at changed on no-op: %v -> %v", firstFiredAt, got2.LastFiredAt)
	}

	// Transition back to inactive: changed=true.
	changed, err = s.SetErrorRuleState(ctx, rule.ID, "inactive")
	if err != nil || !changed {
		t.Fatalf("set inactive: changed=%v err=%v", changed, err)
	}
	got3, _ := s.GetErrorRule(ctx, rule.ID)
	if got3.State != "inactive" {
		t.Fatalf("after inactive state = %q", got3.State)
	}

	// Invalid state -> ErrInvalid.
	if _, err := s.SetErrorRuleState(ctx, rule.ID, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid state error = %v, want ErrInvalid", err)
	}

	// Missing rule -> ErrNotFound.
	if _, err := s.SetErrorRuleState(ctx, "erul_missing", "firing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing rule error = %v, want ErrNotFound", err)
	}

	// RecordErrorRuleFired stamps last_fired_at without state change.
	if err := s.RecordErrorRuleFired(ctx, rule.ID); err != nil {
		t.Fatalf("record fired: %v", err)
	}
	got4, _ := s.GetErrorRule(ctx, rule.ID)
	if got4.State != "inactive" || got4.LastFiredAt == nil {
		t.Fatalf("after record fired = %+v", got4)
	}
	if err := s.RecordErrorRuleFired(ctx, "erul_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("record fired missing error = %v, want ErrNotFound", err)
	}
}

func TestListEnabledErrorRules(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)

	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "A", Kind: "new_issue", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "B", Kind: "frequency", Threshold: 2, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "C", Kind: "frequency", Threshold: 3, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateErrorRule(ctx, ErrorRule{Name: "D", Kind: "crash_free", Threshold: 90, Enabled: true}); err != nil {
		t.Fatal(err)
	}

	// All enabled.
	all, err := s.ListEnabledErrorRules(ctx, "")
	if err != nil || len(all) != 3 {
		t.Fatalf("all enabled = %d (%v)", len(all), err)
	}
	// Filter by kind.
	freq, err := s.ListEnabledErrorRules(ctx, "frequency")
	if err != nil || len(freq) != 1 || freq[0].Name != "B" {
		t.Fatalf("frequency enabled = %+v (%v)", freq, err)
	}
	ni, err := s.ListEnabledErrorRules(ctx, "new_issue")
	if err != nil || len(ni) != 1 || ni[0].Name != "A" {
		t.Fatalf("new_issue enabled = %+v (%v)", ni, err)
	}
	none, err := s.ListEnabledErrorRules(ctx, "regression")
	if err != nil || len(none) != 0 {
		t.Fatalf("regression enabled = %d (%v)", len(none), err)
	}
}

func TestCountErrorEventsBetween(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	now := time.Now().UTC()

	for i, eventID := range []string{"evt-c1", "evt-c2", "evt-c3"} {
		at := now.Add(time.Duration(i) * time.Minute)
		if _, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
			EventID: eventID, GroupKey: "exc:count", Title: "Count", Level: "error",
			OccurredAt: at, ReceivedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// All three within a wide window.
	count, err := s.CountErrorEventsBetween(ctx, now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil || count != 3 {
		t.Fatalf("wide window count = %d (%v)", count, err)
	}
	// Only the first two.
	count, err = s.CountErrorEventsBetween(ctx, now.Add(-time.Hour), now.Add(90*time.Second))
	if err != nil || count != 2 {
		t.Fatalf("narrow window count = %d (%v)", count, err)
	}
	// Empty window.
	count, err = s.CountErrorEventsBetween(ctx, now.Add(time.Hour), now.Add(2*time.Hour))
	if err != nil || count != 0 {
		t.Fatalf("empty window count = %d (%v)", count, err)
	}
}

func TestRegressedAtPreservedOnRepeatedRegressedEvents(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	now := time.Now().UTC().Truncate(time.Microsecond)

	// Create an issue.
	issue, created, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-r1", GroupKey: "exc:regress", Title: "Regress me", Level: "error",
		OccurredAt: now, ReceivedAt: now,
	})
	if err != nil || !created {
		t.Fatalf("first insert: created=%v err=%v", created, err)
	}

	// Resolve it.
	resolved := "resolved"
	if _, err := s.UpdateIssue(ctx, issue.ID, IssueUpdate{Status: &resolved}); err != nil {
		t.Fatal(err)
	}

	// First event after resolve: transitions to regressed, stamps RegressedAt.
	t1 := now.Add(time.Minute)
	reg1, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-r2", GroupKey: "exc:regress", Title: "Regress me", Level: "error",
		OccurredAt: t1, ReceivedAt: t1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reg1.Status != "regressed" || reg1.RegressedAt == nil || !reg1.RegressedAt.UTC().Equal(t1) {
		t.Fatalf("first regressed = %+v", reg1)
	}

	// Second event while already regressed: RegressedAt must be preserved.
	t2 := now.Add(2 * time.Minute)
	reg2, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-r3", GroupKey: "exc:regress", Title: "Regress me", Level: "error",
		OccurredAt: t2, ReceivedAt: t2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reg2.Status != "regressed" || reg2.RegressedAt == nil || !reg2.RegressedAt.UTC().Equal(t1) {
		t.Fatalf("second regressed RegressedAt = %v, want %v (preserved)", reg2.RegressedAt, t1)
	}

	// Third event: still preserved.
	t3 := now.Add(3 * time.Minute)
	reg3, _, err := s.InsertErrorEvent(ctx, ErrorEventInput{
		EventID: "evt-r4", GroupKey: "exc:regress", Title: "Regress me", Level: "error",
		OccurredAt: t3, ReceivedAt: t3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reg3.RegressedAt == nil || !reg3.RegressedAt.UTC().Equal(t1) {
		t.Fatalf("third regressed RegressedAt = %v, want %v (preserved)", reg3.RegressedAt, t1)
	}
}
