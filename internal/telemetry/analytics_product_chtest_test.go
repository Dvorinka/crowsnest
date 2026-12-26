//go:build chtest

package telemetry

import (
	"context"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openProductCH(t *testing.T) *Service {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || svc == nil || !svc.Available(ctx) {
		if svc != nil {
			t.Fatalf("clickhouse unavailable: %v err=%v", svc.Err(), err)
		}
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return svc
}

func productTestProject(prefix string) string {
	return prefix + "_" + strconv.FormatInt(time.Now().UnixNano(), 10)
}

func TestProductAnalyticsMigrationFreshRepeat(t *testing.T) {
	svc := openProductCH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if MigrationCount() < 3 {
		t.Fatalf("MigrationCount = %d, want at least 3", MigrationCount())
	}
	for _, table := range []string{"product_events", "persons", "person_distinct_ids", "session_replay_events", "schema_migrations"} {
		if err := svc.Writer().Exec(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
			t.Fatalf("drop %s: %v", table, err)
		}
	}
	applied, err := svc.Migrate(ctx)
	if err != nil {
		t.Fatalf("fresh migrate: %v", err)
	}
	if applied != MigrationCount() {
		t.Fatalf("fresh applied = %d, want %d", applied, MigrationCount())
	}
	repeat, err := svc.Migrate(ctx)
	if err != nil || repeat != 0 {
		t.Fatalf("repeat migrate = %d, %v (want 0, nil)", repeat, err)
	}
	versions, err := svc.AppliedMigrations(ctx)
	if err != nil || len(versions) != MigrationCount() {
		t.Fatalf("applied versions = %v, %v", versions, err)
	}
	found := false
	for _, v := range versions {
		if v == "2026122503_product_analytics" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing migration version, got %v", versions)
	}
	var tableCount uint64
	if err := svc.Writer().QueryRow(ctx, `SELECT count() FROM system.tables
		WHERE database = currentDatabase()
		  AND name IN ('product_events', 'persons', 'person_distinct_ids', 'session_replay_events')`).Scan(&tableCount); err != nil {
		t.Fatalf("table count: %v", err)
	}
	if tableCount != 4 {
		t.Fatalf("product analytics tables = %d, want 4", tableCount)
	}
}

func TestProductAnalyticsWritesAndReads(t *testing.T) {
	svc := openProductCH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	project := productTestProject("proj_prod")
	day0 := time.Now().UTC().Add(-72 * time.Hour).Truncate(24 * time.Hour)
	day1 := day0.Add(24 * time.Hour)
	day2 := day0.Add(48 * time.Hour)

	events := []ProductEvent{
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$pageview",
			Timestamp: day0.Add(10 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/home", "$current_url": "https://example.com/home",
				"$referrer": "google.com", "$geoip_country_code": "US",
				"$device": "Desktop", "$browser": "Chrome", "$session_id": "s1",
			},
			SetOnceProperties: map[string]string{"initial_plan": "free"},
			SetProperties:     map[string]string{"plan": "pro"},
			Source:            "web",
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$pageview",
			Timestamp: day0.Add(10*time.Hour + 30*time.Second),
			Properties: map[string]string{
				"$pathname": "/pricing", "$current_url": "https://example.com/pricing",
				"$geoip_country_code": "US", "$device": "Desktop", "$browser": "Chrome", "$session_id": "s1",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "signup",
			Timestamp:     day0.Add(10*time.Hour + 60*time.Second),
			Properties:    map[string]string{"$session_id": "s1"},
			SetProperties: map[string]string{"plan": "team"},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$web_vitals",
			Timestamp:  day0.Add(10*time.Hour + 2*time.Minute),
			Properties: map[string]string{"$session_id": "s1", "metric": "LCP", "value": "2000"},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$web_vitals",
			Timestamp: day0.Add(10*time.Hour + 3*time.Minute),
			Properties: map[string]string{
				"$session_id": "s1", "$web_vitals_lcp": "1000", "$web_vitals_cls": "0.2",
				"$web_vitals_inp": "100", "$web_vitals_ttfb": "300",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$pageview",
			Timestamp: day1.Add(11 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/home", "$current_url": "https://example.com/home",
				"$geoip_country_code": "US", "$device": "Desktop", "$browser": "Chrome", "$session_id": "s2",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$pageview",
			Timestamp: day2.Add(9 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/pricing", "$current_url": "https://example.com/pricing",
				"$geoip_country_code": "US", "$device": "Desktop", "$browser": "Chrome", "$session_id": "s3",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u1", Event: "$exception",
			Timestamp:  day2.Add(9*time.Hour + 5*time.Second),
			Properties: map[string]string{"$session_id": "s3", "message": "boom"},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u2", Event: "$pageview",
			Timestamp: day0.Add(12 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/pricing", "$current_url": "https://example.com/pricing",
				"$referring_domain": "news.ycombinator.com", "$geoip_country_code": "DE",
				"$device": "Mobile", "$browser": "Safari", "$session_id": "s4",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u2", Event: "$pageview",
			Timestamp: day0.Add(12*time.Hour + 30*time.Second),
			Properties: map[string]string{
				"$pathname": "/pricing", "$current_url": "https://example.com/pricing",
				"$geoip_country_code": "DE", "$device": "Mobile", "$browser": "Safari", "$session_id": "s4",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u2", Event: "$pageview",
			Timestamp: day2.Add(8 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/home", "$current_url": "https://example.com/home",
				"$geoip_country_code": "DE", "$device": "Mobile", "$browser": "Safari", "$session_id": "s5",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u4", Event: "$pageview",
			Timestamp: day1.Add(15 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/docs", "$current_url": "https://example.com/docs",
				"$geoip_country_code": "FR", "$device": "Desktop", "$browser": "Firefox", "$session_id": "s6",
			},
		},
		{
			ProjectID: project, WorkspaceID: "ws", DistinctID: "u4", Event: "$pageview",
			Timestamp: day2.Add(10 * time.Hour),
			Properties: map[string]string{
				"$pathname": "/docs", "$current_url": "https://example.com/docs",
				"$geoip_country_code": "FR", "$device": "Desktop", "$browser": "Firefox", "$session_id": "s6",
			},
		},
	}
	if err := svc.InsertProductEvents(ctx, events); err != nil {
		t.Fatalf("insert events: %v", err)
	}
	// Replaying the identical batch must be deduplicated by insert token.
	if err := svc.InsertProductEvents(ctx, events); err != nil {
		t.Fatalf("replay events: %v", err)
	}

	overview, err := svc.AnalyticsOverview(ctx, ProductAnalyticsFilter{
		ProjectID: project, Start: day0, End: day0.Add(72 * time.Hour),
	})
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.Visitors != 3 || overview.Pageviews != 9 || overview.Sessions != 6 {
		t.Fatalf("overview totals = %+v, want visitors=3 pageviews=9 sessions=6", overview)
	}
	if overview.Range != "7d" {
		t.Fatalf("overview range = %q, want 7d", overview.Range)
	}
	if math.Abs(overview.BounceRate-50) > 0.01 {
		t.Fatalf("bounceRate = %v, want 50", overview.BounceRate)
	}
	if overview.AvgSessionSeconds <= 0 || overview.AvgSessionSeconds > 14400 {
		t.Fatalf("avgSessionSeconds = %v, want bounded >0", overview.AvgSessionSeconds)
	}
	if len(overview.TopPages) != 3 || overview.TopPages[0].Label != "/pricing" || overview.TopPages[0].Value != 4 ||
		overview.TopPages[1].Label != "/home" || overview.TopPages[1].Value != 3 ||
		overview.TopPages[2].Label != "/docs" || overview.TopPages[2].Value != 2 {
		t.Fatalf("topPages = %+v", overview.TopPages)
	}
	if len(overview.TopReferrers) != 2 {
		t.Fatalf("topReferrers = %+v", overview.TopReferrers)
	}
	if len(overview.Countries) != 3 || overview.Countries[0].Label != "US" || overview.Countries[0].Value != 4 {
		t.Fatalf("countries = %+v", overview.Countries)
	}
	if len(overview.Devices) != 2 || overview.Devices[0].Label != "Desktop" || overview.Devices[0].Value != 6 {
		t.Fatalf("devices = %+v", overview.Devices)
	}
	if overview.Vitals.Samples != 2 || math.Abs(overview.Vitals.LCPMs-1500) > 0.01 ||
		math.Abs(overview.Vitals.CLS-0.2) > 0.001 || overview.Vitals.INPMs != 100 || overview.Vitals.TTFBMs != 300 {
		t.Fatalf("vitals = %+v", overview.Vitals)
	}

	trends, err := svc.AnalyticsTrends(ctx, ProductAnalyticsFilter{
		ProjectID: project, Event: "$pageview", Start: day0, End: day0.Add(72 * time.Hour),
	})
	if err != nil {
		t.Fatalf("trends: %v", err)
	}
	if trends.Event != "$pageview" || trends.Range != "7d" || trends.Interval != "day" || len(trends.Series) != 1 || trends.Series[0].Label != "(all)" {
		t.Fatalf("trends meta = %+v", trends)
	}
	var trendTotal float64
	for _, p := range trends.Series[0].Points {
		trendTotal += p.Value
	}
	if trendTotal != 9 {
		t.Fatalf("trend total = %v, want 9", trendTotal)
	}
	broken, err := svc.AnalyticsTrends(ctx, ProductAnalyticsFilter{
		ProjectID: project, Event: "$pageview", Breakdown: "$pathname", Start: day0, End: day0.Add(72 * time.Hour),
	})
	if err != nil {
		t.Fatalf("trends breakdown: %v", err)
	}
	if len(broken.Series) != 3 || broken.Series[0].Label != "/pricing" {
		t.Fatalf("trends breakdown series = %+v", broken.Series)
	}
	hourly, err := svc.AnalyticsTrends(ctx, ProductAnalyticsFilter{
		ProjectID: project, Event: "$pageview", Start: day0, End: day0.Add(12 * time.Hour),
	})
	if err != nil {
		t.Fatalf("trends hourly: %v", err)
	}
	if hourly.Range != "24h" || hourly.Interval != "hour" {
		t.Fatalf("hourly meta = %+v", hourly)
	}
	var hourlyTotal float64
	for _, p := range hourly.Series[0].Points {
		hourlyTotal += p.Value
	}
	if hourlyTotal != 3 {
		t.Fatalf("hourly total = %v, want 3", hourlyTotal)
	}

	funnels, err := svc.AnalyticsFunnels(ctx, project, []string{"$pageview", "signup"}, day0, day0.Add(72*time.Hour))
	if err != nil {
		t.Fatalf("funnels: %v", err)
	}
	if len(funnels.Steps) != 2 || funnels.Steps[0].Count != 3 || math.Abs(funnels.Steps[0].ConversionRate-100) > 0.01 ||
		funnels.Steps[1].Count != 1 || math.Abs(funnels.Steps[1].ConversionRate-100.0/3.0) > 0.01 {
		t.Fatalf("funnels = %+v", funnels.Steps)
	}
	emptyFunnel, err := svc.AnalyticsFunnels(ctx, project, nil, day0, day0.Add(72*time.Hour))
	if err != nil || emptyFunnel.Steps == nil || len(emptyFunnel.Steps) != 0 {
		t.Fatalf("empty funnel = %+v err=%v", emptyFunnel, err)
	}

	retention, err := svc.AnalyticsRetention(ctx, project, "$pageview", "$pageview", day0, day0.Add(72*time.Hour))
	if err != nil {
		t.Fatalf("retention: %v", err)
	}
	if retention.Periods != 8 || len(retention.Cohorts) != 2 {
		t.Fatalf("retention shape = periods %d cohorts %+v", retention.Periods, retention.Cohorts)
	}
	c0 := retention.Cohorts[0]
	if !c0.Date.Equal(day0) || c0.Size != 2 || len(c0.Values) != 8 || c0.Values[0] != 2 || c0.Values[1] != 1 || c0.Values[2] != 2 {
		t.Fatalf("cohort0 = %+v", c0)
	}
	c1 := retention.Cohorts[1]
	if !c1.Date.Equal(day1) || c1.Size != 1 || c1.Values[0] != 1 || c1.Values[1] != 1 || c1.Values[2] != 0 {
		t.Fatalf("cohort1 = %+v", c1)
	}

	persons, err := svc.AnalyticsPersons(ctx, project, "", 50)
	if err != nil {
		t.Fatalf("persons: %v", err)
	}
	if len(persons) != 3 {
		t.Fatalf("persons len = %d, want 3: %+v", len(persons), persons)
	}
	uid := PersonID(project, "u1")
	var u1 *AnalyticsPerson
	for i := range persons {
		if persons[i].ID == uid {
			u1 = &persons[i]
		}
	}
	if u1 == nil {
		t.Fatalf("u1 not in persons: %+v", persons)
	}
	if u1.EventCount != 8 || u1.ErrorCount != 1 || u1.LastEvent != "$exception" {
		t.Fatalf("u1 counts = %+v", *u1)
	}
	if u1.Properties["initial_plan"] != "free" || u1.Properties["plan"] != "team" {
		t.Fatalf("u1 properties = %+v", u1.Properties)
	}
	if len(u1.DistinctIDs) != 1 || u1.DistinctIDs[0] != "u1" {
		t.Fatalf("u1 distincts = %+v", u1.DistinctIDs)
	}
	if d := u1.FirstSeenAt.Sub(day0.Add(10 * time.Hour)); d < -time.Millisecond || d > time.Millisecond {
		t.Fatalf("u1 firstSeen = %v, want %v", u1.FirstSeenAt, day0.Add(10*time.Hour))
	}
	if d := u1.LastSeenAt.Sub(day2.Add(9*time.Hour + 5*time.Second)); d < -time.Millisecond || d > time.Millisecond {
		t.Fatalf("u1 lastSeen = %v, want %v", u1.LastSeenAt, day2.Add(9*time.Hour+5*time.Second))
	}
	search, err := svc.AnalyticsPersons(ctx, project, "team", 50)
	if err != nil || len(search) != 1 || search[0].ID != uid {
		t.Fatalf("search team = %+v err=%v", search, err)
	}
	searchDistinct, err := svc.AnalyticsPersons(ctx, project, "U2", 50)
	if err != nil || len(searchDistinct) != 1 || searchDistinct[0].ID != PersonID(project, "u2") {
		t.Fatalf("search U2 = %+v err=%v", searchDistinct, err)
	}
	noMatch, err := svc.AnalyticsPersons(ctx, project, "zzz-no-such", 50)
	if err != nil || noMatch == nil || len(noMatch) != 0 {
		t.Fatalf("search none = %+v err=%v", noMatch, err)
	}

	detail, err := svc.AnalyticsPersonDetail(ctx, project, uid, 10)
	if err != nil {
		t.Fatalf("person detail: %v", err)
	}
	if detail.Person.ID != uid || detail.Person.EventCount != 8 || detail.Person.ErrorCount != 1 || detail.Person.LastEvent != "$exception" {
		t.Fatalf("detail person = %+v", detail.Person)
	}
	if len(detail.Events) != 8 || detail.Events[0].Event != "$exception" {
		t.Fatalf("detail events = %+v", detail.Events)
	}
	if detail.Sessions == nil || len(detail.Sessions) != 0 {
		t.Fatalf("detail sessions = %+v", detail.Sessions)
	}
	byDistinct, err := svc.AnalyticsPersonDetail(ctx, project, "u1", 10)
	if err != nil || byDistinct.Person.ID != uid {
		t.Fatalf("detail by distinct = %+v err=%v", byDistinct, err)
	}
	if _, err := svc.AnalyticsPersonDetail(ctx, project, "missing_person", 10); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing person err = %v, want ErrPersonNotFound", err)
	}

	// Project scoping: another project sees nothing.
	otherProject := productTestProject("proj_prod_other")
	otherPersons, err := svc.AnalyticsPersons(ctx, otherProject, "", 50)
	if err != nil || otherPersons == nil || len(otherPersons) != 0 {
		t.Fatalf("other project persons = %+v err=%v", otherPersons, err)
	}
	otherOverview, err := svc.AnalyticsOverview(ctx, ProductAnalyticsFilter{ProjectID: otherProject, Start: day0, End: day0.Add(72 * time.Hour)})
	if err != nil || otherOverview.Visitors != 0 || otherOverview.TopPages == nil {
		t.Fatalf("other project overview = %+v err=%v", otherOverview, err)
	}
}

func TestProductAnalyticsIdentityAliasSetOnceAndFallback(t *testing.T) {
	svc := openProductCH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	project := productTestProject("proj_identity")
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)

	batch1 := []ProductEvent{
		{
			ProjectID: project, DistinctID: "anon_1", Event: "$pageview", Timestamp: base,
			Properties:        map[string]string{"$pathname": "/one"},
			SetOnceProperties: map[string]string{"first_touch": "one"},
			SetProperties:     map[string]string{"plan": "a"},
			AliasDistinctID:   "login_1",
		},
		{
			ProjectID: project, DistinctID: "login_1", Event: "$pageview", Timestamp: base.Add(10 * time.Second),
			Properties:        map[string]string{"$pathname": "/two"},
			SetOnceProperties: map[string]string{"first_touch": "two"},
			SetProperties:     map[string]string{"plan": "b"},
		},
	}
	if err := svc.InsertProductEvents(ctx, batch1); err != nil {
		t.Fatalf("insert batch1: %v", err)
	}
	batch2 := []ProductEvent{{
		ProjectID: project, DistinctID: "login_1", Event: "$pageview", Timestamp: base.Add(20 * time.Second),
		Properties:        map[string]string{"$pathname": "/three"},
		SetOnceProperties: map[string]string{"first_touch": "three"},
		SetProperties:     map[string]string{"plan": "c"},
	}}
	if err := svc.InsertProductEvents(ctx, batch2); err != nil {
		t.Fatalf("insert batch2: %v", err)
	}
	persons, err := svc.AnalyticsPersons(ctx, project, "", 50)
	if err != nil {
		t.Fatalf("persons: %v", err)
	}
	if len(persons) != 1 {
		t.Fatalf("persons len = %d, want 1: %+v", len(persons), persons)
	}
	p := persons[0]
	wantID := PersonID(project, "anon_1")
	if p.ID != wantID {
		t.Fatalf("aliased person ID = %q, want %q", p.ID, wantID)
	}
	if len(p.DistinctIDs) != 2 {
		t.Fatalf("distinct ids = %+v, want anon_1 and login_1", p.DistinctIDs)
	}
	if p.EventCount != 3 || p.Properties["first_touch"] != "one" || p.Properties["plan"] != "c" {
		t.Fatalf("person merge = %+v", p)
	}

	// Fallback to product_events when persons identity tables lack rows.
	fbProject := productTestProject("proj_fallback")
	if err := svc.InsertProductEvents(ctx, []ProductEvent{{
		ProjectID: fbProject, DistinctID: "fb_user", Event: "$pageview", Timestamp: base,
		Properties: map[string]string{"$pathname": "/fallback", "plan": "gold"},
	}}); err != nil {
		t.Fatalf("insert fallback event: %v", err)
	}
	if err := svc.Writer().Exec(ctx, "ALTER TABLE persons DELETE WHERE ProjectId = ? SETTINGS mutations_sync = 2", fbProject); err != nil {
		t.Fatalf("delete persons fallback: %v", err)
	}
	if err := svc.Writer().Exec(ctx, "ALTER TABLE person_distinct_ids DELETE WHERE ProjectId = ? SETTINGS mutations_sync = 2", fbProject); err != nil {
		t.Fatalf("delete mappings fallback: %v", err)
	}
	fbPersons, err := svc.AnalyticsPersons(ctx, fbProject, "gold", 50)
	if err != nil || len(fbPersons) != 1 {
		t.Fatalf("fallback persons = %+v err=%v", fbPersons, err)
	}
	fbID := PersonID(fbProject, "fb_user")
	if fbPersons[0].ID != fbID || fbPersons[0].EventCount != 1 {
		t.Fatalf("fallback person = %+v", fbPersons[0])
	}
	fbDetail, err := svc.AnalyticsPersonDetail(ctx, fbProject, fbID, 10)
	if err != nil || fbDetail.Person.ID != fbID || len(fbDetail.Events) != 1 || fbDetail.Events[0].Event != "$pageview" {
		t.Fatalf("fallback detail = %+v err=%v", fbDetail, err)
	}
	fbDis := false
	for _, d := range fbDetail.Person.DistinctIDs {
		if d == "fb_user" {
			fbDis = true
		}
	}
	if !fbDis {
		t.Fatalf("fallback distinct ids = %+v, want fb_user", fbDetail.Person.DistinctIDs)
	}
}

func TestProductAnalyticsDeletePerson(t *testing.T) {
	svc := openProductCH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	project := productTestProject("proj_delete")
	other := productTestProject("proj_delete_other")
	now := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	events := []ProductEvent{
		{ProjectID: project, DistinctID: "victim", Event: "$pageview", Timestamp: now, Properties: map[string]string{"$pathname": "/v"}},
		{ProjectID: project, DistinctID: "victim", Event: "$exception", Timestamp: now.Add(time.Second), Properties: map[string]string{"m": "x"}},
		{ProjectID: project, DistinctID: "keeper", Event: "$pageview", Timestamp: now, Properties: map[string]string{"$pathname": "/k"}},
		{ProjectID: other, DistinctID: "victim", Event: "$pageview", Timestamp: now, Properties: map[string]string{"$pathname": "/other"}},
	}
	if err := svc.InsertProductEvents(ctx, events); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := svc.UpsertReplaySession(ctx, ReplaySessionSummary{
		ProjectID: project, SessionID: "sess_victim", DistinctID: "victim",
		StartedAt: now, EndedAt: now.Add(5 * time.Second), DurationMs: 5000, ErrorCount: 1,
	}); err != nil {
		t.Fatalf("upsert replay: %v", err)
	}
	counts, err := svc.DeleteProductPerson(ctx, project, "victim")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if counts.Events != 2 || counts.Persons < 1 || counts.Sessions != 1 {
		t.Fatalf("delete counts = %+v, want events=2 persons>=1 sessions=1", counts)
	}
	remaining, err := svc.AnalyticsPersons(ctx, project, "", 50)
	if err != nil {
		t.Fatalf("persons after delete: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != PersonID(project, "keeper") {
		t.Fatalf("remaining persons = %+v", remaining)
	}
	if _, err := svc.AnalyticsPersonDetail(ctx, project, PersonID(project, "victim"), 10); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("deleted person detail err = %v, want ErrPersonNotFound", err)
	}
	if _, err := svc.GetReplaySession(ctx, project, "sess_victim"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("deleted replay err = %v, want ErrPersonNotFound", err)
	}
	// Other project rows are untouched.
	otherPersons, err := svc.AnalyticsPersons(ctx, other, "", 50)
	if err != nil || len(otherPersons) != 1 || otherPersons[0].ID != PersonID(other, "victim") {
		t.Fatalf("other project persons = %+v err=%v", otherPersons, err)
	}
	// Validation: empty project/distinct id should error.
	if _, err := svc.DeleteProductPerson(ctx, "", "victim"); err == nil {
		t.Fatal("expected error for empty project")
	}
}
