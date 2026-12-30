package health

import (
	"testing"
	"time"
)

func TestSummarizeCombinations(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time {
		t := now.Add(-d)
		return &t
	}
	until := func(days int) *time.Time {
		t := now.Add(time.Duration(days) * 24 * time.Hour)
		return &t
	}
	enabled := map[string]bool{"uptime": true, "domains": true, "hosts": true}
	onlyUptime := map[string]bool{"uptime": true, "domains": false, "hosts": false}
	onlyDomains := map[string]bool{"uptime": false, "domains": true, "hosts": false}
	allDisabled := map[string]bool{"uptime": false, "domains": false, "hosts": false}

	type want struct {
		state     string
		counts    Counts
		needs     []string // reasons, in ranked order
		soon      []string
		stale     []string
		unwatched []string
		calm      []string
	}
	reasons := func(items []Item) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.Reason)
		}
		return out
	}
	equalStrings := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	cases := []struct {
		name string
		in   Input
		want want
	}{
		{
			name: "nothing configured is unwatched not calm",
			in:   Input{ProjectID: "p", Modules: enabled},
			want: want{state: StateUnwatched},
		},
		{
			name: "disabled modules ignore stored entities",
			in: Input{
				ProjectID: "p", Modules: allDisabled,
				Monitors:  []Monitor{{ID: "m1", Name: "down", Status: "down"}},
				Domains:   []Domain{{Name: "a.example", Verified: true, Expiry: until(60)}},
				Incidents: []Incident{{ID: "i1", MonitorID: "m1", Title: "down", State: "open", StartedAt: now}},
				Hosts:     []Host{{ID: "h1", Name: "host", Status: "down"}},
			},
			want: want{state: StateUnwatched},
		},
		{
			name: "up check with recent result is calm",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "up", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"check_up"}},
		},
		{
			name: "up check never run is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "up", IntervalSeconds: 60},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"check_waiting"}},
		},
		{
			name: "paused check is never fine even with an old up result",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "up", Paused: true, LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"check_paused"}},
		},
		{
			name: "unknown check status is not healthy",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "weird", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"check_unknown"}},
		},
		{
			name: "down check needs a person",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "down", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Watched: 1, Total: 1}, needs: []string{"check_down"}},
		},
		{
			name: "degraded recent check is soon",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "degraded", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateSoon, counts: Counts{Soon: 1, Watched: 1, Total: 1}, soon: []string{"check_degraded"}},
		},
		{
			name: "up check older than three cadences is stale",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "up", LastCheckAt: ago(4 * time.Minute), IntervalSeconds: 60},
			}},
			want: want{state: StateStale, counts: Counts{Stale: 1, Watched: 1, Total: 1}, stale: []string{"check_stale"}},
		},
		{
			name: "down check stays needs when stale",
			in: Input{ProjectID: "p", Modules: enabled, Monitors: []Monitor{
				{ID: "m1", Name: "site", Status: "down", LastCheckAt: ago(time.Hour), IntervalSeconds: 60},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Watched: 1, Total: 1}, needs: []string{"check_down"}},
		},
		{
			name: "open incident replaces its monitor item and names it",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors:  []Monitor{{ID: "m1", Name: "site", Status: "down", LastCheckAt: ago(time.Minute), IntervalSeconds: 60}},
				Incidents: []Incident{{ID: "i1", MonitorID: "m1", MonitorName: "site", Title: "site is down", State: "open", StartedAt: now.Add(-time.Hour)}},
			},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Watched: 1, Total: 1}, needs: []string{"incident_open"}},
		},
		{
			name: "resolved incident is ignored",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors:  []Monitor{{ID: "m1", Name: "site", Status: "up", LastCheckAt: ago(time.Minute), IntervalSeconds: 60}},
				Incidents: []Incident{{ID: "i1", MonitorID: "m1", Title: "old", State: "resolved", StartedAt: now.Add(-2 * time.Hour)}},
			},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"check_up"}},
		},
		{
			name: "open incident without a monitor still needs",
			in: Input{ProjectID: "p", Modules: enabled, Incidents: []Incident{
				{ID: "i1", Title: "manual", State: "open", StartedAt: now},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Watched: 1, Total: 1}, needs: []string{"incident_open"}},
		},
		{
			name: "verified domain with both dates healthy is calm",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true, Expiry: until(60), CertExpiry: until(90)},
			}},
			want: want{state: StateCalm, counts: Counts{Calm: 2, Watched: 2, Total: 2}, calm: []string{"domain_up", "cert_up"}},
		},
		{
			name: "verified domain without any expiry date is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"domain_unknown"}},
		},
		{
			name: "unverified domain is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: false, Expiry: until(60)},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"domain_unverified"}},
		},
		{
			name: "archived domain is not counted",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "old.example", Archived: true, Verified: true, Expiry: until(-10)},
			}},
			want: want{state: StateUnwatched},
		},
		{
			name: "domain expiring inside 45 days is soon while cert stays calm",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true, Expiry: until(30), CertExpiry: until(90)},
			}},
			want: want{state: StateSoon, counts: Counts{Soon: 1, Calm: 1, Watched: 2, Total: 2}, soon: []string{"domain_soon"}, calm: []string{"cert_up"}},
		},
		{
			name: "domain expiring inside 14 days needs while cert stays calm",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true, Expiry: until(10), CertExpiry: until(90)},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Calm: 1, Watched: 2, Total: 2}, needs: []string{"domain_critical"}, calm: []string{"cert_up"}},
		},
		{
			name: "expired domain and certificate both need",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true, Expiry: until(-1), CertExpiry: until(-1)},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 2, Watched: 2, Total: 2}, needs: []string{"domain_expired", "cert_expired"}},
		},
		{
			name: "certificate inside 14 days needs while domain stays calm",
			in: Input{ProjectID: "p", Modules: enabled, Domains: []Domain{
				{Name: "a.example", Verified: true, Expiry: until(60), CertExpiry: until(10)},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Calm: 1, Watched: 2, Total: 2}, needs: []string{"cert_critical"}, calm: []string{"domain_up"}},
		},
		{
			name: "up host with recent report is calm",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "up", LastSeenAt: ago(time.Second)},
			}},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"host_up"}},
		},
		{
			name: "down host needs",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "down", LastSeenAt: ago(time.Hour)},
			}},
			want: want{state: StateNeeds, counts: Counts{Needs: 1, Watched: 1, Total: 1}, needs: []string{"host_down"}},
		},
		{
			name: "pending host is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "pending"},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"host_pending"}},
		},
		{
			name: "host marked up without a report is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "up"},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"host_never_seen"}},
		},
		{
			name: "host marked up with an old report is stale",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "up", LastSeenAt: ago(5 * time.Minute)},
			}},
			want: want{state: StateStale, counts: Counts{Stale: 1, Watched: 1, Total: 1}, stale: []string{"host_stale"}},
		},
		{
			name: "unknown host status is unwatched",
			in: Input{ProjectID: "p", Modules: enabled, Hosts: []Host{
				{ID: "h1", Name: "node", Status: "mystery", LastSeenAt: ago(time.Second)},
			}},
			want: want{state: StateUnwatched, counts: Counts{Unwatched: 1, Total: 1}, unwatched: []string{"host_unknown"}},
		},
		{
			name: "calm plus unwatched is unwatched not calm",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors: []Monitor{
					{ID: "m1", Name: "up", Status: "up", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
					{ID: "m2", Name: "paused", Status: "up", Paused: true, LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
				},
			},
			want: want{
				state:     StateUnwatched,
				counts:    Counts{Calm: 1, Unwatched: 1, Watched: 1, Total: 2},
				unwatched: []string{"check_paused"}, calm: []string{"check_up"},
			},
		},
		{
			name: "soon outranks stale and unwatched",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors: []Monitor{
					{ID: "m1", Name: "degraded", Status: "degraded", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
					{ID: "m2", Name: "stale", Status: "up", LastCheckAt: ago(10 * time.Minute), IntervalSeconds: 60},
					{ID: "m3", Name: "paused", Status: "up", Paused: true, LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
				},
			},
			want: want{
				state:  StateSoon,
				counts: Counts{Soon: 1, Stale: 1, Unwatched: 1, Watched: 2, Total: 3},
				soon:   []string{"check_degraded"}, stale: []string{"check_stale"}, unwatched: []string{"check_paused"},
			},
		},
		{
			name: "stale outranks unwatched",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors: []Monitor{
					{ID: "m1", Name: "stale", Status: "up", LastCheckAt: ago(10 * time.Minute), IntervalSeconds: 60},
					{ID: "m2", Name: "waiting", Status: "up", IntervalSeconds: 60},
				},
			},
			want: want{
				state:  StateStale,
				counts: Counts{Stale: 1, Unwatched: 1, Watched: 1, Total: 2},
				stale:  []string{"check_stale"}, unwatched: []string{"check_waiting"},
			},
		},
		{
			name: "needs items are ranked incident check host domain",
			in: Input{
				ProjectID: "p", Modules: enabled,
				Monitors: []Monitor{
					{ID: "m1", Name: "down", Status: "down", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
					{ID: "m2", Name: "incident-site", Status: "down", LastCheckAt: ago(time.Minute), IntervalSeconds: 60},
				},
				Incidents: []Incident{{ID: "i1", MonitorID: "m2", MonitorName: "incident-site", Title: "down", State: "open", StartedAt: now}},
				Hosts:     []Host{{ID: "h1", Name: "node", Status: "down"}},
				Domains:   []Domain{{Name: "a.example", Verified: true, Expiry: until(1)}},
			},
			want: want{
				state:  StateNeeds,
				counts: Counts{Needs: 4, Watched: 4, Total: 4},
				needs:  []string{"incident_open", "check_down", "host_down", "domain_critical"},
			},
		},
		{
			name: "disabled uptime keeps domains working",
			in: Input{
				ProjectID: "p", Modules: onlyDomains,
				Monitors: []Monitor{{ID: "m1", Name: "down", Status: "down"}},
				Domains:  []Domain{{Name: "a.example", Verified: true, Expiry: until(60)}},
			},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"domain_up"}},
		},
		{
			name: "disabled domains keep hosts working",
			in: Input{
				ProjectID: "p", Modules: map[string]bool{"uptime": false, "domains": false, "hosts": true},
				Domains: []Domain{{Name: "a.example", Verified: true, Expiry: until(-1)}},
				Hosts:   []Host{{ID: "h1", Name: "node", Status: "up", LastSeenAt: ago(time.Second)}},
			},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"host_up"}},
		},
		{
			name: "only uptime enabled ignores hosts and domains",
			in: Input{
				ProjectID: "p", Modules: onlyUptime,
				Monitors: []Monitor{{ID: "m1", Name: "site", Status: "up", LastCheckAt: ago(time.Minute), IntervalSeconds: 60}},
				Domains:  []Domain{{Name: "a.example", Verified: true, Expiry: until(-1)}},
				Hosts:    []Host{{ID: "h1", Name: "node", Status: "down"}},
			},
			want: want{state: StateCalm, counts: Counts{Calm: 1, Watched: 1, Total: 1}, calm: []string{"check_up"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Summarize(tc.in, now)
			if got.State != tc.want.state {
				t.Errorf("state = %q, want %q", got.State, tc.want.state)
			}
			if got.Counts != tc.want.counts {
				t.Errorf("counts = %+v, want %+v", got.Counts, tc.want.counts)
			}
			for _, bucket := range []struct {
				name string
				got  []Item
				want []string
			}{
				{"needs", got.Needs, tc.want.needs},
				{"soon", got.Soon, tc.want.soon},
				{"stale", got.Stale, tc.want.stale},
				{"unwatched", got.Unwatched, tc.want.unwatched},
				{"calm", got.Calm, tc.want.calm},
			} {
				want := bucket.want
				if want == nil {
					want = []string{}
				}
				if r := reasons(bucket.got); !equalStrings(r, want) {
					t.Errorf("%s reasons = %v, want %v", bucket.name, r, want)
				}
			}
		})
	}
}

// TestNeverCalmWithoutWatch guards the invariant behind D4: every calm item is
// genuinely watched and healthy, and no unwatched/paused/unknown item is ever
// placed in calm.
func TestNeverCalmWithoutWatch(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-time.Minute)
	old := now.Add(-time.Hour)
	expiry := now.Add(60 * 24 * time.Hour)
	soon := now.Add(10 * 24 * time.Hour)
	mods := map[string]bool{"uptime": true, "domains": true, "hosts": true}
	inputs := []Input{
		{ProjectID: "p", Modules: mods},
		{ProjectID: "p", Modules: mods, Monitors: []Monitor{{ID: "m", Status: "up", Paused: true, LastCheckAt: &recent, IntervalSeconds: 60}}},
		{ProjectID: "p", Modules: mods, Monitors: []Monitor{{ID: "m", Status: "up", IntervalSeconds: 60}}},
		{ProjectID: "p", Modules: mods, Monitors: []Monitor{{ID: "m", Status: "mystery", LastCheckAt: &recent, IntervalSeconds: 60}}},
		{ProjectID: "p", Modules: mods, Monitors: []Monitor{{ID: "m", Status: "up", LastCheckAt: &old, IntervalSeconds: 60}}},
		{ProjectID: "p", Modules: mods, Domains: []Domain{{Name: "a", Verified: false, Expiry: &expiry}}},
		{ProjectID: "p", Modules: mods, Domains: []Domain{{Name: "a", Verified: true}}},
		{ProjectID: "p", Modules: mods, Domains: []Domain{{Name: "a", Verified: true, Expiry: &soon, CertExpiry: &soon}}},
		{ProjectID: "p", Modules: mods, Hosts: []Host{{ID: "h", Status: "pending"}}},
		{ProjectID: "p", Modules: mods, Hosts: []Host{{ID: "h", Status: "up"}}},
		{ProjectID: "p", Modules: mods, Hosts: []Host{{ID: "h", Status: "up", LastSeenAt: &old}}},
		{ProjectID: "p", Modules: mods, Hosts: []Host{{ID: "h", Status: "mystery", LastSeenAt: &recent}}},
	}
	for i, in := range inputs {
		got := Summarize(in, now)
		if got.State == StateCalm {
			t.Errorf("case %d: state = calm, but no entity is watched and healthy", i)
		}
		if len(got.Calm) != 0 {
			t.Errorf("case %d: calm = %+v, want none", i, got.Calm)
		}
	}
}
