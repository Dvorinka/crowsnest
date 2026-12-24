package errors

import (
	"testing"
	"time"
)

func TestSessionParsingAndCrashFreeMath(t *testing.T) {
	payload := []byte(`{"sid":"s1","did":"u1","status":"ok","started":"2026-12-24T10:00:00Z","duration":12.5,"attrs":{"release":"1.2.0","environment":"prod"}}`)
	s, err := ParseSession(payload)
	if err != nil || s.SID != "s1" || s.DID != "u1" || s.Release != "1.2.0" || s.Status != "ok" {
		t.Fatalf("ParseSession = %+v (%v)", s, err)
	}
	if s.Started.Format(time.RFC3339) != "2026-12-24T10:00:00Z" || s.DurationMS != 12.5 {
		t.Fatalf("session time/duration = %v %v", s.Started, s.DurationMS)
	}
	totals := NewSessionTotals()
	for _, raw := range []string{
		`{"sid":"s1","did":"u1","status":"ok"}`,
		`{"sid":"s2","did":"u2","status":"exited"}`,
		`{"sid":"s3","did":"u3","status":"crashed"}`,
		`{"sid":"s4","did":"u1","status":"abnormal"}`,
		`{"sid":"s5","did":"u4","status":"errored"}`,
	} {
		sess, err := ParseSession([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		totals.AddSession(sess)
	}
	// 2 crashed/abnormal of 5 -> 60% crash-free sessions; users u1,u2,u3,u4 with u1,u3 crashed -> 50%.
	if got := Percent(totals.CrashFreeSessions()); got != 60 {
		t.Fatalf("crash-free sessions = %v, want 60", got)
	}
	if got := Percent(totals.CrashFreeUsers()); got != 50 {
		t.Fatalf("crash-free users = %v, want 50", got)
	}
}

func TestSessionsAggregateParsing(t *testing.T) {
	payload := []byte(`{"aggregates":[{"started":"2026-12-24T10:00:00Z","exited":10,"errored":1,"abnormal":1,"crashed":2,"ok":6}],"attrs":{"release":"2.0.0","environment":"staging"}}`)
	aggs, rel, env, err := ParseSessions(payload)
	if err != nil || len(aggs) != 1 || rel != "2.0.0" || env != "staging" {
		t.Fatalf("ParseSessions = %+v %q %q %v", aggs, rel, env, err)
	}
	if aggs[0].Started.Format(time.RFC3339) != "2026-12-24T10:00:00Z" || aggs[0].Crashed != 2 || aggs[0].OK != 6 {
		t.Fatalf("aggregate = %+v", aggs[0])
	}
	totals := NewSessionTotals()
	totals.AddAggregate(aggs[0])
	if totals.Sessions != 20 || totals.CrashedSessions != 3 || Percent(totals.CrashFreeSessions()) != 85 {
		t.Fatalf("totals = %+v crash-free=%v", totals, Percent(totals.CrashFreeSessions()))
	}
	if _, _, _, err := ParseSessions([]byte(`{"aggregates":[]}`)); err == nil {
		t.Fatal("empty aggregates accepted")
	}
}
