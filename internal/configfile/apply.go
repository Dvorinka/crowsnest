package configfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type Summary struct {
	Created   int
	Updated   int
	Unchanged int
	Lines     []string
}

func (s *Summary) record(action, kind, name string) {
	switch action {
	case "create":
		s.Created++
	case "update":
		s.Updated++
	default:
		s.Unchanged++
	}
	s.Lines = append(s.Lines, action+" "+kind+" "+name)
}

type operation struct {
	run func(context.Context) error
}

type planner struct {
	domainIDs   map[string]string
	monitorIDs  map[string]string
	channelIDs  map[string]string
	domainNames map[string]bool
	monitorPlan map[string]bool
	channelPlan map[string]bool
	ops         []operation
}

// Apply reconciles the named objects in f. It is deliberately additive:
// objects missing from the file are left untouched. dryRun plans and validates
// the same reconciliation without writing it.
func Apply(ctx context.Context, st *store.Store, f *File, dryRun bool) (*Summary, error) {
	if f == nil {
		return nil, errors.New("config is empty")
	}
	if err := validateStatic(f); err != nil {
		return nil, err
	}
	p := &planner{
		domainIDs:   map[string]string{},
		monitorIDs:  map[string]string{},
		channelIDs:  map[string]string{},
		domainNames: map[string]bool{},
		monitorPlan: map[string]bool{},
		channelPlan: map[string]bool{},
	}
	summary := &Summary{}

	var settings store.Settings
	if f.Settings != nil {
		var err error
		settings, err = st.Settings(ctx)
		if err != nil {
			return nil, fmt.Errorf("load settings: %w", err)
		}
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("load domains: %w", err)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("load monitors: %w", err)
	}
	channels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("load notification channels: %w", err)
	}
	rules, err := st.ListNotificationRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("load notification rules: %w", err)
	}

	domainByName := map[string]store.Domain{}
	for _, d := range domains {
		domainByName[d.Name] = d
		if d.ArchivedAt == nil {
			p.domainNames[d.Name] = true
			p.domainIDs[d.Name] = d.ID
		}
	}
	monitorByName, monitorCounts := monitorIndex(monitors)
	for name, m := range monitorByName {
		if monitorCounts[name] == 1 {
			p.monitorIDs[name] = m.ID
		}
	}
	channelByName, channelCounts := channelIndex(channels)
	for name, ch := range channelByName {
		if channelCounts[name] == 1 {
			p.channelIDs[name] = ch.ID
		}
	}
	ruleByName, ruleCounts := notificationRuleIndex(rules)

	planSettings(f.Settings, settings, st, summary, p)
	if err := p.planDomains(f.Domains, domainByName, st, summary); err != nil {
		return nil, err
	}
	if err := p.planChannels(f.NotificationChannels, channelByName, channelCounts, st, summary); err != nil {
		return nil, err
	}
	if err := p.planMonitors(f.Monitors, monitorByName, monitorCounts, st, summary); err != nil {
		return nil, err
	}
	if err := p.planNotificationRules(f.NotificationRules, ruleByName, ruleCounts, channelCounts, monitorCounts, st, summary); err != nil {
		return nil, err
	}
	if err := p.planStatusPages(ctx, f.StatusPages, monitorCounts, st, summary); err != nil {
		return nil, err
	}
	if err := p.planDashboards(ctx, f.Dashboards, st, summary); err != nil {
		return nil, err
	}
	if err := p.planInboxRoutingRules(ctx, f.InboxRoutingRules, st, summary); err != nil {
		return nil, err
	}
	if err := p.planInboxReplyTargets(ctx, f.InboxReplyTargets, st, summary); err != nil {
		return nil, err
	}

	for _, op := range p.ops {
		if dryRun || op.run == nil {
			continue
		}
		if err := op.run(ctx); err != nil {
			return summary, err
		}
	}
	return summary, nil
}

func monitorIndex(monitors []store.Monitor) (map[string]store.Monitor, map[string]int) {
	byName := map[string]store.Monitor{}
	counts := map[string]int{}
	for _, m := range monitors {
		if counts[m.Name] == 0 {
			byName[m.Name] = m
		}
		counts[m.Name]++
	}
	return byName, counts
}

func channelIndex(channels []store.NotificationChannel) (map[string]store.NotificationChannel, map[string]int) {
	byName := map[string]store.NotificationChannel{}
	counts := map[string]int{}
	for _, ch := range channels {
		if counts[ch.Name] == 0 {
			byName[ch.Name] = ch
		}
		counts[ch.Name]++
	}
	return byName, counts
}

func notificationRuleIndex(rules []store.NotificationRule) (map[string]store.NotificationRule, map[string]int) {
	byName := map[string]store.NotificationRule{}
	counts := map[string]int{}
	for _, r := range rules {
		if counts[r.Name] == 0 {
			byName[r.Name] = r
		}
		counts[r.Name]++
	}
	return byName, counts
}

func planSettings(spec *SettingsSpec, current store.Settings, st *store.Store, summary *Summary, p *planner) {
	if spec == nil {
		return
	}
	desired := current
	if spec.OrgName != nil {
		desired.OrgName = strings.TrimSpace(*spec.OrgName)
	}
	if spec.PublicURL != nil {
		desired.PublicURL = strings.TrimRight(strings.TrimSpace(*spec.PublicURL), "/")
	}
	if spec.DomainRecheckSeconds != nil {
		desired.DomainRecheckSeconds = *spec.DomainRecheckSeconds
	}
	if spec.RetentionDays != nil {
		desired.RetentionDays = *spec.RetentionDays
	}
	if spec.QuietHours != nil {
		raw, _ := json.Marshal(*spec.QuietHours)
		desired.QuietHours = raw
	}
	changed := desired.OrgName != current.OrgName || desired.PublicURL != current.PublicURL ||
		desired.DomainRecheckSeconds != current.DomainRecheckSeconds || desired.RetentionDays != current.RetentionDays ||
		!jsonEqual(desired.QuietHours, current.QuietHours)
	if !changed {
		summary.record("unchanged", "settings", "current")
		return
	}
	summary.record("update", "settings", "current")
	p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
		if err := st.UpdateSettings(ctx, desired); err != nil {
			return fmt.Errorf("update settings: %w", err)
		}
		return nil
	}})
}

func (p *planner) planDomains(specs []DomainSpec, existing map[string]store.Domain, st *store.Store, summary *Summary) error {
	for _, spec := range specs {
		p.domainNames[spec.Name] = true
		current, ok := existing[spec.Name]
		if ok && current.ArchivedAt != nil {
			return fmt.Errorf("domain %s is archived; archived domains cannot be managed as code", spec.Name)
		}
		if !ok {
			summary.record("create", "domain", spec.Name)
			spec := spec
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				normalized, err := intel.NormalizeDomain(spec.Name)
				if err != nil {
					return fmt.Errorf("normalize domain %s: %w", spec.Name, err)
				}
				token, err := randomToken()
				if err != nil {
					return fmt.Errorf("create verification token for %s: %w", spec.Name, err)
				}
				tags := []string{}
				if spec.Tags != nil {
					tags = *spec.Tags
				}
				created, err := st.CreateDomain(ctx, normalized.Name, normalized.UnicodeName, normalized.Registrable, token, tags)
				if err != nil {
					return fmt.Errorf("create domain %s: %w", spec.Name, err)
				}
				p.domainIDs[spec.Name] = created.ID
				if spec.DomainThresholds != nil || spec.CertThresholds != nil {
					domainThresholds := created.DomainThresholds
					certThresholds := created.CertThresholds
					if spec.DomainThresholds != nil {
						domainThresholds = *spec.DomainThresholds
					}
					if spec.CertThresholds != nil {
						certThresholds = *spec.CertThresholds
					}
					if err := st.UpdateDomain(ctx, created.ID, tags, domainThresholds, certThresholds); err != nil {
						return fmt.Errorf("set thresholds for domain %s: %w", spec.Name, err)
					}
				}
				return nil
			}})
			continue
		}

		tags := current.Tags
		if spec.Tags != nil {
			tags = *spec.Tags
		}
		domainThresholds := current.DomainThresholds
		if spec.DomainThresholds != nil {
			domainThresholds = *spec.DomainThresholds
		}
		certThresholds := current.CertThresholds
		if spec.CertThresholds != nil {
			certThresholds = *spec.CertThresholds
		}
		if slices.Equal(tags, current.Tags) && slices.Equal(domainThresholds, current.DomainThresholds) && slices.Equal(certThresholds, current.CertThresholds) {
			summary.record("unchanged", "domain", spec.Name)
			continue
		}
		summary.record("update", "domain", spec.Name)
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			if err := st.UpdateDomain(ctx, current.ID, tags, domainThresholds, certThresholds); err != nil {
				return fmt.Errorf("update domain %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

func desiredChannelConfig(spec ChannelSpec, existing *store.NotificationChannel) (json.RawMessage, error) {
	if spec.Config == nil {
		if existing != nil && len(existing.Config) > 0 {
			return existing.Config, nil
		}
		return json.RawMessage(`{}`), nil
	}
	return jsonObject(*spec.Config)
}

func (p *planner) planChannels(specs []ChannelSpec, existing map[string]store.NotificationChannel, counts map[string]int, st *store.Store, summary *Summary) error {
	for _, spec := range specs {
		p.channelPlan[spec.Name] = true
		current, ok := existing[spec.Name]
		if counts[spec.Name] > 1 {
			return fmt.Errorf("notification channel name %q is ambiguous: %d existing channels use it", spec.Name, counts[spec.Name])
		}
		enabled := true
		if spec.Enabled != nil {
			enabled = *spec.Enabled
		}
		if !ok {
			config, err := desiredChannelConfig(spec, nil)
			if err != nil {
				return fmt.Errorf("notification channel %s: %w", spec.Name, err)
			}
			summary.record("create", "notification channel", spec.Name)
			spec := spec
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				created, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
					Name: spec.Name, Kind: spec.Kind, Target: spec.Target, Events: spec.Events, Enabled: enabled, Config: config,
				})
				if err != nil {
					return fmt.Errorf("create notification channel %s: %w", spec.Name, err)
				}
				p.channelIDs[spec.Name] = created.ID
				return nil
			}})
			continue
		}

		config, err := desiredChannelConfig(spec, &current)
		if err != nil {
			return fmt.Errorf("notification channel %s: %w", spec.Name, err)
		}
		changed := current.Kind != spec.Kind || current.Target != spec.Target || !slices.Equal(current.Events, spec.Events) || current.Enabled != enabled || !jsonEqual(current.Config, config)
		if !changed {
			summary.record("unchanged", "notification channel", spec.Name)
			continue
		}
		summary.record("update", "notification channel", spec.Name)
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			current.Name = spec.Name
			current.Kind = spec.Kind
			current.Target = spec.Target
			current.Events = spec.Events
			current.Enabled = enabled
			current.Config = config
			if err := st.UpdateNotificationChannel(ctx, current); err != nil {
				return fmt.Errorf("update notification channel %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

func (p *planner) channelID(name string) (string, error) {
	id, ok := p.channelIDs[name]
	if !ok {
		return "", fmt.Errorf("notification channel %s has not been created", name)
	}
	return id, nil
}

func (p *planner) ruleMatchValue(spec RuleSpec) (string, error) {
	switch spec.MatchType {
	case "domain":
		id, err := p.domainID(spec.MatchValue)
		if err != nil || id == nil {
			return "", err
		}
		return *id, nil
	case "monitor":
		id, ok := p.monitorIDs[spec.MatchValue]
		if !ok {
			return "", fmt.Errorf("monitor %s has not been created", spec.MatchValue)
		}
		return id, nil
	default:
		return spec.MatchValue, nil
	}
}

func (p *planner) planNotificationRules(specs []RuleSpec, existing map[string]store.NotificationRule, counts map[string]int, channelCounts map[string]int, monitorCounts map[string]int, st *store.Store, summary *Summary) error {
	for _, spec := range specs {
		if !p.channelPlan[spec.Channel] {
			if channelCounts[spec.Channel] > 1 {
				return fmt.Errorf("notification rule %s references ambiguous channel name %q", spec.Name, spec.Channel)
			}
			if channelCounts[spec.Channel] == 0 {
				return fmt.Errorf("notification rule %s references unknown channel %q", spec.Name, spec.Channel)
			}
		}
		if spec.MatchType == "monitor" && !p.monitorPlan[spec.MatchValue] {
			if monitorCounts[spec.MatchValue] > 1 {
				return fmt.Errorf("notification rule %s references ambiguous monitor name %q", spec.Name, spec.MatchValue)
			}
			if monitorCounts[spec.MatchValue] == 0 {
				return fmt.Errorf("notification rule %s references unknown monitor %q", spec.Name, spec.MatchValue)
			}
		}
		if spec.MatchType == "domain" && !p.domainNames[spec.MatchValue] {
			return fmt.Errorf("notification rule %s references unknown domain %q", spec.Name, spec.MatchValue)
		}
		current, ok := existing[spec.Name]
		if counts[spec.Name] > 1 {
			return fmt.Errorf("notification rule name %q is ambiguous: %d existing rules use it", spec.Name, counts[spec.Name])
		}
		enabled := true
		if spec.Enabled != nil {
			enabled = *spec.Enabled
		}
		if !ok {
			summary.record("create", "notification rule", spec.Name)
			spec := spec
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				channelID, err := p.channelID(spec.Channel)
				if err != nil {
					return fmt.Errorf("create notification rule %s: %w", spec.Name, err)
				}
				matchValue, err := p.ruleMatchValue(spec)
				if err != nil {
					return fmt.Errorf("create notification rule %s: %w", spec.Name, err)
				}
				_, err = st.CreateNotificationRule(ctx, store.NotificationRule{
					Name: spec.Name, Event: spec.Event, MatchType: spec.MatchType, MatchValue: matchValue, ChannelID: channelID, Enabled: enabled,
				})
				if err != nil {
					return fmt.Errorf("create notification rule %s: %w", spec.Name, err)
				}
				return nil
			}})
			continue
		}

		desiredChannelID, channelErr := p.channelID(spec.Channel)
		desiredMatchValue, matchErr := p.ruleMatchValue(spec)
		changed := channelErr != nil || matchErr != nil || current.Event != spec.Event || current.MatchType != spec.MatchType ||
			current.MatchValue != desiredMatchValue || current.ChannelID != desiredChannelID || current.Enabled != enabled
		if !changed {
			summary.record("unchanged", "notification rule", spec.Name)
			continue
		}
		summary.record("update", "notification rule", spec.Name)
		spec := spec
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			channelID, err := p.channelID(spec.Channel)
			if err != nil {
				return fmt.Errorf("update notification rule %s: %w", spec.Name, err)
			}
			matchValue, err := p.ruleMatchValue(spec)
			if err != nil {
				return fmt.Errorf("update notification rule %s: %w", spec.Name, err)
			}
			current.Event = spec.Event
			current.MatchType = spec.MatchType
			current.MatchValue = matchValue
			current.ChannelID = channelID
			current.Enabled = enabled
			if err := st.UpdateNotificationRule(ctx, current); err != nil {
				return fmt.Errorf("update notification rule %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

func pushToken(raw json.RawMessage) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	token, _ := obj["pushToken"].(string)
	return token
}

func desiredMonitorConfig(spec MonitorSpec, existing *store.Monitor) (json.RawMessage, error) {
	var raw json.RawMessage
	if spec.Config == nil {
		if existing != nil && len(existing.Config) > 0 {
			raw = existing.Config
		} else {
			raw = json.RawMessage(`{}`)
		}
	} else {
		var err error
		raw, err = jsonObject(*spec.Config)
		if err != nil {
			return nil, err
		}
	}
	if spec.Type != "push" {
		return raw, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		obj = map[string]any{}
	}
	if token, _ := obj["pushToken"].(string); token == "" {
		if existing != nil {
			token = pushToken(existing.Config)
		}
		if token == "" {
			var err error
			token, err = randomToken()
			if err != nil {
				return nil, err
			}
		}
		obj["pushToken"] = token
	}
	return json.Marshal(obj)
}

func (p *planner) domainID(name string) (*string, error) {
	if name == "" {
		return nil, nil
	}
	id, ok := p.domainIDs[name]
	if !ok {
		return nil, fmt.Errorf("domain %s has not been created", name)
	}
	return &id, nil
}

func sameDomainLink(current *string, desired *string) bool {
	if current == nil || desired == nil {
		return current == nil && desired == nil
	}
	return *current == *desired
}

func (p *planner) planMonitors(specs []MonitorSpec, existing map[string]store.Monitor, counts map[string]int, st *store.Store, summary *Summary) error {
	for _, spec := range specs {
		p.monitorPlan[spec.Name] = true
		if spec.DomainName != "" && !p.domainNames[spec.DomainName] {
			return fmt.Errorf("monitor %s references unknown domain %s", spec.Name, spec.DomainName)
		}
		current, ok := existing[spec.Name]
		if counts[spec.Name] > 1 {
			return fmt.Errorf("monitor name %q is ambiguous: %d existing monitors use it", spec.Name, counts[spec.Name])
		}
		if !ok {
			config, err := desiredMonitorConfig(spec, nil)
			if err != nil {
				return fmt.Errorf("monitor %s: %w", spec.Name, err)
			}
			summary.record("create", "monitor", spec.Name)
			spec := spec
			p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
				domainID, err := p.domainID(spec.DomainName)
				if err != nil {
					return fmt.Errorf("create monitor %s: %w", spec.Name, err)
				}
				created, err := st.CreateMonitor(ctx, store.Monitor{
					Name: spec.Name, Type: spec.Type, Target: spec.Target, DomainID: domainID,
					IntervalSeconds: spec.IntervalSeconds, TimeoutSeconds: spec.TimeoutSeconds, Retries: spec.Retries,
					Config: config, Region: spec.region, MinRegions: spec.MinRegions, RequiredRegions: spec.RequiredRegions,
				})
				if err != nil {
					return fmt.Errorf("create monitor %s: %w", spec.Name, err)
				}
				p.monitorIDs[spec.Name] = created.ID
				return nil
			}})
			continue
		}

		config, err := desiredMonitorConfig(spec, &current)
		if err != nil {
			return fmt.Errorf("monitor %s: %w", spec.Name, err)
		}
		var desiredDomainID *string
		domainKnown := spec.DomainName == ""
		if id, ok := p.domainIDs[spec.DomainName]; spec.DomainName != "" && ok {
			desiredDomainID = &id
			domainKnown = true
		}
		changed := current.Type != spec.Type || current.Target != spec.Target ||
			current.IntervalSeconds != spec.IntervalSeconds || current.TimeoutSeconds != spec.TimeoutSeconds || current.Retries != spec.Retries ||
			current.Region != spec.region || current.MinRegions != spec.MinRegions || current.RequiredRegions != spec.RequiredRegions ||
			!jsonEqual(current.Config, config) || !domainKnown || !sameDomainLink(current.DomainID, desiredDomainID)
		if !changed {
			summary.record("unchanged", "monitor", spec.Name)
			continue
		}
		summary.record("update", "monitor", spec.Name)
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			domainID, err := p.domainID(spec.DomainName)
			if err != nil {
				return fmt.Errorf("update monitor %s: %w", spec.Name, err)
			}
			current.Name = spec.Name
			current.Type = spec.Type
			current.Target = spec.Target
			current.DomainID = domainID
			current.IntervalSeconds = spec.IntervalSeconds
			current.TimeoutSeconds = spec.TimeoutSeconds
			current.Retries = spec.Retries
			current.Config = config
			current.Region = spec.region
			current.MinRegions = spec.MinRegions
			current.RequiredRegions = spec.RequiredRegions
			if err := st.UpdateMonitor(ctx, current); err != nil {
				return fmt.Errorf("update monitor %s: %w", spec.Name, err)
			}
			return nil
		}})
	}
	return nil
}

type statusGroupJSON struct {
	Name       string   `json:"name"`
	MonitorIDs []string `json:"monitorIds"`
}

func (p *planner) statusGroups(spec StatusPageSpec) (json.RawMessage, error) {
	groups := make([]statusGroupJSON, 0, len(spec.Groups))
	for _, group := range spec.Groups {
		ids := make([]string, 0, len(group.Monitors))
		for _, name := range group.Monitors {
			id, ok := p.monitorIDs[name]
			if !ok {
				return nil, fmt.Errorf("monitor %s has not been created", name)
			}
			ids = append(ids, id)
		}
		groups = append(groups, statusGroupJSON{Name: strings.TrimSpace(group.Name), MonitorIDs: ids})
	}
	return json.Marshal(groups)
}

func (p *planner) planStatusPages(ctx context.Context, specs []StatusPageSpec, monitorCounts map[string]int, st *store.Store, summary *Summary) error {
	for _, spec := range specs {
		for _, group := range spec.Groups {
			for _, name := range group.Monitors {
				if p.monitorPlan[name] {
					continue
				}
				if monitorCounts[name] > 1 {
					return fmt.Errorf("status page %s references ambiguous monitor name %q", spec.Slug, name)
				}
				if monitorCounts[name] == 0 {
					return fmt.Errorf("status page %s references unknown monitor %q", spec.Slug, name)
				}
			}
		}
		current, err := st.StatusPageBySlug(ctx, spec.Slug)
		notFound := errors.Is(err, store.ErrNotFound)
		if err != nil && !notFound {
			return fmt.Errorf("load status page %s: %w", spec.Slug, err)
		}
		groups, groupsErr := p.statusGroups(spec)
		changed := notFound || strings.TrimSpace(spec.Title) != current.Title || groupsErr != nil || !jsonEqual(current.Groups, groups)
		action := "update"
		if notFound {
			action = "create"
		}
		if !changed {
			summary.record("unchanged", "status page", spec.Slug)
			continue
		}
		summary.record(action, "status page", spec.Slug)
		spec := spec
		p.ops = append(p.ops, operation{run: func(ctx context.Context) error {
			groups, err := p.statusGroups(spec)
			if err != nil {
				return fmt.Errorf("save status page %s: %w", spec.Slug, err)
			}
			if _, err := st.UpsertStatusPage(ctx, spec.Slug, strings.TrimSpace(spec.Title), groups); err != nil {
				return fmt.Errorf("save status page %s: %w", spec.Slug, err)
			}
			return nil
		}})
	}
	return nil
}
