package configfile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type InboxRoutingRuleSpec struct {
	Name       string         `yaml:"name"`
	Position   int            `yaml:"position"`
	Conditions map[string]any `yaml:"conditions"`
	Action     map[string]any `yaml:"action"`
	Enabled    *bool          `yaml:"enabled"`
}

type InboxReplyTargetSpec struct {
	Name             string         `yaml:"name"`
	Priority         string         `yaml:"priority"`
	MinutesToReply   int            `yaml:"minutesToReply"`
	MinutesToResolve int            `yaml:"minutesToResolve"`
	BusinessHours    map[string]any `yaml:"businessHours"`
	Enabled          *bool          `yaml:"enabled"`
}

func inboxRoutingRuleRaw(spec InboxRoutingRuleSpec) (json.RawMessage, json.RawMessage, error) {
	conditions := spec.Conditions
	if conditions == nil {
		conditions = map[string]any{}
	}
	action := spec.Action
	if action == nil {
		action = map[string]any{}
	}
	condRaw, err := json.Marshal(conditions)
	if err != nil {
		return nil, nil, err
	}
	actionRaw, err := json.Marshal(action)
	if err != nil {
		return nil, nil, err
	}
	_, condRaw, actionRaw, err = store.ValidateInboxRule(spec.Name, condRaw, actionRaw)
	if err != nil {
		return nil, nil, err
	}
	return condRaw, actionRaw, nil
}

func inboxReplyTargetRaw(spec InboxReplyTargetSpec) (string, string, json.RawMessage, error) {
	raw := json.RawMessage(`{}`)
	if spec.BusinessHours != nil {
		var err error
		raw, err = json.Marshal(spec.BusinessHours)
		if err != nil {
			return "", "", nil, err
		}
	}
	return store.ValidateInboxReplyTarget(spec.Name, spec.Priority, spec.MinutesToReply, spec.MinutesToResolve, raw)
}

func validateInboxRoutingRules(rules []InboxRoutingRuleSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range rules {
		r := &rules[i]
		path := fmt.Sprintf("inboxRoutingRules[%d]", i)
		r.Name = strings.TrimSpace(r.Name)
		if seen[r.Name] {
			add("%s.name %q is duplicated", path, r.Name)
		}
		seen[r.Name] = true
		if r.Position < 0 || r.Position > 10000 {
			add("%s.position must be between 0 and 10000", path)
		}
		if _, _, err := inboxRoutingRuleRaw(*r); err != nil {
			add("%s must have a 1-120 character name, supported conditions and an action type of assign_member, assign_team, assign_oncall, set_priority or add_label with an optional value", path)
		}
	}
}

func validateInboxReplyTargets(targets []InboxReplyTargetSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range targets {
		t := &targets[i]
		path := fmt.Sprintf("inboxReplyTargets[%d]", i)
		t.Name = strings.TrimSpace(t.Name)
		if seen[t.Name] {
			add("%s.name %q is duplicated", path, t.Name)
		}
		seen[t.Name] = true
		if _, _, _, err := inboxReplyTargetRaw(*t); err != nil {
			add("%s must have a 1-120 character name, priority low/normal/high/urgent, minutesToReply 1-43200, minutesToResolve 1-86400 and valid businessHours", path)
		}
	}
}

func (p *planner) planInboxRoutingRules(ctx context.Context, rules []InboxRoutingRuleSpec, st *store.Store, summary *Summary) error {
	if len(rules) == 0 {
		return nil
	}
	existing, err := st.ListRoutingRules(ctx)
	if err != nil {
		return fmt.Errorf("load inbox routing rules: %w", err)
	}
	byName := map[string]store.RoutingRule{}
	counts := map[string]int{}
	for _, r := range existing {
		if counts[r.Name] == 0 {
			byName[r.Name] = r
		}
		counts[r.Name]++
	}
	for _, spec := range rules {
		condRaw, actionRaw, err := inboxRoutingRuleRaw(spec)
		if err != nil {
			return fmt.Errorf("inbox routing rule %s: %w", spec.Name, err)
		}
		enabled := true
		if spec.Enabled != nil {
			enabled = *spec.Enabled
		}
		if counts[spec.Name] > 1 {
			return fmt.Errorf("inbox routing rule name %q is ambiguous: %d existing rules use it", spec.Name, counts[spec.Name])
		}
		current, ok := byName[spec.Name]
		if !ok {
			summary.record("create", "inbox routing rule", spec.Name)
			spec := spec
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				if _, err := st.CreateRoutingRule(ctx, spec.Name, spec.Position, condRaw, actionRaw, enabled); err != nil {
					return fmt.Errorf("create inbox routing rule %s: %w", spec.Name, err)
				}
				return nil
			}})
			continue
		}
		if current.Position == spec.Position && current.Enabled == enabled && jsonEqual(current.Conditions, condRaw) && jsonEqual(current.Action, actionRaw) {
			summary.record("unchanged", "inbox routing rule", spec.Name)
			continue
		}
		summary.record("update", "inbox routing rule", spec.Name)
		ruleID := current.ID
		spec := spec
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			name := spec.Name
			position := spec.Position
			cond := condRaw
			act := actionRaw
			en := enabled
			if _, err := st.UpdateRoutingRule(ctx, ruleID, &name, &position, &cond, &act, &en); err != nil {
				return fmt.Errorf("update inbox routing rule %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

func (p *planner) planInboxReplyTargets(ctx context.Context, targets []InboxReplyTargetSpec, st *store.Store, summary *Summary) error {
	if len(targets) == 0 {
		return nil
	}
	existing, err := st.ListReplyTargets(ctx)
	if err != nil {
		return fmt.Errorf("load inbox reply targets: %w", err)
	}
	byName := map[string]store.ReplyTarget{}
	counts := map[string]int{}
	for _, t := range existing {
		if counts[t.Name] == 0 {
			byName[t.Name] = t
		}
		counts[t.Name]++
	}
	for _, spec := range targets {
		name, priority, bh, err := inboxReplyTargetRaw(spec)
		if err != nil {
			return fmt.Errorf("inbox reply target %s: %w", spec.Name, err)
		}
		enabled := true
		if spec.Enabled != nil {
			enabled = *spec.Enabled
		}
		if counts[spec.Name] > 1 {
			return fmt.Errorf("inbox reply target name %q is ambiguous: %d existing targets use it", spec.Name, counts[spec.Name])
		}
		current, ok := byName[spec.Name]
		if !ok {
			summary.record("create", "inbox reply target", spec.Name)
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				if _, err := st.CreateReplyTarget(ctx, name, priority, spec.MinutesToReply, spec.MinutesToResolve, bh, enabled); err != nil {
					return fmt.Errorf("create inbox reply target %s: %w", spec.Name, err)
				}
				return nil
			}})
			continue
		}
		if current.Priority == priority && current.MinutesToReply == spec.MinutesToReply &&
			current.MinutesToResolve == spec.MinutesToResolve && current.Enabled == enabled &&
			jsonEqual(current.BusinessHours, bh) {
			summary.record("unchanged", "inbox reply target", spec.Name)
			continue
		}
		summary.record("update", "inbox reply target", spec.Name)
		targetID := current.ID
		minReply := spec.MinutesToReply
		minResolve := spec.MinutesToResolve
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			n := name
			pr := priority
			b := bh
			en := enabled
			if _, err := st.UpdateReplyTarget(ctx, targetID, &n, &pr, &minReply, &minResolve, &b, &en); err != nil {
				return fmt.Errorf("update inbox reply target %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

// ValidateInboxConfig validates inbox config objects without touching the
// database.
func validateInboxConfig(f *File, add func(string, ...any)) {
	validateInboxRoutingRules(f.InboxRoutingRules, add)
	validateInboxReplyTargets(f.InboxReplyTargets, add)
}
