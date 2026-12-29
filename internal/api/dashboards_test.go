package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/configfile"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestDashboardsCRUDValidationIsolationAndConcurrency(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	ts.engine = New(Deps{DB: pool, Store: st, Metrics: ms, AllowPrivate: true})
	write := hostsMutationHeaders(cookies, "proj_default")
	otherWrite := hostsMutationHeaders(cookies, "proj_b")
	read := tenancyProjectHeader("proj_default")

	// Invalid PromQL and malformed requests are refused.
	for _, body := range []string{
		`{"name":"Bad","panels":[{"title":"Q","kind":"line","query":"rate(","x":0,"y":0,"w":6,"h":4}]}`,
		`{"name":"","panels":[]}`,
		`{"name":"Bad layout","panels":[{"title":"Q","kind":"line","query":"up","x":10,"y":0,"w":4,"h":4}]}`,
		`{"name":"Bad var","variables":[{"name":"x","type":"nonsense"}]}`,
		`not json`,
	} {
		w, _ := ts.do(http.MethodPost, "/api/v1/dashboards", body, write, cookies)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid dashboard %q: status %d body %s", body, w.Code, w.Body.String())
		}
	}
	payload := `{"name":"Checkout","description":"Team board","tags":["prod"],"variables":[{"name":"instance","type":"query","query":"label_values(node_uname_info, instance)","default":"web-1"},{"name":"env","type":"custom","options":["prod","staging"],"default":"prod"}],"panels":[{"title":"Requests","kind":"line","query":"sum(rate(requests_total{instance=\"$instance\"}[5m]))","unit":"/s","x":0,"y":0,"w":8,"h":6,"options":{"legend":"bottom"}},{"title":"Note","kind":"text","x":8,"y":0,"w":4,"h":6,"options":{"text":"Hello"}}]}`
	w, body := ts.do(http.MethodPost, "/api/v1/dashboards", payload, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create dashboard: %d %s", w.Code, w.Body.String())
	}
	dashboard := body["dashboard"].(map[string]any)
	dashID := dashboard["id"].(string)
	updatedAt := dashboard["updatedAt"].(string)
	if dashboard["name"] != "Checkout" || len(dashboard["panels"].([]any)) != 2 || len(dashboard["variables"].([]any)) != 2 {
		t.Fatalf("created dashboard = %#v", dashboard)
	}
	panels := dashboard["panels"].([]any)
	linePanel := panels[0].(map[string]any)
	panelID := linePanel["id"].(string)
	panelUpdatedAt := linePanel["updatedAt"].(string)
	if linePanel["query"] != `sum(rate(requests_total{instance="$instance"}[5m]))` || len(linePanel["options"].(map[string]any)) != 1 {
		t.Fatalf("line panel = %#v", linePanel)
	}
	// Duplicate names are refused.
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards", payload, write, cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate dashboard status = %d", w.Code)
	}
	// List includes the board and its panels.
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards", "", nil, cookies)
	if w.Code != http.StatusOK || len(body["dashboards"].([]any)) != 1 || len(body["dashboards"].([]any)[0].(map[string]any)["panels"].([]any)) != 2 {
		t.Fatalf("list dashboards: %d %s", w.Code, w.Body.String())
	}

	// Optimistic precondition on dashboard PATCH returns 409 then succeeds.
	w, body = ts.do(http.MethodPatch, "/api/v1/dashboards/"+dashID, `{"description":"Stale","expectedUpdatedAt":"2020-01-01T00:00:00Z"}`, write, cookies)
	if w.Code != http.StatusConflict || body["error"].(map[string]any)["code"] != "conflict" {
		t.Fatalf("stale dashboard patch: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPatch, "/api/v1/dashboards/"+dashID, fmt.Sprintf(`{"description":"Team board v2","expectedUpdatedAt":%q}`, updatedAt), write, cookies)
	if w.Code != http.StatusOK || body["dashboard"].(map[string]any)["description"] != "Team board v2" {
		t.Fatalf("dashboard patch: %d %s", w.Code, w.Body.String())
	}
	newUpdated := body["dashboard"].(map[string]any)["updatedAt"].(string)

	// Panel create, stale precondition conflict, layout update and delete.
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/"+dashID+"/panels", `{"title":"Errors","kind":"stat","query":"sum(rate(errors_total[5m]))","x":0,"y":6,"w":4,"h":4}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create panel: %d %s", w.Code, w.Body.String())
	}
	newPanelID := body["panel"].(map[string]any)["id"].(string)
	w, body = ts.do(http.MethodPatch, "/api/v1/panels/"+panelID, `{"x":4,"expectedUpdatedAt":"2020-01-01T00:00:00Z"}`, write, cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale panel patch status = %d", w.Code)
	}
	w, body = ts.do(http.MethodPatch, "/api/v1/panels/"+panelID, fmt.Sprintf(`{"x":4,"y":0,"w":4,"h":6,"expectedUpdatedAt":%q}`, panelUpdatedAt), write, cookies)
	if w.Code != http.StatusOK || body["panel"].(map[string]any)["x"].(float64) != 4 {
		t.Fatalf("panel layout patch: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/panels/"+panelID, `{"kind":"worldmap"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid panel kind status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/panels/"+newPanelID, `{"query":"sum("}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid panel query status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/panels/"+newPanelID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete panel status = %d", w.Code)
	}

	// Project B cannot read, update, delete, or add panels; missing returns 404.
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/dashboards/" + dashID, ""},
		{http.MethodPatch, "/api/v1/dashboards/" + dashID, `{"name":"Hijack"}`},
		{http.MethodDelete, "/api/v1/dashboards/" + dashID, ""},
		{http.MethodPost, "/api/v1/dashboards/" + dashID + "/panels", `{"title":"X","kind":"line","query":"up","x":0,"y":0,"w":2,"h":2}`},
		{http.MethodPatch, "/api/v1/panels/" + panelID, `{"title":"Hijack"}`},
		{http.MethodDelete, "/api/v1/panels/" + panelID, ""},
	} {
		w, _ := ts.do(tc.method, tc.path, tc.body, otherWrite, cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("foreign %s %s: status %d", tc.method, tc.path, w.Code)
		}
	}
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(body["dashboards"].([]any)) != 0 {
		t.Fatalf("other project dashboards: %d %s", w.Code, w.Body.String())
	}

	// Read-only key can read but cannot mutate; missing CSRF is refused.
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"metrics reader","scopes":["metrics:read"]}`, write, cookies)
	reader := map[string]string{"Authorization": "Bearer " + keyResp["token"].(string)}
	w, _ = ts.do(http.MethodGet, "/api/v1/dashboards", "", reader, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("reader list status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards", `{"name":"Nope"}`, reader, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("reader create status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards", `{"name":"No CSRF"}`, read, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d", w.Code)
	}
	// Module gate blocks reads and writes when metrics is off.
	if _, err := pool.Exec(context.Background(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'metrics'`); err != nil {
		t.Fatal(err)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/dashboards", "", nil, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disabled module list status = %d", w.Code)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'metrics'`); err != nil {
		t.Fatal(err)
	}
	// Delete cascades panels; old panel id is gone.
	w, _ = ts.do(http.MethodDelete, "/api/v1/dashboards/"+dashID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete dashboard status = %d", w.Code)
	}
	var panelCount int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM panels WHERE dashboard_id = $1`, dashID).Scan(&panelCount); err != nil || panelCount != 0 {
		t.Fatalf("orphan panels = %d (%v)", panelCount, err)
	}
	if newUpdated == "" {
		t.Fatal("missing updated timestamp")
	}
}

func TestDashboardsConfigAsCodeBuiltinsAndGrafanaImport(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	write := hostsMutationHeaders(cookies, "proj_default")
	ctx := context.Background()
	st := store.New(pool)
	ts.engine = New(Deps{DB: pool, Store: st, AllowPrivate: true})

	yaml := `version: 1
dashboards:
  - name: Config board
    description: From YAML
    tags: [team]
    variables:
      - name: env
        type: custom
        options: [prod, staging]
        default: prod
    panels:
      - title: Up
        kind: stat
        query: sum(up{env="$env"})
        x: 0
        y: 0
        w: 6
        h: 4
        options:
          legend: bottom
`
	parsed, err := configfile.Parse([]byte(yaml), func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	scoped := st
	scopedCtx := ctx
	// Dry run plans without writing.
	summary, err := configfile.Apply(scopedCtx, scoped, parsed, true)
	if err != nil || summary.Created != 1 || summary.Updated != 0 {
		t.Fatalf("dry run summary = %+v (%v)", summary, err)
	}
	if list, err := scoped.ListDashboards(ctx); err != nil || len(list) != 0 {
		t.Fatalf("dry run wrote dashboards: %+v (%v)", list, err)
	}
	summary, err = configfile.Apply(scopedCtx, scoped, parsed, false)
	if err != nil || summary.Created != 1 || summary.Updated != 0 {
		t.Fatalf("apply summary = %+v (%v)", summary, err)
	}
	summary, err = configfile.Apply(scopedCtx, scoped, parsed, false)
	if err != nil || summary.Created != 0 || summary.Updated != 0 || summary.Unchanged != 1 {
		t.Fatalf("repeat apply summary = %+v (%v)", summary, err)
	}
	list, err := scoped.ListDashboards(ctx)
	if err != nil || len(list) != 1 || len(list[0].Panels) != 1 || list[0].Panels[0].X != 0 {
		t.Fatalf("applied dashboard = %+v (%v)", list, err)
	}
	// Update YAML layout and confirm in-place update.
	updatedYaml := strings.Replace(yaml, "w: 6", "w: 8", 1)
	parsed, _ = configfile.Parse([]byte(updatedYaml), func(string) string { return "" })
	summary, err = configfile.Apply(scopedCtx, scoped, parsed, false)
	if err != nil || summary.Updated != 1 {
		t.Fatalf("updated apply summary = %+v (%v)", summary, err)
	}
	list, _ = scoped.ListDashboards(ctx)
	if len(list) != 1 || list[0].Panels[0].W != 8 {
		t.Fatalf("dashboard after update = %+v", list)
	}
	// Project B cannot see the applied board.
	other, err := st.ForProject("proj_b").ListDashboards(ctx)
	if err != nil || len(other) != 0 {
		t.Fatalf("project B dashboards = %+v (%v)", other, err)
	}

	// Built-in dashboards list and apply idempotently through the API.
	w, body := ts.do(http.MethodGet, "/api/v1/dashboard-builtins", "", nil, cookies)
	if w.Code != http.StatusOK || len(body["builtins"].([]any)) != 5 {
		t.Fatalf("builtins list: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/dashboard-builtins/node-exporter", "", write, cookies)
	if w.Code != http.StatusOK || body["created"].(float64) != 1 {
		t.Fatalf("apply builtin: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/dashboard-builtins/node-exporter", "", write, cookies)
	if w.Code != http.StatusOK || body["updated"].(float64) != 0 || body["unchanged"].(float64) != 1 {
		t.Fatalf("repeat builtin: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboard-builtins/missing", "", write, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing builtin status = %d", w.Code)
	}

	// Grafana import dry run reports exact counts; real run creates then re-imports in place.
	fixture := `{"title":"Grafana node","panels":[{"type":"timeseries","title":"CPU","gridPos":{"x":0,"y":0,"w":24,"h":8},"targets":[{"expr":"avg(rate(node_cpu_seconds_total[5m]))"}]},{"type":"worldmap","title":"Map","gridPos":{"x":0,"y":8,"w":24,"h":8},"targets":[{"expr":"up"}]}]}`
	reqBody, _ := json.Marshal(map[string]any{"json": fixture, "dryRun": true})
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", string(reqBody), write, cookies)
	if w.Code != http.StatusOK || body["created"].(float64) != 1 || body["updated"].(float64) != 0 || len(body["notes"].([]any)) != 1 || body["dryRun"] != true {
		t.Fatalf("grafana dry run: %d %s", w.Code, w.Body.String())
	}
	if after, _ := scoped.ListDashboards(ctx); len(after) != 2 {
		t.Fatalf("dry run wrote imported dashboard: %d", len(after))
	}
	reqBody, _ = json.Marshal(map[string]any{"json": fixture})
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", string(reqBody), write, cookies)
	if w.Code != http.StatusOK || body["created"].(float64) != 1 || len(body["dashboards"].([]any)) != 1 {
		t.Fatalf("grafana import: %d %s", w.Code, w.Body.String())
	}
	imported := body["dashboards"].([]any)[0].(map[string]any)
	importedID := imported["id"].(string)
	if len(imported["panels"].([]any)) != 2 {
		t.Fatalf("imported panels = %#v", imported["panels"])
	}
	// Re-import updates the same dashboard id in place.
	reqBody, _ = json.Marshal(map[string]any{"json": strings.Replace(fixture, "Grafana node", "Grafana node", 1)})
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", string(reqBody), write, cookies)
	if w.Code != http.StatusOK || body["updated"].(float64) != 1 || body["created"].(float64) != 0 {
		t.Fatalf("grafana reimport: %d %s", w.Code, w.Body.String())
	}
	if id := body["dashboards"].([]any)[0].(map[string]any)["id"].(string); id != importedID {
		t.Fatalf("reimport changed dashboard id: %s -> %s", importedID, id)
	}

	// URL import fetches through the safe client with bearer token and refuses redirects.
	var gotAuth string
	pve := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/other", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{"dashboard":` + fixture + `}`))
	}))
	defer pve.Close()
	reqBody, _ = json.Marshal(map[string]any{"url": pve.URL + "/api/dashboards/uid/abc", "token": "grafana-read-token"})
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", string(reqBody), write, cookies)
	if w.Code != http.StatusOK || body["updated"].(float64) != 1 || gotAuth != "Bearer grafana-read-token" {
		t.Fatalf("grafana url import: %d %s auth=%q", w.Code, w.Body.String(), gotAuth)
	}
	reqBody, _ = json.Marshal(map[string]any{"url": pve.URL + "/redirect"})
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", string(reqBody), write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("redirect import status = %d body %s", w.Code, w.Body.String())
	}
	// Invalid JSON reports 400; cross-project list is isolated.
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards/import/grafana", `{"json":"not json"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid grafana import status = %d", w.Code)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(body["dashboards"].([]any)) != 0 {
		t.Fatalf("project B dashboards after imports: %d %s", w.Code, w.Body.String())
	}
}

func TestDashboardShareLinksReadOnlyTVAndRevoke(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	ts.engine = New(Deps{DB: pool, Store: st, Metrics: ms, AllowPrivate: true})
	write := hostsMutationHeaders(cookies, "proj_default")
	ctx := context.Background()
	// Seed a metric series in the default project and a different one in project B.
	now := time.Now().UTC().Truncate(time.Second)
	labels := func(name, instance string) []metrics.Label {
		return []metrics.Label{{Name: "__name__", Value: name}, {Name: "instance", Value: instance}, {Name: "env", Value: "prod"}}
	}
	if res, err := ms.WriteSamples(ctx, store.DefaultProjectID, []metrics.Sample{
		{Labels: labels("requests_total", "web-1"), TimestampMS: now.Add(-2 * time.Minute).UnixMilli(), Value: 10},
		{Labels: labels("requests_total", "web-1"), TimestampMS: now.Add(-1 * time.Minute).UnixMilli(), Value: 20},
		{Labels: labels("requests_total", "web-2"), TimestampMS: now.Add(-1 * time.Minute).UnixMilli(), Value: 30},
	}, nil); err != nil || res.Accepted != 3 {
		t.Fatalf("write samples accepted=%d err=%v", res.Accepted, err)
	}
	if _, err := ms.WriteSamples(ctx, "proj_b", []metrics.Sample{
		{Labels: labels("requests_total", "b-1"), TimestampMS: now.Add(-1 * time.Minute).UnixMilli(), Value: 999},
	}, nil); err != nil {
		t.Fatal(err)
	}

	payload := `{"name":"Shared board","variables":[{"name":"instance","type":"query","query":"label_values(requests_total, instance)","default":"web-1"},{"name":"env","type":"custom","options":["prod","staging"],"default":"prod"}],"panels":[{"title":"Requests","kind":"area","query":"sum(requests_total{instance=\"$instance\", env=\"$env\"})","x":0,"y":0,"w":8,"h":6},{"title":"Text","kind":"text","x":0,"y":6,"w":12,"h":2,"options":{"text":"Note"}}]}`
	w, body := ts.do(http.MethodPost, "/api/v1/dashboards", payload, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create board: %d %s", w.Code, w.Body.String())
	}
	dash := body["dashboard"].(map[string]any)
	dashID := dash["id"].(string)
	panelID := dash["panels"].([]any)[0].(map[string]any)["id"].(string)

	// Creating with an unknown variable is rejected.
	w, _ = ts.do(http.MethodPost, "/api/v1/dashboards/"+dashID+"/shares", `{"label":"Bad","variables":{"unknown":"x"}}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown variable share status = %d", w.Code)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/dashboards/"+dashID+"/shares", `{"label":"TV","variables":{"instance":"web-1"}}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create share: %d %s", w.Code, w.Body.String())
	}
	share := body["share"].(map[string]any)
	token, _ := body["token"].(string)
	if token == "" || share["tokenPrefix"] != token[:8] || share["variables"].(map[string]any)["instance"] != "web-1" {
		t.Fatalf("share = %#v token=%q", share, token)
	}
	shareID := share["id"].(string)
	// The plaintext token is never stored in Postgres.
	var stored string
	if err := pool.QueryRow(ctx, `SELECT encode(token_hash, 'hex') FROM dashboard_shares WHERE id = $1`, shareID).Scan(&stored); err != nil || stored == token || len(stored) != 64 {
		t.Fatalf("stored token hash = %q (%v)", stored, err)
	}
	// Listing shares omits plaintext tokens.
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards/"+dashID+"/shares", "", nil, cookies)
	if w.Code != http.StatusOK || len(body["shares"].([]any)) != 1 {
		t.Fatalf("list shares: %d %s", w.Code, w.Body.String())
	}
	if _, leaked := body["shares"].([]any)[0].(map[string]any)["token"]; leaked {
		t.Fatal("share list leaked plaintext token")
	}

	// Public definition fixes the variables and needs no session.
	resp, raw := httpGetRaw(t, ts.engine, "/api/v1/share/dashboards/"+token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public share status=%d body=%s", resp.StatusCode, raw)
	}
	var shared map[string]any
	if err := json.Unmarshal(raw, &shared); err != nil {
		t.Fatal(err)
	}
	if shared["variables"].(map[string]any)["instance"] != "web-1" || shared["variables"].(map[string]any)["env"] != "prod" {
		t.Fatalf("public share variables = %#v", shared["variables"])
	}
	if shared["dashboard"].(map[string]any)["name"] != "Shared board" {
		t.Fatalf("public dashboard = %#v", shared["dashboard"])
	}

	// Public data evaluates only the stored fixed queries in the share project.
	resp, raw = httpGetRaw(t, ts.engine, "/api/v1/share/dashboards/"+token+"/data?range=1h&query=up")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public data status=%d body=%s", resp.StatusCode, raw)
	}
	var data struct {
		Dashboard map[string]any    `json:"dashboard"`
		Variables map[string]string `json:"variables"`
		Range     string            `json:"range"`
		Step      int64             `json:"stepSeconds"`
		Panels    []struct {
			PanelID string         `json:"panelId"`
			Payload map[string]any `json:"payload"`
			Error   string         `json:"error"`
		} `json:"panels"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.Range != "1h" || data.Step <= 0 || data.Variables["instance"] != "web-1" || len(data.Panels) != 1 || data.Panels[0].PanelID != panelID || data.Panels[0].Error != "" {
		t.Fatalf("public data = %+v raw=%s", data, raw)
	}
	if data.Dashboard["id"] != dashID {
		t.Fatalf("public data dashboard = %#v", data.Dashboard)
	}
	if len(data.Panels[0].Payload["result"].([]any)) != 1 {
		t.Fatalf("public panel result = %#v", data.Panels[0].Payload)
	}
	// Project B's 999 series must not appear in project A's shared data.
	payloadRaw, _ := json.Marshal(data.Panels[0].Payload)
	if strings.Contains(string(payloadRaw), "b-1") || strings.Contains(string(payloadRaw), `"999"`) {
		t.Fatalf("public data leaked project B series: %s", payloadRaw)
	}
	// Unsupported range is refused and no arbitrary query is evaluated.
	resp, _ = httpGetRaw(t, ts.engine, "/api/v1/share/dashboards/"+token+"/data?range=2y")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad range status=%d", resp.StatusCode)
	}

	// Another project cannot see shares; revoking stops an open TV on next refresh.
	w, body = ts.do(http.MethodGet, "/api/v1/dashboards/"+dashID+"/shares", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign share list status=%d", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/shares/"+shareID, "", hostsMutationHeaders(cookies, "proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke status=%d", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/shares/"+shareID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("revoke status=%d body=%s", w.Code, w.Body.String())
	}
	resp, _ = httpGetRaw(t, ts.engine, "/api/v1/share/dashboards/"+token+"/data")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoked share status=%d", resp.StatusCode)
	}
	resp, _ = httpGetRaw(t, ts.engine, "/api/v1/share/dashboards/not-a-token")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown share status=%d", resp.StatusCode)
	}
}

func httpGetRaw(t *testing.T, handler http.Handler, path string) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Result(), rec.Body.Bytes()
}
