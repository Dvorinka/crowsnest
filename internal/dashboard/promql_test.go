package dashboard

import (
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestSubstituteEscapesPromQLPositions(t *testing.T) {
	cases := []struct {
		query string
		vars  map[string]string
		want  string
	}{
		{`up{instance="$instance"}`, map[string]string{"instance": `web-1"}`}, `up{instance="web-1\"}"}`},
		{`up{job=~"$job"}`, map[string]string{"job": `api|worker.*[a-z]`}, `up{job=~"api|worker.*[a-z]"}`},
		{`up{path="${path}"}`, map[string]string{"path": `a\b"c`}, `up{path="a\\b\"c"}`},
		{`rate(requests_total{env='$env'}[5m])`, map[string]string{"env": `prod'}`}, `rate(requests_total{env='prod\'}'}[5m])`},
		{`node_cpu_seconds_total{instance="$inst"}`, map[string]string{"inst": "host"}, `node_cpu_seconds_total{instance="host"}`},
		{`rate(node_cpu_seconds_total{mode="$mode"}[$__interval])`, map[string]string{"mode": "idle", "__interval": "5m"}, `rate(node_cpu_seconds_total{mode="idle"}[5m])`},
		{`$metric{job="$job"}`, map[string]string{"metric": "up", "job": "api"}, `up{job="api"}`},
		{`up{job=~"^foo$"}`, map[string]string{"job": "api"}, `up{job=~"^foo$"}`},
		{`up{job="$missing"}`, map[string]string{"job": "api"}, `up{job="$missing"}`},
		{`up{instance="a$01"}`, map[string]string{"job": "api"}, `up{instance="a$01"}`},
	}
	for _, tc := range cases {
		got, err := Substitute(tc.query, tc.vars)
		if err != nil || got != tc.want {
			t.Errorf("Substitute(%q) = %q (%v), want %q", tc.query, got, err, tc.want)
		}
	}
}

func TestSubstituteRejectsStructuralInjectionAndBadVariables(t *testing.T) {
	for _, tc := range []struct {
		query string
		vars  map[string]string
	}{
		{`up{job="$job"}`, map[string]string{"job": "a\nb"}},
		{"up{job=`$job`}", map[string]string{"job": "a`b"}},
		{`$selector`, map[string]string{"selector": `up} or vector(1) #`}},
		{`up[${window}]`, map[string]string{"window": `5m) or vector(1`}},
		{`up{job="$unterminated}`, map[string]string{"job": "x"}},
	} {
		if got, err := Substitute(tc.query, tc.vars); err == nil {
			t.Errorf("Substitute(%q, %v) accepted as %q", tc.query, tc.vars, got)
		}
	}
	// Regex metacharacters stay inside a quoted matcher and cannot break out.
	got, err := Substitute(`up{job=~"$job"}`, map[string]string{"job": `a" or on() vector(1)#`})
	if err != nil {
		t.Fatal(err)
	}
	if got != `up{job=~"a\" or on() vector(1)#"}` {
		t.Fatalf("regex substitution = %q", got)
	}
	// A long value is refused.
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := Substitute(`up{job="$job"}`, map[string]string{"job": string(long)}); err == nil {
		t.Fatal("oversized variable accepted")
	}
}

func TestParseLabelValuesAndShareVariables(t *testing.T) {
	q, ok := ParseLabelValues("label_values(node_cpu_seconds_total, instance)")
	if !ok || q.Match != "node_cpu_seconds_total" || q.Label != "instance" {
		t.Fatalf("label_values(metric,label) = %+v ok=%v", q, ok)
	}
	q, ok = ParseLabelValues("label_values(instance)")
	if !ok || q.Match != "" || q.Label != "instance" {
		t.Fatalf("label_values(label) = %+v ok=%v", q, ok)
	}
	if _, ok := ParseLabelValues("rate(foo[5m])"); ok {
		t.Fatal("non label_values query parsed")
	}
	defs := []store.DashboardVariable{
		{Name: "instance", Type: "query", Default: "web-1"},
		{Name: "env", Type: "custom", Options: []string{"prod", "staging"}, Default: "prod"},
		{Name: "step", Type: "interval", Options: []string{"1m", "5m"}, Default: "5m"},
		{Name: "cluster", Type: "constant", Default: "pve"},
	}
	vars, err := ResolveShareVariables(defs, map[string]string{"instance": "web-2", "env": "staging"})
	if err != nil || vars["instance"] != "web-2" || vars["env"] != "staging" || vars["step"] != "5m" || vars["cluster"] != "pve" {
		t.Fatalf("resolved variables = %v (%v)", vars, err)
	}
	if _, err := ResolveShareVariables(defs, map[string]string{"unknown": "x"}); err == nil {
		t.Fatal("unknown variable override accepted")
	}
	if secs, ok := RangeSeconds("6h"); !ok || secs != 6*3600 {
		t.Fatalf("RangeSeconds(6h) = %d %v", secs, ok)
	}
	if _, ok := RangeSeconds("2y"); ok {
		t.Fatal("unsupported range accepted")
	}
	if step := StepSeconds(3600, 300); step != 12 {
		t.Fatalf("StepSeconds = %d", step)
	}
}
