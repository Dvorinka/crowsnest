package configfile

import (
	"strings"
	"testing"
)

func FuzzParse(f *testing.F) {
	seeds := [][]byte{
		[]byte(`version: 1
settings:
  orgName: Example Ops
  publicUrl: https://status.example.com/
  retentionDays: 30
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
`),
		[]byte(`version: 1
monitors:
  - name: Regional
    type: http
    target: https://example.com
    intervalSeconds: 60
    regions: [us-east, eu-west]
    minRegions: 1
    requiredRegions: 1
`),
		[]byte("version: 1\nnotificationChannels:\n  - name: Hook\n    kind: webhook\n    target: ${HOOK_URL}\n    events: [down]\n"),
		[]byte("version: 1\nmonitors:\n  - name: Unicode ✓\n    type: http\n    target: https://example.test/ünï\n    intervalSeconds: 60\n"),
		[]byte("version: 1\nunknownField: true\n"),
		[]byte("version: 2\n"),
		[]byte("version: 1\n---\nversion: 1\n"),
		[]byte("version: 1\nsettings:\n  retentionDays: -5\n"),
		[]byte("version: 1\nmonitors:\n  - name: bad\n    type: push\n    target: x\n    intervalSeconds: 60\n    regions: [us-east]\n"),
		[]byte("version: 1\nmonitors: ["),
		[]byte(""),
		[]byte("null"),
		[]byte("{}"),
		[]byte("version: 1\n\x00: bad"),
		[]byte{0x00, 0xff, 0xfe},
		[]byte("version: 1\n# " + strings.Repeat("x", 4096) + "\n"),
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	getenv := func(string) string { return "https://hooks.example.test/fuzz" }
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		_, _ = Parse(data, getenv)
	})
}
