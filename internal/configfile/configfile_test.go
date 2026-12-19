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
	if dry.Created != 5 || dry.Updated != 1 {
		t.Fatalf("dry summary created/updated = %d/%d, want 5/1; lines %v", dry.Created, dry.Updated, dry.Lines)
	}
	if domains, _ := s.ListDomains(ctx, true); len(domains) != 0 {
		t.Fatalf("dry run wrote %d domains", len(domains))
	}

	first, err := Apply(ctx, s, f, false)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if first.Created != 5 || first.Updated != 1 {
		t.Fatalf("summary created/updated = %d/%d, want 5/1; lines %v", first.Created, first.Updated, first.Lines)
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

	second, err := Apply(ctx, s, f, false)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if second.Created != 0 || second.Updated != 0 || second.Unchanged != 6 {
		t.Fatalf("second summary = created %d updated %d unchanged %d, want 0/0/6; lines %v", second.Created, second.Updated, second.Unchanged, second.Lines)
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
