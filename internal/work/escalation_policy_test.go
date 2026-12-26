package work

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/oncall"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func newEscalationIncident(t *testing.T, ctx context.Context, st *store.Store, name string) store.Incident {
	t.Helper()
	monitor, err := st.CreateMonitor(ctx, store.Monitor{
		Name: name, Type: "http",
		Target:          "https://" + strings.ToLower(strings.ReplaceAll(name, " ", "-")) + ".example.test",
		IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatalf("create monitor %s: %v", name, err)
	}
	incident, err := st.OpenIncident(ctx, monitor.ID, name+" is down", "Check failed")
	if err != nil {
		t.Fatalf("open incident %s: %v", name, err)
	}
	return incident
}

func runEscalationCheck(t *testing.T, ctx context.Context, deps Deps) {
	t.Helper()
	if err := deps.escalationCheck(ctx, jobs.Job{Kind: "escalation.check", WorkspaceID: store.DefaultWorkspaceID}); err != nil {
		t.Fatalf("escalation check: %v", err)
	}
}

func TestEscalationPolicyStepperFiresEachStepWithUniqueAckTokenAndRepeat(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	deps := Deps{Store: st, PublicURL: "https://cn.example.test"}

	general, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "A General", Kind: "email", Target: "ops@example.test", Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create general email channel: %v", err)
	}
	lead, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "B Lead", Kind: "email", Target: "lead@example.test", Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create lead email channel: %v", err)
	}
	hook, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "C Hook", Kind: "webhook", Target: "https://hooks.example.test/escalate", Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create webhook channel: %v", err)
	}
	schedule, err := st.CreateOnCallSchedule(ctx, "Primary Rota", "UTC", "", []oncall.Layer{{
		Name: "Primary", Position: 0, RotationType: "weekly", StartsAt: time.Now().UTC().Add(-time.Hour),
		Members: []oncall.Member{{Name: "Primary OnCall", Email: "oncall@example.test"}},
	}})
	if err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	policy, err := st.CreateEscalationPolicy(ctx, "Paging policy", 2, []store.EscalationStep{
		{StepOrder: 1, DelayMinutes: 0, TargetType: "schedule", TargetID: schedule.ID},
		{StepOrder: 2, DelayMinutes: 0, TargetType: "email", TargetID: "lead@example.test"},
		{StepOrder: 3, DelayMinutes: 0, TargetType: "channel", TargetID: hook.ID},
	})
	if err != nil {
		t.Fatalf("create policy: %v", err)
	}
	incident := newEscalationIncident(t, ctx, st, "Checkout API")
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '1 minute' WHERE id = $1`, incident.ID); err != nil {
		t.Fatalf("age incident: %v", err)
	}

	runEscalationCheck(t, ctx, deps)

	var escalations, tokens, distinctTokens, joinedTokens int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, incident.ID).Scan(&escalations); err != nil {
		t.Fatalf("count escalations: %v", err)
	}
	if escalations != 6 {
		t.Fatalf("incident_escalations count = %d, want 6 (3 steps x 2 rounds)", escalations)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ack_tokens WHERE incident_id = $1`, incident.ID).Scan(&tokens); err != nil {
		t.Fatalf("count tokens: %v", err)
	}
	if tokens != 6 {
		t.Fatalf("ack_tokens count = %d, want 6", tokens)
	}
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT token_id) FROM incident_escalations WHERE incident_id = $1 AND token_id IS NOT NULL`, incident.ID).Scan(&distinctTokens); err != nil {
		t.Fatalf("count distinct token ids: %v", err)
	}
	if distinctTokens != 6 {
		t.Fatalf("distinct token_id count = %d, want 6", distinctTokens)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM incident_escalations ie
		JOIN ack_tokens t ON t.id = ie.token_id AND t.incident_id = ie.incident_id AND t.recipient = ie.recipient
		WHERE ie.incident_id = $1`, incident.ID).Scan(&joinedTokens); err != nil {
		t.Fatalf("join token rows: %v", err)
	}
	if joinedTokens != 6 {
		t.Fatalf("escalations joined to matching tokens = %d, want 6", joinedTokens)
	}
	var repeatValues int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT repeat_index) FROM incident_escalations WHERE incident_id = $1`, incident.ID).Scan(&repeatValues); err != nil {
		t.Fatalf("count repeat indexes: %v", err)
	}
	if repeatValues != 2 {
		t.Fatalf("repeat_index count = %d, want 2", repeatValues)
	}
	recipientCounts := map[string]int{}
	rows, err := pool.Query(ctx, `SELECT recipient, count(*) FROM incident_escalations WHERE incident_id = $1 GROUP BY recipient`, incident.ID)
	if err != nil {
		t.Fatalf("query recipients: %v", err)
	}
	for rows.Next() {
		var recipient string
		var count int
		if err := rows.Scan(&recipient, &count); err != nil {
			t.Fatalf("scan recipient: %v", err)
		}
		recipientCounts[recipient] = count
	}
	rows.Close()
	if recipientCounts["oncall@example.test"] != 2 || recipientCounts["lead@example.test"] != 2 || recipientCounts[hook.Target] != 2 {
		t.Fatalf("recipient counts = %#v, want schedule/email/channel each 2", recipientCounts)
	}
	var policyMatches int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1 AND policy_id = $2`, incident.ID, policy.ID).Scan(&policyMatches); err != nil {
		t.Fatalf("count policy escalations: %v", err)
	}
	if policyMatches != 6 {
		t.Fatalf("policy_id escalations = %d, want 6", policyMatches)
	}

	channelCounts := map[string]int{}
	ackURLs := map[string]bool{}
	notifRows, err := pool.Query(ctx, `SELECT channel_id, subject, body, payload FROM notifications`)
	if err != nil {
		t.Fatalf("query notifications: %v", err)
	}
	for notifRows.Next() {
		var channelID, subject, body string
		var raw []byte
		if err := notifRows.Scan(&channelID, &subject, &body, &raw); err != nil {
			t.Fatalf("scan notification: %v", err)
		}
		channelCounts[channelID]++
		if subject != "Escalated: Checkout API is down" {
			t.Fatalf("notification subject = %q", subject)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("decode notification payload: %v", err)
		}
		if payload["incidentId"] != incident.ID {
			t.Fatalf("payload incidentId = %v, want %s", payload["incidentId"], incident.ID)
		}
		ackURL, _ := payload["ackUrl"].(string)
		if !strings.HasPrefix(ackURL, "https://cn.example.test/ack/cnack_") {
			t.Fatalf("payload ackUrl = %q", ackURL)
		}
		if !strings.Contains(body, ackURL) {
			t.Fatalf("body %q missing ack url %q", body, ackURL)
		}
		if ackURLs[ackURL] {
			t.Fatalf("duplicate ack url %q across notifications", ackURL)
		}
		ackURLs[ackURL] = true
		token := strings.TrimPrefix(ackURL, "https://cn.example.test/ack/")
		res, err := st.LookupAckToken(ctx, token)
		if err != nil {
			t.Fatalf("lookup ack token: %v", err)
		}
		if res.IncidentID != incident.ID {
			t.Fatalf("token incident = %q, want %q", res.IncidentID, incident.ID)
		}
		switch channelID {
		case general.ID:
			if payload["recipient"] != "oncall@example.test" {
				t.Fatalf("general channel recipient = %v, want schedule primary", payload["recipient"])
			}
		case lead.ID:
			if payload["recipient"] != "lead@example.test" {
				t.Fatalf("lead channel recipient = %v", payload["recipient"])
			}
		case hook.ID:
			if payload["recipient"] != hook.Target {
				t.Fatalf("hook channel recipient = %v, want %s", payload["recipient"], hook.Target)
			}
		default:
			t.Fatalf("unexpected notification channel %q", channelID)
		}
	}
	notifRows.Close()
	if channelCounts[general.ID] != 2 || channelCounts[lead.ID] != 2 || channelCounts[hook.ID] != 2 {
		t.Fatalf("notification channel counts = %#v, want general/lead/hook each 2", channelCounts)
	}
	if len(ackURLs) != 6 {
		t.Fatalf("unique ack urls = %d, want 6", len(ackURLs))
	}

	// A retry must not duplicate rows, tokens or notifications.
	runEscalationCheck(t, ctx, deps)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, incident.ID).Scan(&escalations); err != nil {
		t.Fatalf("count escalations after retry: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ack_tokens WHERE incident_id = $1`, incident.ID).Scan(&tokens); err != nil {
		t.Fatalf("count tokens after retry: %v", err)
	}
	var notifications int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications after retry: %v", err)
	}
	if escalations != 6 || tokens != 6 || notifications != 6 {
		t.Fatalf("after retry escalations/tokens/notifications = %d/%d/%d, want 6/6/6", escalations, tokens, notifications)
	}

	if err := st.AcknowledgeIncident(ctx, incident.ID, "oncall@example.test"); err != nil {
		t.Fatalf("acknowledge incident: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications after ack: %v", err)
	}
	if notifications != 6 {
		t.Fatalf("notifications after ack = %d, want 6", notifications)
	}
}

func TestEscalationPolicyStopsAfterAcknowledgementOrTokenConsumption(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	deps := Deps{Store: st, PublicURL: "https://cn.example.test"}
	if _, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "Ops", Kind: "email", Target: "ops@example.test", Events: []string{"down"}, Enabled: true,
	}); err != nil {
		t.Fatalf("create email channel: %v", err)
	}
	if _, err := st.CreateEscalationPolicy(ctx, "Repeat policy", 2, []store.EscalationStep{
		{StepOrder: 1, DelayMinutes: 5, TargetType: "email", TargetID: "ops@example.test"},
	}); err != nil {
		t.Fatalf("create policy: %v", err)
	}

	first := newEscalationIncident(t, ctx, st, "Gamma")
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '1 minute' WHERE id = $1`, first.ID); err != nil {
		t.Fatalf("age first incident: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	var notifications int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications before due: %v", err)
	}
	if notifications != 0 {
		t.Fatalf("notifications before delay elapsed = %d, want 0", notifications)
	}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '6 minutes' WHERE id = $1`, first.ID); err != nil {
		t.Fatalf("make first step due: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	var firstEscalations int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications after first fire: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, first.ID).Scan(&firstEscalations); err != nil {
		t.Fatalf("count first escalations: %v", err)
	}
	if notifications != 1 || firstEscalations != 1 {
		t.Fatalf("after first step notifications/escalations = %d/%d, want 1/1", notifications, firstEscalations)
	}
	if err := st.AcknowledgeIncident(ctx, first.ID, "operator@example.test"); err != nil {
		t.Fatalf("acknowledge first incident: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '11 minutes' WHERE id = $1`, first.ID); err != nil {
		t.Fatalf("make repeat due after ack: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications after ack: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, first.ID).Scan(&firstEscalations); err != nil {
		t.Fatalf("count first escalations after ack: %v", err)
	}
	if notifications != 1 || firstEscalations != 1 {
		t.Fatalf("acknowledged incident notifications/escalations = %d/%d, want 1/1", notifications, firstEscalations)
	}

	second := newEscalationIncident(t, ctx, st, "Delta")
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '6 minutes' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("age second incident: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	var payloadRaw []byte
	if err := pool.QueryRow(ctx, `
		SELECT payload FROM notifications
		WHERE payload->>'incidentId' = $1
		ORDER BY id DESC LIMIT 1`, second.ID).Scan(&payloadRaw); err != nil {
		t.Fatalf("read second notification payload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		t.Fatalf("decode second payload: %v", err)
	}
	ackURL, _ := payload["ackUrl"].(string)
	if ackURL == "" {
		t.Fatalf("second notification missing ackUrl: %s", payloadRaw)
	}
	token := strings.TrimPrefix(ackURL, "https://cn.example.test/ack/")
	res, err := st.ConsumeAckToken(ctx, token)
	if err != nil {
		t.Fatalf("consume ack token: %v", err)
	}
	if res.IncidentID != second.ID {
		t.Fatalf("consumed token incident = %q, want %q", res.IncidentID, second.ID)
	}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '11 minutes' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("make second repeat due after consume: %v", err)
	}
	runEscalationCheck(t, ctx, deps)
	var secondEscalations int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications after consume: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, second.ID).Scan(&secondEscalations); err != nil {
		t.Fatalf("count second escalations after consume: %v", err)
	}
	if notifications != 2 || secondEscalations != 1 {
		t.Fatalf("token-acknowledged incident notifications/escalations = %d/%d, want 2/1", notifications, secondEscalations)
	}
}

func TestEscalationPolicyResolvesScheduleLiveWithOverride(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	deps := Deps{Store: st, PublicURL: "https://cn.example.test"}
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "Ops", Kind: "email", Target: "ops@example.test", Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create email channel: %v", err)
	}
	now := time.Now().UTC()
	schedule, err := st.CreateOnCallSchedule(ctx, "Override Rota", "UTC", "", []oncall.Layer{{
		Name: "Primary", Position: 0, RotationType: "weekly", StartsAt: now.Add(-2 * time.Hour),
		Members: []oncall.Member{{Name: "Primary OnCall", Email: "primary@example.test"}},
	}})
	if err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	if _, err := st.CreateOnCallOverride(ctx, schedule.ID, oncall.Override{
		UserName: "Override Responder", UserEmail: "override@example.test",
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), Reason: "takeover",
	}); err != nil {
		t.Fatalf("create override: %v", err)
	}
	if _, err := st.CreateEscalationPolicy(ctx, "Schedule policy", 1, []store.EscalationStep{
		{StepOrder: 1, DelayMinutes: 0, TargetType: "schedule", TargetID: schedule.ID},
	}); err != nil {
		t.Fatalf("create policy: %v", err)
	}
	incident := newEscalationIncident(t, ctx, st, "Epsilon")
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '1 minute' WHERE id = $1`, incident.ID); err != nil {
		t.Fatalf("age incident: %v", err)
	}

	runEscalationCheck(t, ctx, deps)

	var recipient, channelID string
	if err := pool.QueryRow(ctx, `SELECT recipient FROM incident_escalations WHERE incident_id = $1`, incident.ID).Scan(&recipient); err != nil {
		t.Fatalf("read escalation recipient: %v", err)
	}
	if recipient != "override@example.test" {
		t.Fatalf("resolved schedule recipient = %q, want override@example.test", recipient)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT channel_id, payload FROM notifications WHERE payload->>'incidentId' = $1`, incident.ID).Scan(&channelID, &raw); err != nil {
		t.Fatalf("read schedule notification: %v", err)
	}
	if channelID != channel.ID {
		t.Fatalf("schedule notification channel = %q, want fallback email channel %q", channelID, channel.ID)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload["recipient"] != "override@example.test" {
		t.Fatalf("schedule payload recipient = %v, want override@example.test", payload["recipient"])
	}
}

func TestEscalationPolicySkipsScheduleWithoutResponder(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	deps := Deps{Store: st, PublicURL: "https://cn.example.test"}
	if _, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
		Name: "Ops", Kind: "email", Target: "ops@example.test", Events: []string{"down"}, Enabled: true,
	}); err != nil {
		t.Fatalf("create email channel: %v", err)
	}
	schedule, err := st.CreateOnCallSchedule(ctx, "Empty Rota", "UTC", "", []oncall.Layer{{
		Name: "Primary", Position: 0, RotationType: "weekly", StartsAt: time.Now().UTC().Add(-time.Hour),
	}})
	if err != nil {
		t.Fatalf("create empty schedule: %v", err)
	}
	if _, err := st.CreateEscalationPolicy(ctx, "Empty policy", 1, []store.EscalationStep{
		{StepOrder: 1, DelayMinutes: 0, TargetType: "schedule", TargetID: schedule.ID},
	}); err != nil {
		t.Fatalf("create policy: %v", err)
	}
	incident := newEscalationIncident(t, ctx, st, "Zeta")
	if _, err := pool.Exec(ctx, `UPDATE incidents SET started_at = now() - interval '1 minute' WHERE id = $1`, incident.ID); err != nil {
		t.Fatalf("age incident: %v", err)
	}

	runEscalationCheck(t, ctx, deps)

	var escalations, notifications int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_escalations WHERE incident_id = $1`, incident.ID).Scan(&escalations); err != nil {
		t.Fatalf("count escalations: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notifications); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	if escalations != 0 || notifications != 0 {
		t.Fatalf("empty schedule escalations/notifications = %d/%d, want 0/0", escalations, notifications)
	}
}
