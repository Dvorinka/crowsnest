package errors

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestParseCheckIn(t *testing.T) {
	valid, err := ParseCheckIn([]byte(`{"check_in_id":"ci-1","monitor_slug":"nightly-backup","status":" OK ","duration":1.25,"environment":"prod"}`))
	if err != nil || valid.CheckInID != "ci-1" || valid.MonitorSlug != "nightly-backup" || valid.Status != "ok" || valid.Duration == nil || *valid.Duration != 1.25 || valid.Environment != "prod" {
		t.Fatalf("valid check-in = %+v (%v)", valid, err)
	}
	if in, err := ParseCheckIn([]byte(`{"check_in_id":"ci-2","monitor_slug":"job","status":"in_progress"}`)); err != nil || in.Status != "in_progress" || in.Duration != nil {
		t.Fatalf("in_progress check-in = %+v (%v)", in, err)
	}
	for _, raw := range []string{
		`{}`,
		`{"check_in_id":"ci","status":"ok"}`,
		`{"check_in_id":"ci","monitor_slug":"job","status":"failed"}`,
		`{"check_in_id":"ci","monitor_slug":"job\nx","status":"ok"}`,
		`{"check_in_id":"ci","monitor_slug":"job","status":"ok","duration":-1}`,
		`not json`,
	} {
		if _, err := ParseCheckIn([]byte(raw)); err == nil {
			t.Fatalf("invalid check-in accepted: %s", raw)
		}
	}
}

func TestDrainerMapsSentryCheckInsToPushMonitors(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_checkin_other', 'Other', 'checkin-other');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_checkin_other', 'ws_checkin_other', 'Other', 'checkin-other');`); err != nil {
		t.Fatal(err)
	}
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	appendCheckIn := func(projectID, workspaceID string, at time.Time, payload string) {
		t.Helper()
		if err := sp.Append(SentryRecord{
			ProjectID: projectID, WorkspaceID: workspaceID, Kind: "check_in", ReceivedAt: at,
			Payload: json.RawMessage(payload),
		}); err != nil {
			t.Fatal(err)
		}
	}
	d := &Drainer{Store: st}

	defaultStore := st.ForProject(store.DefaultProjectID)

	// A started check-in does not create a monitor or report a heartbeat.
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now, `{"check_in_id":"ci-start","monitor_slug":"nightly-backup","status":"in_progress"}`)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain in_progress n=%d err=%v", n, err)
	}
	if _, err := defaultStore.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":nightly-backup"); err == nil {
		t.Fatal("in_progress created a monitor")
	}

	// A terminal ok check-in creates the push monitor and records a heartbeat.
	okPayload := `{"check_in_id":"ci-ok-1","monitor_slug":"nightly-backup","status":"ok","duration":1.5,"environment":"prod"}`
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(time.Minute), okPayload)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain ok n=%d err=%v", n, err)
	}
	mon, err := defaultStore.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":nightly-backup")
	if err != nil {
		t.Fatal(err)
	}
	if mon.Type != "push" || mon.Name != "nightly-backup" || mon.Status != "up" || mon.ProjectID != store.DefaultProjectID {
		t.Fatalf("monitor = %+v", mon)
	}
	var config map[string]any
	if err := json.Unmarshal(mon.Config, &config); err != nil {
		t.Fatal(err)
	}
	if token, _ := config["pushToken"].(string); len(token) < 20 {
		t.Fatalf("push monitor config missing token: %s", mon.Config)
	}
	var resultCount int
	var status, resultSource, resultSourceID, detailsText string
	var latency int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = $1`, mon.ID).Scan(&resultCount); err != nil || resultCount != 1 {
		t.Fatalf("check results = %d (%v)", resultCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT status, coalesce(latency_ms, 0), source, source_id, details::text FROM check_results WHERE monitor_id = $1`, mon.ID).
		Scan(&status, &latency, &resultSource, &resultSourceID, &detailsText); err != nil {
		t.Fatal(err)
	}
	if status != "up" || latency != 1500 {
		t.Fatalf("check result status=%s latency=%d", status, latency)
	}
	var rollups int
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(total), 0) FROM check_rollups WHERE monitor_id = $1`, mon.ID).Scan(&rollups); err != nil || rollups != 1 {
		t.Fatalf("rollup total = %d (%v)", rollups, err)
	}
	if resultSource != "sentry" || resultSourceID != store.DefaultProjectID+":ci-ok-1" {
		t.Fatalf("check result source=%s/%s", resultSource, resultSourceID)
	}
	var details map[string]any
	if err := json.Unmarshal([]byte(detailsText), &details); err != nil || details["environment"] != "prod" || details["sentryCheckInId"] != "ci-ok-1" {
		t.Fatalf("details = %s (%v)", detailsText, err)
	}

	// Replaying the same check_in_id is deduplicated.
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(2*time.Minute), okPayload)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain replay n=%d err=%v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = $1`, mon.ID).Scan(&resultCount); err != nil || resultCount != 1 {
		t.Fatalf("replayed check results = %d (%v)", resultCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(total), 0) FROM check_rollups WHERE monitor_id = $1`, mon.ID).Scan(&rollups); err != nil || rollups != 1 {
		t.Fatalf("replayed rollup total = %d (%v)", rollups, err)
	}

	// Terminal error opens one incident; another error keeps it open.
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(3*time.Minute),
		`{"check_in_id":"ci-err-1","monitor_slug":"nightly-backup","status":"error","duration":2}`)
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(4*time.Minute),
		`{"check_in_id":"ci-err-2","monitor_slug":"nightly-backup","status":"error"}`)
	if _, err := d.DrainAll(ctx, sp); err != nil {
		t.Fatal(err)
	}
	mon, err = defaultStore.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":nightly-backup")
	if err != nil || mon.Status != "down" {
		t.Fatalf("monitor after error = %+v (%v)", mon, err)
	}
	var openIncidents, incidentEvents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1 AND state = 'open'`, mon.ID).Scan(&openIncidents); err != nil || openIncidents != 1 {
		t.Fatalf("open incidents = %d (%v)", openIncidents, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incident_events ie JOIN incidents i ON i.id = ie.incident_id WHERE i.monitor_id = $1`, mon.ID).Scan(&incidentEvents); err != nil || incidentEvents != 2 {
		t.Fatalf("incident events = %d (%v)", incidentEvents, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = $1`, mon.ID).Scan(&resultCount); err != nil || resultCount != 3 {
		t.Fatalf("check results after errors = %d (%v)", resultCount, err)
	}

	// A later ok check-in recovers the monitor and resolves the incident.
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(5*time.Minute),
		`{"check_in_id":"ci-ok-2","monitor_slug":"nightly-backup","status":"ok","duration":0.5}`)
	if _, err := d.DrainAll(ctx, sp); err != nil {
		t.Fatal(err)
	}
	mon, err = defaultStore.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":nightly-backup")
	if err != nil || mon.Status != "up" {
		t.Fatalf("monitor after recovery = %+v (%v)", mon, err)
	}
	var resolved int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM incidents WHERE monitor_id = $1 AND state = 'resolved'`, mon.ID).Scan(&resolved); err != nil || resolved != 1 {
		t.Fatalf("resolved incidents = %d (%v)", resolved, err)
	}

	// Malformed check-ins are skipped without blocking the spool.
	appendCheckIn(store.DefaultProjectID, store.DefaultWorkspaceID, now.Add(6*time.Minute), `{"check_in_id":"bad","status":"ok"}`)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain malformed n=%d err=%v", n, err)
	}

	// Another project may reuse the slug and check-in id without colliding.
	otherStore := st.ForProject("proj_checkin_other")
	appendCheckIn("proj_checkin_other", "ws_checkin_other", now.Add(7*time.Minute), okPayload)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain other project n=%d err=%v", n, err)
	}
	otherMon, err := otherStore.MonitorBySourceID(ctx, "sentry", "proj_checkin_other:nightly-backup")
	if err != nil || otherMon.ProjectID != "proj_checkin_other" || otherMon.Status != "up" {
		t.Fatalf("other monitor = %+v (%v)", otherMon, err)
	}
	var otherCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = $1`, otherMon.ID).Scan(&otherCount); err != nil || otherCount != 1 {
		t.Fatalf("other check results = %d (%v)", otherCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE monitor_id = $1`, mon.ID).Scan(&resultCount); err != nil || resultCount != 4 {
		t.Fatalf("default check results after other project = %d (%v)", resultCount, err)
	}
}

func TestMonitorConfigScheduleToInterval(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{"interval minutes number", `{"schedule":{"type":"interval","value":10,"unit":"minute"}}`, 600},
		{"interval minutes string", `{"schedule":{"type":"interval","value":"15","unit":"minute"}}`, 900},
		{"interval hours", `{"schedule":{"type":"interval","value":"2","unit":"hour"}}`, 7200},
		{"interval seconds", `{"schedule":{"type":"interval","value":"30","unit":"second"}}`, 30},
		{"interval duration string", `{"schedule":{"type":"interval","value":"5m"}}`, 300},
		{"interval goes to negative", `{"schedule":{"type":"interval","value":-3,"unit":"minute"}}`, 0},
		{"interval clamp min", `{"schedule":{"type":"interval","value":0.01,"unit":"minute"}}`, 5},
		{"interval clamp max", `{"schedule":{"type":"interval","value":99,"unit":"week"}}`, 7 * 24 * 60 * 60},
		{"crontab every five", `{"schedule":{"type":"crontab","value":"*/5 * * * *"}}`, 300},
		{"crontab hourly", `{"schedule":{"type":"crontab","value":"0 * * * *"}}`, 3600},
		{"crontab daily", `{"schedule":{"type":"crontab","value":"30 3 * * *"}}`, 86400},
		{"crontab timezone", `{"schedule":{"type":"crontab","value":"0 2 * * *"},"timezone":"Europe/Berlin"}`, 86400},
		{"crontab invalid", `{"schedule":{"type":"crontab","value":"bad"}}`, 0},
		{"unsupported type", `{"schedule":{"type":"unknown","value":1}}`, 0},
		{"missing schedule", `{"timezone":"UTC"}`, 0},
		{"null", `null`, 0},
	}
	for _, tc := range cases {
		if got := MonitorConfigIntervalSeconds(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("%s: interval = %d, want %d", tc.name, got, tc.want)
		}
	}
	in, err := ParseCheckIn([]byte(`{"check_in_id":"ci-sched","monitor_slug":"hourly-job","status":"ok","monitor_config":{"schedule":{"type":"interval","value":10,"unit":"minute"}}}`))
	if err != nil || in.IntervalSeconds != 600 {
		t.Fatalf("ParseCheckIn schedule = %+v (%v)", in, err)
	}
	plain, err := ParseCheckIn([]byte(`{"check_in_id":"ci-plain","monitor_slug":"hourly-job","status":"ok"}`))
	if err != nil || plain.IntervalSeconds != 0 {
		t.Fatalf("ParseCheckIn without config = %+v (%v)", plain, err)
	}
}

func TestDrainerAdoptsCheckInIntervalFromMonitorConfig(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	sp, err := OpenSentrySpool(t.TempDir(), 1<<20, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	now := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	appendCheckIn := func(at time.Time, payload string) {
		t.Helper()
		if err := sp.Append(SentryRecord{
			ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID,
			Kind: "check_in", ReceivedAt: at, Payload: json.RawMessage(payload),
		}); err != nil {
			t.Fatal(err)
		}
	}
	d := &Drainer{Store: st}
	scoped := st.ForProject(store.DefaultProjectID)

	appendCheckIn(now, `{"check_in_id":"ci-s1","monitor_slug":"hourly-job","status":"ok","monitor_config":{"schedule":{"type":"crontab","value":"0 * * * *"}}}`)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain schedule n=%d err=%v", n, err)
	}
	mon, err := scoped.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":hourly-job")
	if err != nil || mon.IntervalSeconds != 3600 {
		t.Fatalf("monitor after crontab config = %+v (%v)", mon, err)
	}

	// A later schedule change adopts the new interval on the same monitor.
	appendCheckIn(now.Add(time.Minute), `{"check_in_id":"ci-s2","monitor_slug":"hourly-job","status":"ok","monitor_config":{"schedule":{"type":"interval","value":15,"unit":"minute"}}}`)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain update schedule n=%d err=%v", n, err)
	}
	mon2, err := scoped.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":hourly-job")
	if err != nil || mon2.ID != mon.ID || mon2.IntervalSeconds != 900 {
		t.Fatalf("monitor after interval config = %+v (%v)", mon2, err)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT interval_seconds FROM monitors WHERE id = $1`, mon.ID).Scan(&stored); err != nil || stored != 900 {
		t.Fatalf("stored interval = %d (%v)", stored, err)
	}

	// Check-ins without monitor_config keep the adopted interval.
	appendCheckIn(now.Add(2*time.Minute), `{"check_in_id":"ci-s3","monitor_slug":"hourly-job","status":"ok"}`)
	if n, err := d.DrainAll(ctx, sp); err != nil || n != 1 {
		t.Fatalf("drain plain n=%d err=%v", n, err)
	}
	mon3, err := scoped.MonitorBySourceID(ctx, "sentry", store.DefaultProjectID+":hourly-job")
	if err != nil || mon3.IntervalSeconds != 900 {
		t.Fatalf("monitor after plain check-in = %+v (%v)", mon3, err)
	}
}
