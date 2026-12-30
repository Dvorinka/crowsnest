// Package configfile parses and applies crowsnest YAML configuration.
package configfile

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

type File struct {
	Version              int                    `yaml:"version"`
	Settings             *SettingsSpec          `yaml:"settings"`
	RuntimeSettings      map[string]string      `yaml:"runtimeSettings"`
	Domains              []DomainSpec           `yaml:"domains"`
	Monitors             []MonitorSpec          `yaml:"monitors"`
	NotificationChannels []ChannelSpec          `yaml:"notificationChannels"`
	NotificationRules    []RuleSpec             `yaml:"notificationRules"`
	StatusPages          []StatusPageSpec       `yaml:"statusPages"`
	Dashboards           []DashboardSpec        `yaml:"dashboards"`
	InboxRoutingRules    []InboxRoutingRuleSpec `yaml:"inboxRoutingRules"`
	InboxReplyTargets    []InboxReplyTargetSpec `yaml:"inboxReplyTargets"`
}

type DashboardSpec struct {
	Name        string                    `yaml:"name"`
	Description string                    `yaml:"description"`
	Tags        []string                  `yaml:"tags"`
	Variables   []store.DashboardVariable `yaml:"variables"`
	Panels      []PanelSpec               `yaml:"panels"`
}

type PanelSpec struct {
	Title       string          `yaml:"title"`
	Kind        string          `yaml:"kind"`
	Query       string          `yaml:"query"`
	Unit        string          `yaml:"unit"`
	Description string          `yaml:"description"`
	X           int             `yaml:"x"`
	Y           int             `yaml:"y"`
	W           int             `yaml:"w"`
	H           int             `yaml:"h"`
	Options     *map[string]any `yaml:"options"`
}

type SettingsSpec struct {
	OrgName              *string         `yaml:"orgName"`
	PublicURL            *string         `yaml:"publicUrl"`
	DomainRecheckSeconds *int            `yaml:"domainRecheckSeconds"`
	RetentionDays        *int            `yaml:"retentionDays"`
	QuietHours           *map[string]any `yaml:"quietHours"`
}

type DomainSpec struct {
	Name             string    `yaml:"name"`
	Tags             *[]string `yaml:"tags"`
	DomainThresholds *[]int32  `yaml:"domainThresholds"`
	CertThresholds   *[]int32  `yaml:"certThresholds"`
}

type MonitorSpec struct {
	Name            string          `yaml:"name"`
	Type            string          `yaml:"type"`
	Target          string          `yaml:"target"`
	DomainName      string          `yaml:"domainName"`
	IntervalSeconds int             `yaml:"intervalSeconds"`
	TimeoutSeconds  int             `yaml:"timeoutSeconds"`
	Retries         int             `yaml:"retries"`
	Regions         []string        `yaml:"regions"`
	MinRegions      int             `yaml:"minRegions"`
	RequiredRegions int             `yaml:"requiredRegions"`
	Config          *map[string]any `yaml:"config"`

	region string
}

type ChannelSpec struct {
	Name    string          `yaml:"name"`
	Kind    string          `yaml:"kind"`
	Target  string          `yaml:"target"`
	Events  []string        `yaml:"events"`
	Enabled *bool           `yaml:"enabled"`
	Config  *map[string]any `yaml:"config"`
}

type RuleSpec struct {
	Name       string `yaml:"name"`
	Event      string `yaml:"event"`
	MatchType  string `yaml:"matchType"`
	MatchValue string `yaml:"matchValue"`
	Channel    string `yaml:"channel"`
	Enabled    *bool  `yaml:"enabled"`
}

type StatusPageSpec struct {
	Slug   string            `yaml:"slug"`
	Title  string            `yaml:"title"`
	Groups []StatusGroupSpec `yaml:"groups"`
}

type StatusGroupSpec struct {
	Name     string   `yaml:"name"`
	Monitors []string `yaml:"monitors"`
}

type validationError struct{ problems []string }

func (e *validationError) Error() string {
	return "invalid config:\n- " + strings.Join(e.problems, "\n- ")
}

var envReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Parse reads one YAML document, expands ${ENV_VAR} references in strings and
// validates everything that does not require database state.
func Parse(data []byte, getenv func(string) string) (*File, error) {
	strict := yaml.NewDecoder(bytes.NewReader(data))
	strict.KnownFields(true)
	var checked File
	if err := strict.Decode(&checked); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	var extra any
	if err := strict.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse config: use exactly one YAML document")
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	missing := map[string]bool{}
	expandEnv(&root, getenv, missing)
	if len(missing) > 0 {
		names := make([]string, 0, len(missing))
		for name := range missing {
			names = append(names, name)
		}
		slices.Sort(names)
		return nil, fmt.Errorf("missing environment variables: %s", strings.Join(names, ", "))
	}
	var out File
	if err := root.Decode(&out); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := validateStatic(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func expandEnv(node *yaml.Node, getenv func(string) string, missing map[string]bool) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		node.Value = envReference.ReplaceAllStringFunc(node.Value, func(match string) string {
			name := strings.TrimSuffix(strings.TrimPrefix(match, "${"), "}")
			value := getenv(name)
			if value == "" {
				missing[name] = true
				return match
			}
			return value
		})
	}
	for _, child := range node.Content {
		expandEnv(child, getenv, missing)
	}
}

func validateStatic(f *File) error {
	problems := []string{}
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	if f.Version != 1 {
		add("version must be 1")
	}
	if f.Settings == nil && len(f.RuntimeSettings) == 0 && len(f.Domains) == 0 && len(f.Monitors) == 0 && len(f.NotificationChannels) == 0 && len(f.NotificationRules) == 0 && len(f.StatusPages) == 0 && len(f.Dashboards) == 0 && len(f.InboxRoutingRules) == 0 && len(f.InboxReplyTargets) == 0 {
		add("define at least one of settings, runtimeSettings, domains, monitors, notificationChannels, notificationRules, statusPages, dashboards, inboxRoutingRules or inboxReplyTargets")
	}
	validateSettings(f.Settings, add)
	validateRuntimeSettings(f.RuntimeSettings, add)
	validateDomains(f.Domains, add)
	validateMonitors(f.Monitors, add)
	validateChannels(f.NotificationChannels, add)
	validateNotificationRules(f.NotificationRules, add)
	validateStatusPages(f.StatusPages, add)
	validateDashboards(f.Dashboards, add)
	validateInboxConfig(f, add)
	if len(problems) > 0 {
		return &validationError{problems: problems}
	}
	return nil
}

func validateSettings(s *SettingsSpec, add func(string, ...any)) {
	if s == nil {
		return
	}
	if s.OrgName != nil && (strings.TrimSpace(*s.OrgName) == "" || utf8.RuneCountInString(*s.OrgName) > 120) {
		add("settings.orgName must be 1-120 characters")
	}
	if s.PublicURL != nil {
		u, err := url.Parse(strings.TrimRight(strings.TrimSpace(*s.PublicURL), "/"))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			add("settings.publicUrl must be an absolute http(s) URL")
		}
	}
	if s.DomainRecheckSeconds != nil && (*s.DomainRecheckSeconds < 300 || *s.DomainRecheckSeconds > 7*86400) {
		add("settings.domainRecheckSeconds must be between 300 and 604800")
	}
	if s.RetentionDays != nil && (*s.RetentionDays < 1 || *s.RetentionDays > 3650) {
		add("settings.retentionDays must be between 1 and 3650")
	}
	if s.QuietHours != nil {
		raw, _ := json.Marshal(*s.QuietHours)
		if err := notify.ValidateQuietHours(raw); err != nil {
			add("settings.quietHours: %s", err)
		}
	}
}

func validateRuntimeSettings(values map[string]string, add func(string, ...any)) {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		def, ok := settings.Lookup(key)
		if !ok {
			add("runtimeSettings.%s is not a registered runtime setting", key)
			continue
		}
		if def.BootstrapOnly {
			add("runtimeSettings.%s is bootstrap-only; configure it through ENV", key)
			continue
		}
		if err := settings.Validate(def, values[key]); err != nil {
			add("runtimeSettings.%s: %s", key, err)
		}
	}
}

func validateDomains(domains []DomainSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range domains {
		d := &domains[i]
		path := fmt.Sprintf("domains[%d]", i)
		normalized, err := intel.NormalizeDomain(d.Name)
		if err != nil {
			add("%s.name: %s", path, err)
			continue
		}
		d.Name = normalized.Name
		if seen[d.Name] {
			add("%s.name %q is duplicated", path, d.Name)
		}
		seen[d.Name] = true
		if d.Tags != nil {
			tags, ok := validate.Tags(*d.Tags)
			if !ok {
				add("%s.tags must be lowercase words up to 40 characters, without commas or semicolons", path)
			} else {
				*d.Tags = tags
			}
		}
		if d.DomainThresholds != nil && !validate.Thresholds(*d.DomainThresholds) {
			add("%s.domainThresholds must contain 1-10 values between 0 and 365", path)
		}
		if d.CertThresholds != nil && !validate.Thresholds(*d.CertThresholds) {
			add("%s.certThresholds must contain 1-10 values between 0 and 365", path)
		}
	}
}

func validateMonitors(monitors []MonitorSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range monitors {
		m := &monitors[i]
		path := fmt.Sprintf("monitors[%d]", i)
		m.Name = strings.TrimSpace(m.Name)
		m.Type = strings.ToLower(strings.TrimSpace(m.Type))
		m.Target = strings.TrimSpace(m.Target)
		m.DomainName = strings.ToLower(strings.TrimSpace(m.DomainName))
		if m.Name == "" || utf8.RuneCountInString(m.Name) > 120 {
			add("%s.name must be 1-120 characters", path)
		}
		if seen[m.Name] {
			add("%s.name %q is duplicated", path, m.Name)
		}
		seen[m.Name] = true
		if !validate.MonitorType(m.Type) {
			add("%s.type %q is not supported", path, m.Type)
		} else if !validate.MonitorTarget(m.Type, m.Target) {
			add("%s.target is not valid for type %q", path, m.Type)
		}
		if m.IntervalSeconds < 5 || m.IntervalSeconds > 86400 {
			add("%s.intervalSeconds must be between 5 and 86400", path)
		}
		if m.TimeoutSeconds == 0 {
			m.TimeoutSeconds = 10
		}
		if m.TimeoutSeconds < 1 || m.TimeoutSeconds > 120 {
			add("%s.timeoutSeconds must be between 1 and 120", path)
		}
		if m.Retries < 0 || m.Retries > 10 {
			add("%s.retries must be between 0 and 10", path)
		}
		if m.MinRegions == 0 {
			m.MinRegions = 1
		}
		if m.RequiredRegions == 0 {
			m.RequiredRegions = 1
		}
		region, err := validate.Regions(m.Type, m.Regions, m.MinRegions, m.RequiredRegions)
		if err != nil {
			add("%s.regions: %s", path, err)
		}
		m.region = region
		if m.DomainName != "" {
			if normalized, err := intel.NormalizeDomain(m.DomainName); err != nil {
				add("%s.domainName: %s", path, err)
			} else {
				m.DomainName = normalized.Name
			}
		}
	}
}

func validateChannels(channels []ChannelSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range channels {
		ch := &channels[i]
		path := fmt.Sprintf("notificationChannels[%d]", i)
		ch.Name = strings.TrimSpace(ch.Name)
		ch.Kind = strings.ToLower(strings.TrimSpace(ch.Kind))
		ch.Target = strings.TrimSpace(ch.Target)
		if ch.Name == "" || utf8.RuneCountInString(ch.Name) > 120 {
			add("%s.name must be 1-120 characters", path)
		}
		if seen[ch.Name] {
			add("%s.name %q is duplicated", path, ch.Name)
		}
		seen[ch.Name] = true
		if ch.Kind != "email" && ch.Kind != "webhook" && ch.Kind != "matrix" && ch.Kind != "herald" && ch.Kind != "webpush" {
			add("%s.kind must be email, webhook, matrix, herald or webpush", path)
		} else if !validate.ChannelTarget(ch.Kind, ch.Target) {
			add("%s.target is not valid for kind %q", path, ch.Kind)
		}
		if len(ch.Events) == 0 {
			ch.Events = []string{"down", "expiry", "change"}
		}
		if !validate.ChannelEvents(ch.Events) {
			add("%s.events may contain only down, expiry, change and test", path)
		}
		raw := json.RawMessage(`{}`)
		if ch.Config != nil {
			raw, _ = json.Marshal(*ch.Config)
		}
		if err := notify.ValidateChannelConfig(ch.Kind, raw); err != nil {
			add("%s.config: %s", path, err)
		}
	}
}

func validateNotificationRules(rules []RuleSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range rules {
		r := &rules[i]
		path := fmt.Sprintf("notificationRules[%d]", i)
		r.Name = strings.TrimSpace(r.Name)
		r.Event = strings.ToLower(strings.TrimSpace(r.Event))
		r.MatchType = strings.ToLower(strings.TrimSpace(r.MatchType))
		r.MatchValue = strings.TrimSpace(r.MatchValue)
		r.Channel = strings.TrimSpace(r.Channel)
		if r.Name == "" || utf8.RuneCountInString(r.Name) > 120 {
			add("%s.name must be 1-120 characters", path)
		}
		if seen[r.Name] {
			add("%s.name %q is duplicated", path, r.Name)
		}
		seen[r.Name] = true
		if r.Event != "down" && r.Event != "expiry" && r.Event != "change" {
			add("%s.event must be down, expiry or change", path)
		}
		if r.MatchType != "all" && r.MatchType != "tag" && r.MatchType != "domain" && r.MatchType != "monitor" {
			add("%s.matchType must be all, tag, domain or monitor", path)
		}
		if r.Channel == "" {
			add("%s.channel must name a notification channel", path)
		}
		switch r.MatchType {
		case "all":
			if r.MatchValue != "" {
				add("%s.matchValue must be empty for all rules", path)
			}
		case "tag":
			tags, ok := validate.Tags([]string{r.MatchValue})
			if !ok || len(tags) != 1 {
				add("%s.matchValue must be one lowercase tag up to 40 characters, without commas or semicolons", path)
			} else {
				r.MatchValue = tags[0]
			}
		case "domain":
			if r.MatchValue == "" {
				add("%s.matchValue must name a domain", path)
			} else if normalized, err := intel.NormalizeDomain(r.MatchValue); err != nil {
				add("%s.matchValue: %s", path, err)
			} else {
				r.MatchValue = normalized.Name
			}
		case "monitor":
			if r.MatchValue == "" {
				add("%s.matchValue must name a monitor", path)
			}
		}
	}
}

func validateStatusPages(pages []StatusPageSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i, page := range pages {
		path := fmt.Sprintf("statusPages[%d]", i)
		if !validate.StatusSlug(page.Slug) {
			add("%s.slug must use lowercase letters, digits and dashes, up to 63 characters", path)
		}
		if seen[page.Slug] {
			add("%s.slug %q is duplicated", path, page.Slug)
		}
		seen[page.Slug] = true
		if strings.TrimSpace(page.Title) == "" || utf8.RuneCountInString(page.Title) > 160 {
			add("%s.title must be 1-160 characters", path)
		}
		if len(page.Groups) == 0 || len(page.Groups) > 20 {
			add("%s.groups must contain 1-20 groups", path)
		}
		for j, group := range page.Groups {
			if strings.TrimSpace(group.Name) == "" || len(group.Monitors) == 0 || len(group.Monitors) > 100 {
				add("%s.groups[%d] needs a name and 1-100 monitor names", path, j)
			}
		}
	}
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func jsonObject(v map[string]any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if validate.JSONObject(raw) == nil {
		return nil, fmt.Errorf("config must be an object")
	}
	return raw, nil
}

func jsonEqual(a, b json.RawMessage) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(av, bv)
}

func dashboardInputFromSpec(spec DashboardSpec) (store.DashboardInput, error) {
	panels := make([]store.PanelInput, 0, len(spec.Panels))
	for i := range spec.Panels {
		p := spec.Panels[i]
		if p.W == 0 {
			p.W = 4
		}
		if p.H == 0 {
			p.H = 4
		}
		options := []byte(`{}`)
		if p.Options != nil {
			raw, err := json.Marshal(*p.Options)
			if err != nil {
				return store.DashboardInput{}, fmt.Errorf("panel %q options: %w", p.Title, err)
			}
			options = raw
		}
		panels = append(panels, store.PanelInput{
			Title: p.Title, Kind: p.Kind, Query: p.Query, Unit: p.Unit,
			Description: p.Description, X: p.X, Y: p.Y, W: p.W, H: p.H,
			Options: json.RawMessage(options),
		})
	}
	in := store.DashboardInput{
		Name: spec.Name, Description: spec.Description, Tags: spec.Tags,
		Variables: spec.Variables, Panels: panels,
	}
	normalized, err := store.ValidateDashboardInput(in)
	if err != nil {
		return store.DashboardInput{}, err
	}
	seen := map[string]bool{}
	for _, p := range normalized.Panels {
		if seen[p.Title] {
			return store.DashboardInput{}, fmt.Errorf("panel title %q is duplicated", p.Title)
		}
		seen[p.Title] = true
	}
	return normalized, nil
}

func validateDashboards(dashboards []DashboardSpec, add func(string, ...any)) {
	seen := map[string]bool{}
	for i := range dashboards {
		spec := dashboards[i]
		path := fmt.Sprintf("dashboards[%d]", i)
		spec.Name = strings.TrimSpace(spec.Name)
		if seen[spec.Name] {
			add("%s.name %q is duplicated", path, spec.Name)
		}
		seen[spec.Name] = true
		if _, err := dashboardInputFromSpec(spec); err != nil {
			add("%s: check the name, variables, unique panel titles, grid bounds and PromQL queries", path)
			continue
		}
		titles := map[string]bool{}
		for j := range spec.Panels {
			title := strings.TrimSpace(spec.Panels[j].Title)
			if titles[title] {
				add("%s.panels[%d].title %q is duplicated", path, j, title)
			}
			titles[title] = true
		}
	}
}
