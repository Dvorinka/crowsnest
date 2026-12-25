package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type privacyAuditFeatureDeps struct {
	dataDir   string
	telemetry *telemetry.Service
	metrics   *metrics.Store
}

// newPrivacyAuditTestEngine builds the real auth and tenancy middleware around
// the privacy and admin audit handlers that are wired by the orchestrator
// outside this lane.
func newPrivacyAuditTestEngine(t *testing.T, pool *pgxpool.Pool, st *store.Store, deps privacyAuditFeatureDeps) (testServer, testServer, []*http.Cookie) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	baseEngine := New(Deps{DB: pool, Store: st, DataDir: deps.dataDir, Telemetry: deps.telemetry, Metrics: deps.metrics, Log: log})
	base := testServer{t: t, engine: baseEngine, pool: pool}
	cookies := setupOwner(t, base)

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(requestID(), gzipMiddleware(), securityHeaders(), accessLog(log), recovery(log))
	h := &handlers{
		log: log, db: pool, store: st.RequireProject(), dataDir: deps.dataDir,
		telemetry: deps.telemetry, metrics: deps.metrics,
	}
	v1 := r.Group("/api/v1", h.authenticate, h.resolveTenancy)
	v1.GET("/privacy/deletions", need("events:read"), h.listDeletionRequests)
	v1.POST("/privacy/deletions", need("events:write"), h.createDeletionRequest)
	v1.GET("/privacy/deletions/:id", need("events:read"), h.getDeletionRequest)
	v1.POST("/privacy/deletions/:id/retry", need("events:write"), h.retryDeletionRequest)
	v1.GET("/admin/audit", need("settings:read"), h.listAdminAudit)
	feature := testServer{t: t, engine: r, pool: pool}
	return base, feature, cookies
}

func deletionStoresByMap(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	items, ok := body["stores"].([]any)
	if !ok {
		t.Fatalf("stores = %#v", body["stores"])
	}
	out := map[string]map[string]any{}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("store item = %#v", item)
		}
		out[fmt.Sprint(m["store"])] = m
	}
	return out
}

func metricsSeriesCount(t *testing.T, ms *metrics.Store, projectID, query string, at time.Time) int {
	t.Helper()
	payload, err := ms.InstantQueryPayload(context.Background(), projectID, query, at)
	if err != nil {
		t.Fatalf("metrics query %s: %v", query, err)
	}
	items, ok := payload.Result.([]map[string]any)
	if !ok {
		t.Fatalf("metrics query result type %T", payload.Result)
	}
	return len(items)
}

func TestDeletionRequestCrossStoreProgressRetryAndIsolation(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()

	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	dataDir := t.TempDir()
	base, ts, cookies := newPrivacyAuditTestEngine(t, pool, st, privacyAuditFeatureDeps{dataDir: dataDir, metrics: ms})
	write := hostsMutationHeaders(cookies, "proj_default")

	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := pool.Exec(ctx, `
		INSERT INTO app_events (ts, name, source, distinct_id, props, project_id) VALUES
			($1, 'page_view', 'http', 'victim', '{}', 'proj_default'),
			($1, 'click', 'http', 'victim', '{}', 'proj_default'),
			($1, 'page_view', 'http', 'other', '{}', 'proj_default')`, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "evt-victim", GroupKey: "g-victim", Title: "Victim error", Level: "error",
		DistinctID: "victim", OccurredAt: now, ReceivedAt: now,
		UserContext: json.RawMessage(`{"id":"victim"}`), Tags: json.RawMessage(`{"distinct_id":"victim"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "evt-other", GroupKey: "g-other", Title: "Other error", Level: "error",
		DistinctID: "other", OccurredAt: now, ReceivedAt: now,
		UserContext: json.RawMessage(`{"id":"other"}`), Tags: json.RawMessage(`{"distinct_id":"other"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO release_sessions (project_id, release, session_id, distinct_id) VALUES
			('proj_default', '1.0', 'rel-victim', 'victim'),
			('proj_default', '1.0', 'rel-other', 'other')`); err != nil {
		t.Fatal(err)
	}
	hash, rel, err := apperrors.SaveAttachmentBlob(ctx, blobstore.Local(dataDir), "proj_default", []byte("victim attachment"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ForProject("proj_default").SaveErrorAttachment(ctx, store.ErrorAttachmentInput{
		EventID: "evt-victim", Filename: "victim.txt", ContentType: "text/plain", SizeBytes: 17,
		SHA256: hash, BlobPath: rel,
	}); err != nil {
		t.Fatal(err)
	}

	at := time.Now().Truncate(time.Second)
	if _, err := ms.WriteSamples(ctx, "proj_default", []metrics.Sample{
		{Labels: []metrics.Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "victim"}}, TimestampMS: at.UnixMilli(), Value: 1},
		{Labels: []metrics.Label{{Name: "__name__", Value: "user_sessions"}, {Name: "user_id", Value: "victim"}}, TimestampMS: at.UnixMilli(), Value: 1},
		{Labels: []metrics.Label{{Name: "__name__", Value: "user_events"}, {Name: "distinct_id", Value: "other"}}, TimestampMS: at.UnixMilli(), Value: 1},
	}, nil); err != nil {
		t.Fatal(err)
	}
	victimChunk := json.RawMessage(`{"distinct_id":"victim","type":2,"timestamp":1700000000000}`)
	otherChunk := json.RawMessage(`{"distinct_id":"other","type":2,"timestamp":1700000000000}`)
	if _, err := writeReplayChunk(dataDir, "proj_default", "sess_victim", "c1", []json.RawMessage{victimChunk}); err != nil {
		t.Fatal(err)
	}
	if _, err := writeReplayChunk(dataDir, "proj_default", "sess_other", "c1", []json.RawMessage{otherChunk}); err != nil {
		t.Fatal(err)
	}

	w, body := ts.do(http.MethodPost, "/api/v1/privacy/deletions", `{"distinctId":"  victim  "}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create deletion status = %d body = %s", w.Code, w.Body.String())
	}
	if body["status"] != "completed" || body["distinctId"] != "victim" || body["projectId"] != "proj_default" {
		t.Fatalf("deletion response = %#v", body)
	}
	if body["requestedBy"] != "owner@example.com" || body["completedAt"] == nil {
		t.Fatalf("deletion metadata = %#v", body)
	}
	requestID, _ := body["id"].(string)
	if !strings.HasPrefix(requestID, "del_") {
		t.Fatalf("deletion id = %q", requestID)
	}
	stores := deletionStoresByMap(t, body)
	for _, name := range []string{"postgres", "clickhouse", "tsdb", "blobs"} {
		if stores[name]["status"] != "done" {
			t.Fatalf("store %s progress = %#v", name, stores[name])
		}
	}
	if stores["postgres"]["deleted"] != float64(6) {
		t.Fatalf("postgres deleted = %#v, want 6", stores["postgres"]["deleted"])
	}
	if stores["clickhouse"]["deleted"] != float64(0) || stores["clickhouse"]["detail"] != "not configured" {
		t.Fatalf("clickhouse unset progress = %#v", stores["clickhouse"])
	}
	if stores["tsdb"]["deleted"] != float64(2) {
		t.Fatalf("tsdb deleted = %#v, want 2", stores["tsdb"]["deleted"])
	}
	if stores["blobs"]["deleted"] != float64(2) {
		t.Fatalf("blobs deleted = %#v, want 2 (one session and one attachment)", stores["blobs"]["deleted"])
	}

	// Postgres victim rows are gone while the other distinct ID remains.
	for query, want := range map[string]int{
		`SELECT count(*) FROM app_events WHERE project_id = 'proj_default' AND distinct_id = 'victim'`:            0,
		`SELECT count(*) FROM app_events WHERE project_id = 'proj_default' AND distinct_id = 'other'`:             1,
		`SELECT count(*) FROM issue_users WHERE project_id = 'proj_default' AND distinct_id = 'victim'`:           0,
		`SELECT count(*) FROM issue_users WHERE project_id = 'proj_default' AND distinct_id = 'other'`:            1,
		`SELECT count(*) FROM error_events WHERE project_id = 'proj_default' AND tags->>'distinct_id' = 'victim'`: 0,
		`SELECT count(*) FROM error_events WHERE project_id = 'proj_default' AND tags->>'distinct_id' = 'other'`:  1,
		`SELECT count(*) FROM release_sessions WHERE project_id = 'proj_default' AND distinct_id = 'victim'`:      0,
		`SELECT count(*) FROM release_sessions WHERE project_id = 'proj_default' AND distinct_id = 'other'`:       1,
		`SELECT count(*) FROM error_attachments WHERE project_id = 'proj_default' AND event_id = 'evt-victim'`:    0,
	} {
		var got int
		if err := pool.QueryRow(ctx, query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	if metricsSeriesCount(t, ms, "proj_default", `{distinct_id="victim"}`, at) != 0 ||
		metricsSeriesCount(t, ms, "proj_default", `{user_id="victim"}`, at) != 0 ||
		metricsSeriesCount(t, ms, "proj_default", `{distinct_id="other"}`, at) != 1 {
		t.Fatal("TSDB deletion removed the wrong series")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "replays", "proj_default", "sess_victim")); !os.IsNotExist(err) {
		t.Fatalf("victim replay dir still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "replays", "proj_default", "sess_other")); err != nil {
		t.Fatalf("other replay dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Fatalf("victim attachment blob still present: %v", err)
	}

	// Persisted row and list/get endpoints.
	var rowStatus, requestedBy, rawStores string
	var completedAt *time.Time
	if err := pool.QueryRow(ctx, `
		SELECT status, requested_by, stores::text, completed_at
		FROM deletion_requests WHERE id = $1 AND project_id = 'proj_default'`, requestID).
		Scan(&rowStatus, &requestedBy, &rawStores, &completedAt); err != nil {
		t.Fatal(err)
	}
	if rowStatus != "completed" || requestedBy != "owner@example.com" || completedAt == nil || !strings.Contains(rawStores, `"postgres"`) {
		t.Fatalf("stored deletion request status=%q requestedBy=%q completedAt=%v stores=%s", rowStatus, requestedBy, completedAt, rawStores)
	}
	w, listBody := ts.do(http.MethodGet, "/api/v1/privacy/deletions", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list deletions = %d %s", w.Code, w.Body.String())
	}
	requests, ok := listBody["requests"].([]any)
	if !ok || len(requests) != 1 || requests[0].(map[string]any)["id"] != requestID {
		t.Fatalf("list deletion requests = %#v", listBody["requests"])
	}
	w, gotBody := ts.do(http.MethodGet, "/api/v1/privacy/deletions/"+requestID, "", nil, cookies)
	if w.Code != http.StatusOK || gotBody["id"] != requestID || gotBody["status"] != "completed" {
		t.Fatalf("get deletion request = %d %#v", w.Code, gotBody)
	}
	var auditEvents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE workspace_id = 'ws_default' AND type = 'privacy.delete' AND subject_id = 'proj_default'`).Scan(&auditEvents); err != nil || auditEvents != 1 {
		t.Fatalf("privacy.delete audit events = %d, err = %v", auditEvents, err)
	}

	// Retry reruns every store idempotently, preserves prior counts and adds a
	// newly arrived victim event.
	if _, err := pool.Exec(ctx, `
		INSERT INTO app_events (ts, name, source, distinct_id, props, project_id)
		VALUES (now(), 'retry_event', 'http', 'victim', '{}', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	w, retryBody := ts.do(http.MethodPost, "/api/v1/privacy/deletions/"+requestID+"/retry", "", write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("retry deletion = %d %s", w.Code, w.Body.String())
	}
	if retryBody["status"] != "completed" {
		t.Fatalf("retry status = %#v", retryBody)
	}
	retryStores := deletionStoresByMap(t, retryBody)
	if retryStores["postgres"]["deleted"] != float64(7) {
		t.Fatalf("retry postgres deleted = %#v, want 7 (preserved 6 plus 1)", retryStores["postgres"]["deleted"])
	}
	if retryStores["tsdb"]["deleted"] != float64(2) || retryStores["blobs"]["deleted"] != float64(2) {
		t.Fatalf("retry lost prior counts: tsdb=%#v blobs=%#v", retryStores["tsdb"], retryStores["blobs"])
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE workspace_id = 'ws_default' AND type = 'privacy.delete'`).Scan(&auditEvents); err != nil || auditEvents != 2 {
		t.Fatalf("privacy.delete events after retry = %d, err = %v", auditEvents, err)
	}

	// Second workspace cannot read or retry the first project's request.
	var ownerID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'workspace-b')`,
		`INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'project-b')`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_b', $1, 'owner')`, ownerID); err != nil {
		t.Fatal(err)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/privacy/deletions/"+requestID, "", tenancyProjectHeader("proj_b"), cookies); w.Code != http.StatusNotFound {
		t.Fatalf("cross-project get = %d, want 404", w.Code)
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/privacy/deletions/"+requestID+"/retry", "", hostsMutationHeaders(cookies, "proj_b"), cookies); w.Code != http.StatusNotFound {
		t.Fatalf("cross-project retry = %d, want 404", w.Code)
	}
	w, otherList := ts.do(http.MethodGet, "/api/v1/privacy/deletions", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(otherList["requests"].([]any)) != 0 {
		t.Fatalf("cross-project list = %d %#v", w.Code, otherList)
	}

	// Validation rejects empty, oversized and NUL distinct IDs.
	longID := strings.Repeat("x", 201)
	for _, input := range []string{`{"distinctId":"   "}`, fmt.Sprintf(`{"distinctId":%q}`, longID), `{"distinctId":"bad\u0000id"}`} {
		if w, _ := ts.do(http.MethodPost, "/api/v1/privacy/deletions", input, write, cookies); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid distinct id %q status = %d, want 400", input, w.Code)
		}
	}

	// Viewer cannot list or create deletion requests.
	csrf := cookieNamed(cookies, csrfCookieName).Value
	w, _ = base.do(http.MethodPost, "/api/v1/users", `{"name":"Viewer","email":"viewer-privacy@example.com","password":"viewer-password-123","role":"viewer"}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create viewer = %d %s", w.Code, w.Body.String())
	}
	w, _ = base.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer-privacy@example.com","password":"viewer-password-123"}`, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer login = %d", w.Code)
	}
	viewerCookies := w.Result().Cookies()
	viewerWrite := hostsMutationHeaders(viewerCookies, "proj_default")
	if w, _ := ts.do(http.MethodGet, "/api/v1/privacy/deletions", "", nil, viewerCookies); w.Code != http.StatusForbidden {
		t.Fatalf("viewer list deletions = %d, want 403", w.Code)
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/privacy/deletions", `{"distinctId":"viewer-target"}`, viewerWrite, viewerCookies); w.Code != http.StatusForbidden {
		t.Fatalf("viewer create deletion = %d, want 403", w.Code)
	}
}

func TestDeletionReportsRemoteMetricsStoreRefusal(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	ms, err := metrics.Open(metrics.Config{
		RemoteWriteURL:   "http://127.0.0.1:1/write",
		RemoteQueryURL:   "http://127.0.0.1:1/query",
		RemoteHTTPClient: http.DefaultClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	_, ts, cookies := newPrivacyAuditTestEngine(t, pool, st, privacyAuditFeatureDeps{dataDir: t.TempDir(), metrics: ms})
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/privacy/deletions", `{"distinctId":"remote-user"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create deletion status = %d body = %s", w.Code, w.Body.String())
	}
	if body["status"] != "partial" {
		t.Fatalf("overall status = %v, want partial: %#v", body["status"], body)
	}
	stores := deletionStoresByMap(t, body)
	tsdb := stores["tsdb"]
	if tsdb["status"] != "failed" {
		t.Fatalf("remote tsdb status = %#v, want failed", tsdb)
	}
	errText, _ := tsdb["error"].(string)
	if !strings.Contains(errText, "remote") || !strings.Contains(errText, "not supported") {
		t.Fatalf("remote tsdb error = %q, want explicit refusal", errText)
	}
	if detail, _ := tsdb["detail"].(string); !strings.Contains(detail, "before error") {
		t.Fatalf("remote tsdb detail = %q", detail)
	}
	// The failed row is persisted so the UI and audit trail see it.
	var status string
	var rawStores string
	if err := pool.QueryRow(ctx, `SELECT status, stores::text FROM deletion_requests WHERE id = $1`, body["id"]).Scan(&status, &rawStores); err != nil {
		t.Fatal(err)
	}
	if status != "partial" || !strings.Contains(rawStores, "remote; series deletion is not supported") {
		t.Fatalf("persisted deletion status=%q stores=%s", status, rawStores)
	}
}
