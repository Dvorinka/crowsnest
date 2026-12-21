package api

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

var kumaNotificationSecrets = []string{
	"matrix-secret", "telegram-secret", "pushover-secret", "user-secret",
	"webhook-secret", "header-secret", "smtp-secret", "not-json-secret",
}

func makeKumaNotificationsSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma-notifications.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE monitor (
			id INTEGER PRIMARY KEY, name TEXT, active INTEGER NOT NULL DEFAULT 1,
			interval INTEGER NOT NULL DEFAULT 20, url TEXT, type TEXT,
			maxretries INTEGER NOT NULL DEFAULT 0, upside_down INTEGER NOT NULL DEFAULT 0,
			method TEXT, push_token TEXT
		)`,
		`CREATE TABLE notification (
			id INTEGER PRIMARY KEY, name TEXT, active INTEGER NOT NULL DEFAULT 1,
			is_default INTEGER NOT NULL DEFAULT 0, user_id INTEGER, config TEXT
		)`,
		`CREATE TABLE monitor_notification (
			id INTEGER PRIMARY KEY, monitor_id INTEGER NOT NULL, notification_id INTEGER NOT NULL
		)`,
		`INSERT INTO monitor (id, name, active, interval, url, type, method) VALUES
			(1, 'Site', 1, 60, 'https://www.example.com', 'http', 'GET'),
			(2, 'Push', 0, 60, NULL, 'push', 'GET')`,
		`UPDATE monitor SET push_token = 'monitor-token' WHERE id = 2`,
		`INSERT INTO notification (id, name, active, is_default, user_id, config) VALUES
			(1, 'Matrix ops', 1, 1, 7, '{"type":"matrix","name":"Matrix ops","homeserverUrl":"https://matrix.example.org","internalRoomId":"!ops:example.org","accessToken":"matrix-secret","matrixUseTemplate":false}'),
			(2, 'Telegram ops', 1, 0, NULL, '{"type":"telegram","name":"Telegram ops","telegramServerUrl":"https://api.telegram.org","telegramBotToken":"telegram-secret","telegramChatID":"12345","telegramSendSilently":true,"applyExisting":true}'),
			(3, 'Pushover ops', 0, 0, NULL, '{"type":"pushover","name":"Pushover ops","pushoverapptoken":"pushover-secret","pushoveruserkey":"user-secret","pushoversounds":"chime"}'),
			(4, 'Webhook ops', 1, 0, NULL, '{"type":"webhook","name":"Webhook ops","webhookURL":"https://hooks.example.com/webhook-secret","webhookAdditionalHeaders":"{\"Authorization\":\"Bearer header-secret\"}"}')`,
		`INSERT INTO monitor_notification (id, monitor_id, notification_id) VALUES
			(1, 1, 1), (2, 1, 2), (3, 2, 3), (4, 2, 4)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func assertNoKumaNotificationSecrets(t *testing.T, values ...string) {
	t.Helper()
	joined := strings.Join(values, "\n")
	for _, secret := range kumaNotificationSecrets {
		if strings.Contains(joined, secret) {
			t.Fatal("notification secret appeared in import output")
		}
	}
}

func TestImportKumaSQLiteNotificationsDryRunAndRepeat(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaNotificationsSQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dryRun.Imported) != 2 || len(dryRun.Skipped) != 0 || dryRun.NotificationChannels != 4 || dryRun.NotificationAssociations != 4 {
		t.Fatalf("notification dry-run counts: monitors=%d skipped=%d channels=%d associations=%d", len(dryRun.Imported), len(dryRun.Skipped), dryRun.NotificationChannels, dryRun.NotificationAssociations)
	}
	assertNoKumaNotificationSecrets(t, strings.Join(dryRun.Warnings, "\n"))
	for _, table := range []string{"monitors", "notification_channels", "monitor_notification_links", "notification_routing_imports", "notifications"} {
		if count := kumaTableCount(t, ctx, pool, table); count != 0 {
			t.Fatalf("dry run wrote %s: %d rows", table, count)
		}
	}

	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 0 || result.NotificationChannels != 4 || result.NotificationAssociations != 4 {
		t.Fatalf("notification import counts: monitors=%d skipped=%d channels=%d associations=%d", len(result.Imported), len(result.Skipped), result.NotificationChannels, result.NotificationAssociations)
	}
	assertNoKumaNotificationSecrets(t, strings.Join(result.Warnings, "\n"))
	for table, want := range map[string]int{"notification_channels": 4, "monitor_notification_links": 4, "notification_routing_imports": 1, "notifications": 0} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("%s count = %d, want %d", table, count, want)
		}
	}
	channels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 4 {
		t.Fatalf("channel count = %d, want 4", len(channels))
	}
	for _, channel := range channels {
		if channel.Source != kumaImportSource || channel.SourceID == "" {
			t.Fatal("notification channel provenance was not preserved")
		}
	}
	matrix, err := st.NotificationChannelBySourceID(ctx, kumaImportSource, "1")
	if err != nil || matrix.Kind != "matrix" || !matrix.Enabled {
		t.Fatal("matrix channel mapping failed")
	}
	var storedMatrixToken string
	if err := pool.QueryRow(ctx, `SELECT config->>'accessToken' FROM notification_channels WHERE id = $1`, matrix.ID).Scan(&storedMatrixToken); err != nil || storedMatrixToken != "matrix-secret" {
		t.Fatal("matrix access token was not preserved in channel config")
	}
	telegram, err := st.NotificationChannelBySourceID(ctx, kumaImportSource, "2")
	if err != nil || !strings.Contains(telegram.Target, "telegram-secret") {
		t.Fatal("telegram bot destination was not preserved")
	}
	pushover, err := st.NotificationChannelBySourceID(ctx, kumaImportSource, "3")
	if err != nil || pushover.Enabled {
		t.Fatal("notification active state was not mapped")
	}
	links, err := st.ListMonitorNotificationLinks(ctx)
	if err != nil || len(links) != 4 {
		t.Fatalf("monitor notification links = %d, want 4", len(links))
	}
	for _, link := range links {
		if link.Source != kumaImportSource || link.SourceID == "" {
			t.Fatal("monitor notification link provenance was not preserved")
		}
	}

	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeat.Imported) != 0 || len(repeat.Skipped) != 2 || repeat.NotificationChannels != 0 || repeat.NotificationAssociations != 0 || repeat.NotificationAssociationsRemoved != 0 {
		t.Fatalf("notification repeat was not a no-op: channels=%d associations=%d removed=%d skipped=%d", repeat.NotificationChannels, repeat.NotificationAssociations, repeat.NotificationAssociationsRemoved, len(repeat.Skipped))
	}
	for table, want := range map[string]int{"notification_channels": 4, "monitor_notification_links": 4, "notification_routing_imports": 1} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("repeat %s count = %d, want %d", table, count, want)
		}
	}
}

func TestImportKumaSQLiteNotificationsLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaNotificationsSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	beforeChannels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	beforeLinks, err := st.ListMonitorNotificationLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	channelIDs := map[string]string{}
	for _, channel := range beforeChannels {
		channelIDs[channel.SourceID] = channel.ID
	}
	linkIDs := map[string]int64{}
	for _, link := range beforeLinks {
		linkIDs[link.SourceID] = link.ID
	}
	for _, statement := range []string{
		`UPDATE monitors SET source = '', source_id = ''`,
		`UPDATE notification_channels SET source = '', source_id = ''`,
		`UPDATE monitor_notification_links SET source = '', source_id = ''`,
		`DELETE FROM notification_routing_imports`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	adopted, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(adopted.Imported) != 2 || len(adopted.Skipped) != 0 || adopted.NotificationChannels != 4 || adopted.NotificationAssociations != 4 {
		t.Fatalf("legacy notification adoption counts: monitors=%d skipped=%d channels=%d associations=%d", len(adopted.Imported), len(adopted.Skipped), adopted.NotificationChannels, adopted.NotificationAssociations)
	}
	afterChannels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterChannels) != len(beforeChannels) {
		t.Fatalf("legacy adoption duplicated channels: %d", len(afterChannels))
	}
	for _, channel := range afterChannels {
		if channel.ID != channelIDs[channel.SourceID] || channel.Source != kumaImportSource {
			t.Fatal("legacy channel identity or provenance changed")
		}
	}
	afterLinks, err := st.ListMonitorNotificationLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterLinks) != len(beforeLinks) {
		t.Fatalf("legacy adoption duplicated links: %d", len(afterLinks))
	}
	for _, link := range afterLinks {
		if link.ID != linkIDs[link.SourceID] || link.Source != kumaImportSource {
			t.Fatal("legacy link identity or provenance changed")
		}
	}
	imported, err := st.NotificationRoutingImported(ctx, kumaImportSource)
	if err != nil || !imported {
		t.Fatal("notification routing marker was not restored")
	}
}

func TestImportKumaSQLiteNotificationsWarningsAndFailures(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaNotificationsSQLite(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO notification (id, name, active, config) VALUES (5, 'SMTP ops', 1, '{"type":"smtp","smtpHost":"smtp.example.org","smtpPassword":"smtp-secret"}')`,
		`INSERT INTO notification (id, name, active, config) VALUES (6, 'Broken ops', 1, 'not-json-secret')`,
		`INSERT INTO notification (id, name, active, config) VALUES (7, 'Missing target', 1, '{"type":"webhook","webhookAdditionalHeaders":"{\"X-Secret\":\"header-secret\"}"}')`,
		`INSERT INTO monitor_notification (id, monitor_id, notification_id) VALUES (5, 1, 5)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Skipped) != 4 {
		t.Fatalf("failure rows skipped = %d, want 4", len(result.Skipped))
	}
	warnings := strings.Join(result.Warnings, "\n")
	assertNoKumaNotificationSecrets(t, warnings)
	for _, want := range []string{"provider smtp", "invalid or missing config JSON", "target is missing", "monitor or notification was not imported"} {
		if !strings.Contains(warnings, want) && !strings.Contains(warnings, "skipped: "+want) {
			t.Errorf("missing failure warning %q", want)
		}
	}
	imported, err := st.NotificationRoutingImported(ctx, kumaImportSource)
	if err != nil || imported {
		t.Fatal("failed notification import activated routing override")
	}
	for _, sourceID := range []string{"5", "6", "7"} {
		if _, err := st.NotificationChannelBySourceID(ctx, kumaImportSource, sourceID); err == nil {
			t.Fatal("invalid notification produced a channel")
		}
	}
}

func TestImportedNotificationChannelJSONRedactsSecrets(t *testing.T) {
	channel := store.NotificationChannel{
		ID: "channel", Source: kumaImportSource, SourceID: "1", Name: "imported", Kind: "webhook",
		Target: "https://hooks.example.com/webhook-secret", Events: []string{"down"}, Enabled: true,
		Config: json.RawMessage(`{"provider":"telegram","chatId":"12345","token":"pushover-secret","headers":{"Authorization":"Bearer header-secret"}}`),
	}
	encoded, err := json.Marshal(channelJSON(channel))
	if err != nil {
		t.Fatal(err)
	}
	assertNoKumaNotificationSecrets(t, string(encoded))
	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatal(err)
	}
	if body["target"] != "[redacted]" {
		t.Fatal("imported secret target was not redacted")
	}
}

func TestImportKumaSQLiteNotificationsReconcilesChanges(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaNotificationsSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`UPDATE notification SET name = 'Matrix renamed', config = '{"type":"matrix","name":"Matrix renamed","homeserverUrl":"https://matrix.example.org","internalRoomId":"!ops:example.org","accessToken":"matrix-secret-2"}' WHERE id = 1`,
		`DELETE FROM monitor_notification WHERE id = 4`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	changed, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if changed.NotificationChannels != 1 || changed.NotificationAssociations != 0 || changed.NotificationAssociationsRemoved != 1 || len(changed.Skipped) != 2 {
		t.Fatalf("notification reconciliation counts: channels=%d associations=%d removed=%d skipped=%d", changed.NotificationChannels, changed.NotificationAssociations, changed.NotificationAssociationsRemoved, len(changed.Skipped))
	}
	if count := kumaTableCount(t, ctx, pool, "monitor_notification_links"); count != 3 {
		t.Fatalf("reconciled link count = %d, want 3", count)
	}
	matrix, err := st.NotificationChannelBySourceID(ctx, kumaImportSource, "1")
	if err != nil || matrix.Name != "Matrix renamed" {
		t.Fatal("changed notification channel was not updated in place")
	}
	var token string
	if err := pool.QueryRow(ctx, `SELECT config->>'accessToken' FROM notification_channels WHERE id = $1`, matrix.ID).Scan(&token); err != nil || token != "matrix-secret-2" {
		t.Fatal("changed notification credential was not preserved")
	}

	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeat.Imported) != 0 || len(repeat.Skipped) != 2 || repeat.NotificationChannels != 0 || repeat.NotificationAssociations != 0 || repeat.NotificationAssociationsRemoved != 0 {
		t.Fatalf("post-reconciliation repeat was not a no-op")
	}
}
