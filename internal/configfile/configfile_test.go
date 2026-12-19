package configfile

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

const exampleConfig = `version: 1
settings:
  orgName: Example Ops
  publicUrl: https://status.example.com/
  domainRecheckSeconds: 3600
  retentionDays: 30
  quietHours:
    enabled: false
domains:
  - name: HTTPS://Example.COM/path
    tags: [Prod, prod, external]
    domainThresholds: [30, 14]
monitors:
  - name: Homepage
    type: http
    target: https://example.com
    domainName: example.com
    intervalSeconds: 60
    retries: 1
  - name: Heartbeat
    type: push
    target: heartbeat
    intervalSeconds: 60
notificationChannels:
  - name: Ops
    kind: email
    target: ops@example.com
    events: [down]
notificationRules:
  - name: Homepage down
    event: down
    matchType: monitor
    matchValue: Homepage
    channel: Ops
statusPages:
  - slug: public
    title: Example status
    groups:
      - name: Core
        monitors: [Homepage]
`

func getenv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func parseExample(t *testing.T) *File {
	t.Helper()
	f, err := Parse([]byte(exampleConfig), getenv(nil))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

func TestParseNormalizesAndValidates(t *testing.T) {
	f := parseExample(t)
	if f.Domains[0].Name != "example.com" {
		t.Fatalf("domain name = %q, want example.com", f.Domains[0].Name)
	}
	if got := strings.Join(*f.Domains[0].Tags, ","); got != "prod,external" {
		t.Fatalf("tags = %q, want prod,external", got)
	}
	if f.Monitors[0].TimeoutSeconds != 10 || f.Monitors[0].MinRegions != 1 || f.Monitors[0].RequiredRegions != 1 {
		t.Fatalf("monitor defaults not applied: %+v", f.Monitors[0])
	}
	if len(f.NotificationChannels[0].Events) != 1 || f.NotificationChannels[0].Events[0] != "down" {
		t.Fatalf("events = %+v", f.NotificationChannels[0].Events)
	}
}

func TestParseCanonicalizesRegionalQuorum(t *testing.T) {
	raw := `version: 1
monitors:
  - name: Regional
    type: http
    target: https://example.com
    intervalSeconds: 60
    regions: [us-east, eu-west]
    minRegions: 1
    requiredRegions: 1
`
	f, err := Parse([]byte(raw), getenv(nil))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if f.Monitors[0].region != "eu-west,us-east" {
		t.Fatalf("region = %q, want eu-west,us-east", f.Monitors[0].region)
	}
	bad := strings.Replace(raw, "type: http", "type: push", 1)
	if _, err := Parse([]byte(bad), getenv(nil)); err == nil || !strings.Contains(err.Error(), "regions") {
		t.Fatalf("push regional validation error = %v", err)
	}
}

func TestParseRejectsInvalidNotificationRules(t *testing.T) {
	base := `version: 1
notificationRules:
  - name: bad
    event: down
    matchType: all
    matchValue: prod
    channel: Ops
`
	tagRule := strings.Replace(base, "matchType: all", "matchType: tag", 1)
	tagRule = strings.Replace(tagRule, "matchValue: prod", "matchValue: bad,tag", 1)
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{base, "matchValue"},
		{strings.Replace(base, "event: down", "event: test", 1), "event"},
		{tagRule, "matchValue"},
	} {
		if _, err := Parse([]byte(tc.raw), getenv(nil)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("error = %v, want %s", err, tc.want)
		}
	}
}

func TestParseExpandsEnvironmentReferences(t *testing.T) {
	raw := `version: 1
notificationChannels:
  - name: Hook
    kind: webhook
    target: "${HOOK_URL}"
    events: [down]
    config:
      provider: slack
`
	f, err := Parse([]byte(raw), getenv(map[string]string{"HOOK_URL": "https://hooks.example.com/token"}))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if f.NotificationChannels[0].Target != "https://hooks.example.com/token" {
		t.Fatalf("target = %q", f.NotificationChannels[0].Target)
	}
	if _, err := Parse([]byte(raw), getenv(nil)); err == nil || !strings.Contains(err.Error(), "HOOK_URL") {
		t.Fatalf("missing environment error = %v", err)
	}
}

func TestParseMatrixNotificationChannel(t *testing.T) {
	raw := `version: 1
notificationChannels:
  - name: Matrix Ops
    kind: matrix
    target: "${MATRIX_URL}"
    events: [down]
    config:
      roomId: "!ops:example.org"
      accessToken: "${MATRIX_TOKEN}"
`
	env := getenv(map[string]string{"MATRIX_URL": "https://matrix.example.org", "MATRIX_TOKEN": "matrix-token"})
	f, err := Parse([]byte(raw), env)
	if err != nil {
		t.Fatalf("Parse matrix channel: %v", err)
	}
	if f.NotificationChannels[0].Kind != "matrix" || f.NotificationChannels[0].Target != "https://matrix.example.org" {
		t.Fatalf("matrix channel = %+v", f.NotificationChannels[0])
	}
	bad := strings.Replace(raw, `accessToken: "${MATRIX_TOKEN}"`, "", 1)
	if _, err := Parse([]byte(bad), env); err == nil || !strings.Contains(err.Error(), "accessToken") {
		t.Fatalf("matrix validation error = %v", err)
	}
	withoutConfig := strings.Replace(raw, `    config:
      roomId: "!ops:example.org"
      accessToken: "${MATRIX_TOKEN}"
`, "", 1)
	if _, err := Parse([]byte(withoutConfig), env); err == nil || !strings.Contains(err.Error(), "accessToken") {
		t.Fatalf("matrix missing-config validation error = %v", err)
	}

	st := store.New(testdb.New(t))
	if _, err := Apply(context.Background(), st, f, false); err != nil {
		t.Fatalf("Apply matrix channel: %v", err)
	}
	channels, err := st.ListNotificationChannels(context.Background())
	if err != nil || len(channels) != 1 {
		t.Fatalf("channels = %+v, err = %v", channels, err)
	}
	var config map[string]string
	if err := json.Unmarshal(channels[0].Config, &config); err != nil {
		t.Fatal(err)
	}
	if channels[0].Kind != "matrix" || config["accessToken"] != "matrix-token" {
		t.Fatalf("applied matrix channel = %+v config %#v", channels[0], config)
	}
}

func TestParseRejectsUnknownFieldsAndInvalidReferences(t *testing.T) {
	bad := strings.Replace(exampleConfig, "retentionDays", "retentionDayz", 1)
	if _, err := Parse([]byte(bad), getenv(nil)); err == nil || !strings.Contains(err.Error(), "retentionDayz") {
		t.Fatalf("unknown field error = %v", err)
	}
	bad = strings.Replace(exampleConfig, "domainName: example.com", "domainName: missing.example", 1)
	f, err := Parse([]byte(bad), getenv(nil))
	if err != nil {
		t.Fatalf("Parse with unknown cross-reference: %v", err)
	}
	s := store.New(testdb.New(t))
	if _, err := Apply(context.Background(), s, f, true); err == nil || !strings.Contains(err.Error(), "unknown domain") {
		t.Fatalf("cross-reference error = %v", err)
	}
}

func TestApplyCreatesUpdatesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := store.New(testdb.New(t))
	f := parseExample(t)

	dry, err := Apply(ctx, s, f, true)
	if err != nil {
		t.Fatalf("dry apply: %v", err)
	}
	if dry.Created != 6 || dry.Updated != 1 {
		t.Fatalf("dry summary created/updated = %d/%d, want 6/1; lines %v", dry.Created, dry.Updated, dry.Lines)
	}
	if domains, _ := s.ListDomains(ctx, true); len(domains) != 0 {
		t.Fatalf("dry run wrote %d domains", len(domains))
	}

	first, err := Apply(ctx, s, f, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if first.Created != 6 || first.Updated != 1 {
		t.Fatalf("summary created/updated = %d/%d, want 6/1; lines %v", first.Created, first.Updated, first.Lines)
	}

	monitors, err := s.ListMonitors(ctx)
	if err != nil || len(monitors) != 2 {
		t.Fatalf("monitors = %d, %v", len(monitors), err)
	}
	tokens := map[string]string{}
	for _, m := range monitors {
		if m.Type == "push" {
			tokens[m.Name] = pushToken(m.Config)
		}
	}
	if tokens["Heartbeat"] == "" {
		t.Fatalf("push token was not generated: %s", monitors[1].Config)
	}
	rules, err := s.ListNotificationRules(ctx)
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	homepageID := ""
	for _, m := range monitors {
		if m.Name == "Homepage" {
			homepageID = m.ID
		}
	}
	if rules[0].MatchType != "monitor" || rules[0].MatchValue != homepageID || !strings.HasPrefix(rules[0].ChannelID, "chn_") {
		t.Fatalf("rule did not resolve names to ids: %+v", rules[0])
	}

	second, err := Apply(ctx, s, f, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if second.Created != 0 || second.Updated != 0 || second.Unchanged != 7 {
		t.Fatalf("second summary = created %d updated %d unchanged %d, want 0/0/7; lines %v", second.Created, second.Updated, second.Unchanged, second.Lines)
	}
	monitors, _ = s.ListMonitors(ctx)
	for _, m := range monitors {
		if m.Type == "push" && pushToken(m.Config) != tokens["Heartbeat"] {
			t.Fatalf("push token changed from %q to %q", tokens["Heartbeat"], pushToken(m.Config))
		}
	}

	settings, err := s.Settings(ctx)
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if settings.OrgName != "Example Ops" || settings.PublicURL != "https://status.example.com" || settings.DomainRecheckSeconds != 3600 {
		t.Fatalf("settings = %+v", settings)
	}
	d, err := s.DomainByName(ctx, "example.com")
	if err != nil {
		t.Fatalf("domain: %v", err)
	}
	if strings.Join(d.Tags, ",") != "prod,external" || len(d.DomainThresholds) != 2 {
		t.Fatalf("domain = %+v", d)
	}
	page, err := s.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatalf("status page: %v", err)
	}
	var groups []struct {
		MonitorIDs []string `json:"monitorIds"`
	}
	if err := json.Unmarshal(page.Groups, &groups); err != nil || len(groups) != 1 || len(groups[0].MonitorIDs) != 1 {
		t.Fatalf("groups = %s, %v", page.Groups, err)
	}
	if !strings.HasPrefix(groups[0].MonitorIDs[0], "mon_") {
		t.Fatalf("status group did not store a monitor id: %+v", groups[0])
	}
}

func TestApplyUpdatesExistingObjects(t *testing.T) {
	ctx := context.Background()
	s := store.New(testdb.New(t))
	f := parseExample(t)
	if _, err := Apply(ctx, s, f, false); err != nil {
		t.Fatalf("apply: %v", err)
	}
	updatedRaw := strings.Replace(exampleConfig, "intervalSeconds: 60", "intervalSeconds: 120", 1)
	updatedRaw = strings.Replace(updatedRaw, "type: http\n    target: https://example.com", "type: tcp\n    target: example.com:443", 1)
	updatedRaw = strings.Replace(updatedRaw, "tags: [Prod, prod, external]", "tags: [prod, core]", 1)
	updatedRaw = strings.Replace(updatedRaw, "events: [down]", "events: [down, expiry]", 1)
	updated, err := Parse([]byte(updatedRaw), getenv(nil))
	if err != nil {
		t.Fatalf("Parse update: %v", err)
	}
	summary, err := Apply(ctx, s, updated, false)
	if err != nil {
		t.Fatalf("apply update: %v", err)
	}
	if summary.Updated != 3 {
		t.Fatalf("updated = %d, want 3; lines %v", summary.Updated, summary.Lines)
	}
	monitors, _ := s.ListMonitors(ctx)
	for _, m := range monitors {
		if m.Name == "Homepage" && (m.IntervalSeconds != 120 || m.Type != "tcp" || m.Target != "example.com:443") {
			t.Fatalf("Homepage monitor = %+v", m)
		}
	}
	d, err := s.DomainByName(ctx, "example.com")
	if err != nil {
		t.Fatalf("domain: %v", err)
	}
	if strings.Join(d.Tags, ",") != "prod,core" {
		t.Fatalf("domain tags = %v", d.Tags)
	}
}
