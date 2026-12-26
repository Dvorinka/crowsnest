package work

import (
	"context"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestQueryRuleTriggerLogicAndMaintenance(t *testing.T) {
	cases := []struct {
		cond  string
		thr   float64
		count int64
		want  bool
	}{
		{"count_above", 5, 6, true},
		{"count_above", 5, 5, false},
		{"count_below", 2, 1, true},
		{"count_below", 2, 2, false},
		{"absence", 0, 0, true},
		{"absence", 0, 1, false},
	}
	for _, tc := range cases {
		if got := queryRuleTriggered(tc.cond, tc.thr, tc.count); got != tc.want {
			t.Fatalf("queryRuleTriggered(%s,%v,%d) = %v, want %v", tc.cond, tc.thr, tc.count, got, tc.want)
		}
	}

	pool := testdb.New(t)
	st := store.New(pool).RequireProject()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	rule, err := st.CreateQueryRule(ctx, store.QueryRule{
		Name: "Error spike", Signal: "logs", QueryText: "level:error", Condition: "count_above",
		Threshold: 1, WindowSeconds: 300, ForSeconds: 60, Severity: "critical", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// With telemetry unavailable, rule preserves state and records clear error.
	tel, _ := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	defer tel.Close()
	got, err := EvaluateQueryRule(ctx, Deps{Store: st, Telemetry: tel}, rule, time.Now().UTC())
	if err != nil {
		t.Fatalf("unavailable evaluate should not return fatal err: %v", err)
	}
	if got.State != "inactive" || got.LastError == "" {
		t.Fatalf("unexpected rule state after unavailable eval: %+v", got)
	}
}
