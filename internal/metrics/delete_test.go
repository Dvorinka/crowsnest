package metrics

import (
	"testing"
	"time"
)

func TestDeleteSeriesByLabelRemovesOnlyMatchingProjectSeries(t *testing.T) {
	st, _ := openTestStore(t, 100)
	ctx := t.Context()
	now := time.Now().Truncate(time.Second)

	_, err := st.WriteSamples(ctx, "proj_a", []Sample{
		{Labels: []Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "victim.1+"}}, TimestampMS: now.UnixMilli(), Value: 1},
		{Labels: []Label{{Name: "__name__", Value: "user_sessions"}, {Name: "user_id", Value: "victim.1+"}}, TimestampMS: now.UnixMilli(), Value: 2},
		{Labels: []Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "other"}}, TimestampMS: now.UnixMilli(), Value: 3},
		{Labels: []Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "victim.1+"}, {Name: "user_id", Value: "victim.1+"}}, TimestampMS: now.UnixMilli(), Value: 4},
	}, nil)
	if err != nil {
		t.Fatalf("write proj_a: %v", err)
	}
	_, err = st.WriteSamples(ctx, "proj_b", []Sample{
		{Labels: []Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "victim.1+"}}, TimestampMS: now.UnixMilli(), Value: 5},
	}, nil)
	if err != nil {
		t.Fatalf("write proj_b: %v", err)
	}

	deleted, err := st.DeleteSeriesByLabel(ctx, "proj_a", "distinct_id", "victim.1+")
	if err != nil {
		t.Fatalf("delete distinct_id: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("deleted distinct_id series = %d, want 2", deleted)
	}
	assertProjectSeriesCount(t, st, "proj_a", `{distinct_id="victim.1+"}`, 0, now)
	assertProjectSeriesCount(t, st, "proj_a", `{distinct_id="other"}`, 1, now)
	assertProjectSeriesCount(t, st, "proj_a", `{user_id="victim.1+"}`, 1, now)
	assertProjectSeriesCount(t, st, "proj_b", `{distinct_id="victim.1+"}`, 1, now)

	deleted, err = st.DeleteSeriesByLabel(ctx, "proj_a", "user_id", "victim.1+")
	if err != nil {
		t.Fatalf("delete user_id: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted user_id series = %d, want 1", deleted)
	}
	assertProjectSeriesCount(t, st, "proj_a", `{user_id="victim.1+"}`, 0, now)
	assertProjectSeriesCount(t, st, "proj_a", `{distinct_id="other"}`, 1, now)

	deleted, err = st.DeleteSeriesByLabel(ctx, "proj_a", "distinct_id", "missing")
	if err != nil || deleted != 0 {
		t.Fatalf("missing delete = %d, %v; want 0, nil", deleted, err)
	}
	if _, err := st.DeleteSeriesByLabel(ctx, "proj_a", ProjectLabel, "proj_a"); err == nil {
		t.Fatal("deleting by the internal project label was allowed")
	}
	if _, err := st.DeleteSeriesByLabel(ctx, "proj_a", "bad-label", "x"); err == nil {
		t.Fatal("invalid label name was accepted")
	}
}

func assertProjectSeriesCount(t *testing.T, st *Store, projectID, query string, want int, at time.Time) {
	t.Helper()
	payload, err := st.InstantQueryPayload(t.Context(), projectID, query, at.Add(time.Second))
	if err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	items, ok := payload.Result.([]map[string]any)
	if !ok {
		t.Fatalf("query %s result type %T", query, payload.Result)
	}
	if len(items) != want {
		t.Fatalf("query %s returned %d series, want %d: %#v", query, len(items), want, items)
	}
}
