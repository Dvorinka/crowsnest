package oncall

import (
	"strings"
	"testing"
)

func FuzzImportScheduleJSON(f *testing.F) {
	seeds := []struct {
		provider string
		raw      []byte
	}{
		{"auto", []byte(`{"schedule":{"name":"PD Platform","time_zone":"Europe/Prague","description":"d","schedule_layers":[{"name":"Primary","start":"2026-06-01T00:00:00Z","rotation_turn_length_seconds":604800,"users":[{"summary":"Alice","email":"alice@example.test"}]},{"rotation_turn_length_seconds":86400,"users":[{"user":{"name":"Bob","email":"bob@example.test"}}]}]}}`)},
		{"auto", []byte(`{"name":"PD Flat","time_zone":"Not/A_Zone","schedule_layers":[{"users":[{"email":"only@example.test"}]}]}`)},
		{"pagerduty", []byte(`{"name":"PD Custom","time_zone":"UTC","schedule_layers":[{"rotation_turn_length_seconds":172800,"users":[{"name":"Carol","email":"carol@example.test"}]}]}`)},
		{"auto", []byte(`{"data":{"name":"OG Ops","timezone":"America/New_York","rotations":[{"name":"Night Shift","startDate":"2026-06-01T00:00:00Z","type":"hourly","length":12,"participants":[{"name":"Eve Ops","username":"eve@example.test"},{"username":"frank@example.test"}]}]}}`)},
		{"opsgenie", []byte(`{"name":"OG Flat","timezone":"Asia/Tokyo","rotations":[{"type":"weekly","participants":[{"id":"usr_1"}]},{"type":"custom","length":6,"participants":[{"name":"Zoe"}]}]}`)},
		{"auto", []byte(`{"name":"Unicode ✓","time_zone":"Europe/Prague","schedule_layers":[{"name":"ü✓","rotation_turn_length_seconds":3600,"users":[{"summary":"ü✓","email":"u@example.test"}]}]}`)},
		{"auto", []byte(`{"name":"` + strings.Repeat("n", 300) + `","schedule_layers":[{"users":[{"name":"x"}]}]}`)},
		{"auto", []byte(`{"foo":"bar"}`)},
		{"auto", []byte(`{"schedule":null,"schedule_layers":[]}`)},
		{"pagerduty", []byte(`{"name":"Empty","schedule_layers":[]}`)},
		{"opsgenie", []byte(`{"name":"Empty","rotations":[{"participants":[]}]}`)},
		{"pagerduty", []byte(`{"name":"Bad Time","schedule_layers":[{"users":[{"name":"x"}],"rotation_turn_length_seconds":-5}]}`)},
		{"victorops", []byte(`{"name":"x"}`)},
		{"", []byte(`not json`)},
		{"auto", []byte("")},
		{"auto", []byte{0x00, 0xff}},
		{"auto", []byte("null")},
	}
	for _, s := range seeds {
		f.Add(s.provider, s.raw)
	}

	f.Fuzz(func(t *testing.T, provider string, raw []byte) {
		if len(raw) > 1<<17 || len(provider) > 64 {
			return
		}
		_, _, _ = ImportScheduleJSON(provider, raw)
	})
}
