package work

import (
	"testing"

	"github.com/Dvorinka/crowsnest/internal/check"
)

func TestRegionalQuorum(t *testing.T) {
	regions := []string{"east", "west", "central"}
	for _, tc := range []struct {
		name, east, west, central, want string
	}{
		{"one failure", "down", "", "", ""},
		{"one failure and one success", "down", "up", "", ""},
		{"two failures", "down", "down", "", "down"},
		{"enough successes despite a failure", "up", "up", "down", "degraded"},
		{"missing region cannot overturn recovery", "up", "up", "", "up"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			votes := map[string]check.Outcome{
				"east": {Status: tc.east}, "west": {Status: tc.west}, "central": {Status: tc.central},
				"other": {Status: "down"},
			}
			got, _, _ := regionalStatus(regions, 2, 2, votes)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
