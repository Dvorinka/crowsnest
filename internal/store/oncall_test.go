package store

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/oncall"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type countingQueryTracer struct {
	queries atomic.Int64
}

func (c *countingQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.queries.Add(1)
	return ctx
}

func (c *countingQueryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestListOnCallSchedulesAndEscalationPoliciesAreBatchedAndScoped(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	now := time.Now().UTC()
	layerStart := now.Add(-time.Hour)

	schedA, err := st.CreateOnCallSchedule(ctx, "Primary Rota", "UTC", "prod rota", []oncall.Layer{
		{
			Name: "Secondary", Position: 2, RotationType: "weekly", StartsAt: layerStart,
			Members: []oncall.Member{{Name: "Second", Email: "second@example.test"}},
		},
		{
			Name: "Primary", Position: 1, RotationType: "daily", ShiftHours: 12, StartsAt: layerStart,
			Members: []oncall.Member{{Name: "First", Email: "first@example.test"}, {Name: "Backup", Email: "backup@example.test"}},
		},
	})
	if err != nil {
		t.Fatalf("create first schedule: %v", err)
	}
	schedB, err := st.CreateOnCallSchedule(ctx, "Secondary Rota", "Europe/Prague", "", nil)
	if err != nil {
		t.Fatalf("create second schedule: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oncall_schedules SET created_at = now() - interval '2 hours' WHERE id = $1`, schedA.ID); err != nil {
		t.Fatalf("set first schedule order: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oncall_schedules SET created_at = now() - interval '1 hour' WHERE id = $1`, schedB.ID); err != nil {
		t.Fatalf("set second schedule order: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_default', 'Other', 'other-oncall')`); err != nil {
		t.Fatalf("seed other project: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO oncall_schedules (id, project_id, workspace_id, name, timezone)
		VALUES ('sch_other', 'proj_other', 'ws_default', 'Other project rota', 'UTC')`); err != nil {
		t.Fatalf("seed other project schedule: %v", err)
	}
	ov1, err := st.CreateOnCallOverride(ctx, schedA.ID, oncall.Override{
		UserName: "Earlier", UserEmail: "earlier@example.test",
		StartsAt: now.Add(-2 * time.Hour), EndsAt: now.Add(2 * time.Hour), Reason: "first",
	})
	if err != nil {
		t.Fatalf("create first override: %v", err)
	}
	ov2, err := st.CreateOnCallOverride(ctx, schedA.ID, oncall.Override{
		UserName: "Later", UserEmail: "later@example.test",
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(3 * time.Hour), Reason: "second",
	})
	if err != nil {
		t.Fatalf("create second override: %v", err)
	}
	if _, err := st.CreateOnCallOverride(ctx, schedA.ID, oncall.Override{
		UserName: "Stale", UserEmail: "stale@example.test",
		StartsAt: now.Add(-10 * 24 * time.Hour), EndsAt: now.Add(-8 * 24 * time.Hour), Reason: "expired",
	}); err != nil {
		t.Fatalf("create stale override: %v", err)
	}

	polA, err := st.CreateEscalationPolicy(ctx, "Primary policy", 2, []EscalationStep{
		{StepOrder: 2, DelayMinutes: 10, TargetType: "email", TargetID: "second@example.test"},
		{StepOrder: 1, DelayMinutes: 0, TargetType: "schedule", TargetID: schedA.ID},
	})
	if err != nil {
		t.Fatalf("create first policy: %v", err)
	}
	polB, err := st.CreateEscalationPolicy(ctx, "Secondary policy", 1, []EscalationStep{
		{DelayMinutes: 5, TargetType: "email", TargetID: "fallback@example.test"},
	})
	if err != nil {
		t.Fatalf("create second policy: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE escalation_policies SET created_at = now() - interval '2 hours' WHERE id = $1`, polA.ID); err != nil {
		t.Fatalf("set first policy order: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE escalation_policies SET created_at = now() - interval '1 hour' WHERE id = $1`, polB.ID); err != nil {
		t.Fatalf("set second policy order: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO escalation_policies (id, project_id, workspace_id, name, repeat_count)
		VALUES ('esc_other', 'proj_other', 'ws_default', 'Other project policy', 1)`); err != nil {
		t.Fatalf("seed other project policy: %v", err)
	}

	tracer := &countingQueryTracer{}
	cfg := pool.Config()
	cfg.ConnConfig = cfg.ConnConfig.Copy()
	cfg.ConnConfig.Tracer = tracer
	tracedPool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create traced pool: %v", err)
	}
	defer tracedPool.Close()
	traced := New(tracedPool)

	tracer.queries.Store(0)
	schedules, err := traced.ListOnCallSchedules(ctx)
	if err != nil {
		t.Fatalf("list schedules: %v", err)
	}
	if n := tracer.queries.Load(); n != 1 {
		t.Fatalf("ListOnCallSchedules issued %d queries, want 1", n)
	}
	if len(schedules) != 2 || schedules[0].ID != schedA.ID || schedules[1].ID != schedB.ID {
		t.Fatalf("schedules = %+v, want [%s %s]", schedules, schedA.ID, schedB.ID)
	}
	if schedules[0].Name != "Primary Rota" || schedules[0].Timezone != "UTC" || schedules[0].Description != "prod rota" {
		t.Fatalf("schedule metadata = %+v", schedules[0])
	}
	if len(schedules[0].Layers) != 2 {
		t.Fatalf("layers = %d, want 2", len(schedules[0].Layers))
	}
	if schedules[0].Layers[0].Name != "Primary" || schedules[0].Layers[0].Position != 1 ||
		len(schedules[0].Layers[0].Members) != 2 || schedules[0].Layers[0].Members[1].Email != "backup@example.test" {
		t.Fatalf("first ordered layer = %+v", schedules[0].Layers[0])
	}
	if schedules[0].Layers[1].Name != "Secondary" || schedules[0].Layers[1].Position != 2 ||
		len(schedules[0].Layers[1].Members) != 1 || schedules[0].Layers[1].Members[0].Name != "Second" {
		t.Fatalf("second ordered layer = %+v", schedules[0].Layers[1])
	}
	if len(schedules[0].Overrides) != 2 || schedules[0].Overrides[0].ID != ov1.ID || schedules[0].Overrides[1].ID != ov2.ID {
		t.Fatalf("active overrides = %+v, want [%s %s]", schedules[0].Overrides, ov1.ID, ov2.ID)
	}
	if schedules[1].Layers == nil || len(schedules[1].Layers) != 0 || schedules[1].Overrides == nil || len(schedules[1].Overrides) != 0 {
		t.Fatalf("empty schedule child slices = layers:%#v overrides:%#v", schedules[1].Layers, schedules[1].Overrides)
	}

	tracer.queries.Store(0)
	policies, err := traced.ListEscalationPolicies(ctx)
	if err != nil {
		t.Fatalf("list policies: %v", err)
	}
	if n := tracer.queries.Load(); n != 1 {
		t.Fatalf("ListEscalationPolicies issued %d queries, want 1", n)
	}
	if len(policies) != 2 || policies[0].ID != polA.ID || policies[1].ID != polB.ID {
		t.Fatalf("policies = %+v, want [%s %s]", policies, polA.ID, polB.ID)
	}
	if policies[0].RepeatCount != 2 || len(policies[0].Steps) != 2 {
		t.Fatalf("first policy = %+v", policies[0])
	}
	if policies[0].Steps[0].StepOrder != 1 || policies[0].Steps[0].TargetType != "schedule" || policies[0].Steps[0].TargetID != schedA.ID {
		t.Fatalf("first ordered step = %+v", policies[0].Steps[0])
	}
	if policies[0].Steps[1].StepOrder != 2 || policies[0].Steps[1].DelayMinutes != 10 || policies[0].Steps[1].TargetID != "second@example.test" {
		t.Fatalf("second ordered step = %+v", policies[0].Steps[1])
	}
	if policies[1].RepeatCount != 1 || len(policies[1].Steps) != 1 || policies[1].Steps[0].DelayMinutes != 5 {
		t.Fatalf("second policy = %+v", policies[1])
	}
}

func TestOnCallAcknowledgementSetsAcknowledgedAt(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	monitor, err := st.CreateMonitor(ctx, Monitor{
		Name: "Ack target", Type: "http", Target: "https://ack.example.test",
		IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	first, err := st.OpenIncident(ctx, monitor.ID, "Ack target is down", "failed")
	if err != nil {
		t.Fatalf("open first incident: %v", err)
	}
	if err := st.AcknowledgeIncident(ctx, first.ID, "operator@example.test"); err != nil {
		t.Fatalf("acknowledge incident: %v", err)
	}
	var ackAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT acknowledged_at FROM incidents WHERE id = $1`, first.ID).Scan(&ackAt); err != nil {
		t.Fatalf("read acknowledged_at: %v", err)
	}
	if ackAt == nil {
		t.Fatal("AcknowledgeIncident did not set acknowledged_at")
	}

	if err := st.ResolveIncident(ctx, monitor.ID, "recovered"); err != nil {
		t.Fatalf("resolve first incident: %v", err)
	}
	second, err := st.OpenIncident(ctx, monitor.ID, "Ack target is down again", "failed")
	if err != nil {
		t.Fatalf("open second incident: %v", err)
	}
	token, err := st.CreateAckToken(ctx, second.ID, "oncall@example.test", time.Hour)
	if err != nil {
		t.Fatalf("create ack token: %v", err)
	}
	res, err := st.ConsumeAckToken(ctx, token)
	if err != nil {
		t.Fatalf("consume ack token: %v", err)
	}
	if res.IncidentID != second.ID {
		t.Fatalf("consumed incident = %q, want %q", res.IncidentID, second.ID)
	}
	if err := pool.QueryRow(ctx, `SELECT acknowledged_at FROM incidents WHERE id = $1`, second.ID).Scan(&ackAt); err != nil {
		t.Fatalf("read consumed acknowledged_at: %v", err)
	}
	if ackAt == nil {
		t.Fatal("ConsumeAckToken did not set acknowledged_at")
	}
	open, err := st.OpenUnacknowledgedIncidents(ctx)
	if err != nil {
		t.Fatalf("list unacknowledged incidents: %v", err)
	}
	if len(open) != 0 {
		t.Fatalf("unacknowledged incidents = %+v, want none", open)
	}
}
