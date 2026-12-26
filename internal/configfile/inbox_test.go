package configfile

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

const inboxConfig = `version: 1
inboxRoutingRules:
  - name: Billing urgent
    position: 0
    conditions:
      keyword: billing
      channel: email
    action:
      type: set_priority
      value: urgent
  - name: Support round robin
    position: 1
    conditions:
      subjectKeyword: help
    action:
      type: assign_team
      value: support
    enabled: false
inboxReplyTargets:
  - name: Default
    priority: normal
    minutesToReply: 30
    minutesToResolve: 120
    businessHours:
      enabled: true
      timezone: America/New_York
      days: [1, 2, 3, 4, 5]
      start: "09:00"
      end: "17:00"
  - name: Urgent
    priority: urgent
    minutesToReply: 15
    minutesToResolve: 60
    enabled: true
`

func TestInboxConfigParseAndApply(t *testing.T) {
	ctx := context.Background()
	st := store.New(testdb.New(t))
	f, err := Parse([]byte(inboxConfig), getenv(nil))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(f.InboxRoutingRules) != 2 || len(f.InboxReplyTargets) != 2 {
		t.Fatalf("parsed counts = %d rules, %d targets", len(f.InboxRoutingRules), len(f.InboxReplyTargets))
	}

	dry, err := Apply(ctx, st, f, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.Created != 4 || dry.Updated != 0 {
		t.Fatalf("dry summary = %+v", dry)
	}
	if rules, _ := st.ListRoutingRules(ctx); len(rules) != 0 {
		t.Fatalf("dry run wrote %d rules", len(rules))
	}

	first, err := Apply(ctx, st, f, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if first.Created != 4 || first.Updated != 0 {
		t.Fatalf("first summary = %+v", first)
	}
	rules, err := st.ListRoutingRules(ctx)
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	if rules[0].Name != "Billing urgent" || !rules[0].Enabled || rules[1].Enabled {
		t.Fatalf("rules = %+v", rules)
	}
	var cond map[string]any
	_ = json.Unmarshal(rules[0].Conditions, &cond)
	if cond["keyword"] != "billing" || cond["channel"] != "email" {
		t.Fatalf("conditions = %s", rules[0].Conditions)
	}
	targets, err := st.ListReplyTargets(ctx)
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets = %+v, %v", targets, err)
	}
	if targets[0].Priority != "normal" || targets[0].MinutesToReply != 30 || targets[0].MinutesToResolve != 120 {
		t.Fatalf("target = %+v", targets[0])
	}
	var bh map[string]any
	_ = json.Unmarshal(targets[0].BusinessHours, &bh)
	if bh["enabled"] != true || bh["timezone"] != "America/New_York" {
		t.Fatalf("business hours = %s", targets[0].BusinessHours)
	}

	second, err := Apply(ctx, st, f, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if second.Created != 0 || second.Updated != 0 || second.Unchanged != 4 {
		t.Fatalf("second summary = %+v", second)
	}

	updatedRaw := strings.Replace(inboxConfig, "minutesToReply: 30", "minutesToReply: 45", 1)
	updatedRaw = strings.Replace(updatedRaw, "value: urgent", "value: high", 1)
	f2, err := Parse([]byte(updatedRaw), getenv(nil))
	if err != nil {
		t.Fatalf("Parse update: %v", err)
	}
	third, err := Apply(ctx, st, f2, false)
	if err != nil {
		t.Fatalf("update apply: %v", err)
	}
	if third.Created != 0 || third.Updated != 2 || third.Unchanged != 2 {
		t.Fatalf("third summary = %+v", third)
	}
	targets, _ = st.ListReplyTargets(ctx)
	for _, tg := range targets {
		if tg.Name == "Default" && tg.MinutesToReply != 45 {
			t.Fatalf("target not updated: %+v", tg)
		}
	}
	rules, _ = st.ListRoutingRules(ctx)
	var act map[string]any
	_ = json.Unmarshal(rules[0].Action, &act)
	if act["value"] != "high" {
		t.Fatalf("rule action not updated: %s", rules[0].Action)
	}
}

func TestInboxConfigRejectsInvalid(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`version: 1
inboxRoutingRules:
  - name: Bad
    conditions: {}
    action:
      type: explode
`, "inboxRoutingRules[0]"},
		{`version: 1
inboxRoutingRules:
  - name: Dup
    conditions: {}
    action: {type: set_priority, value: high}
  - name: Dup
    conditions: {}
    action: {type: set_priority, value: low}
`, "duplicated"},
		{`version: 1
inboxReplyTargets:
  - name: Bad
    priority: extreme
    minutesToReply: 10
    minutesToResolve: 20
`, "inboxReplyTargets[0]"},
		{`version: 1
inboxReplyTargets:
  - name: Bad hours
    priority: normal
    minutesToReply: 10
    minutesToResolve: 20
    businessHours:
      enabled: true
      start: "17:00"
      end: "09:00"
`, "inboxReplyTargets[0]"},
	}
	for _, tc := range cases {
		if _, err := Parse([]byte(tc.raw), getenv(nil)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("error = %v, want %s", err, tc.want)
		}
	}
}
