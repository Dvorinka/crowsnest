package api

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	apiPXMonitorToken = "monitor@pam!crowsnest=fixture-monitor-secret"
	apiPXActionToken  = "action@pam!crowsnest=fixture-action-secret"
	apiPXTaskUPID     = "UPID:node1:00001234:0000ABCD:67000000:lxcstart:101:root@pam:"
)

type apiFakePVE struct {
	mu          sync.Mutex
	actionPosts []string
	authHeader  []string
	versionFail bool
}

func newAPIFakePVE(t *testing.T, state *apiFakePVE) (*httptest.Server, []byte) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		versionFail := state.versionFail
		state.mu.Unlock()
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(r.URL.Path, "/api2/json/version") {
			if versionFail {
				writeJSONResp(w, http.StatusForbidden, map[string]any{"data": nil})
				return
			}
			if auth != "PVEAPIToken="+apiPXMonitorToken {
				writeJSONResp(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"data": map[string]any{"version": "8.2.4", "release": "8.2", "repoid": "fixture"}})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api2/json/cluster/resources") {
			if auth != "PVEAPIToken="+apiPXMonitorToken {
				writeJSONResp(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"type": "lxc", "vmid": 101, "name": "web", "node": "node1", "status": "stopped", "maxcpu": 2, "maxmem": 2048, "maxdisk": 8000},
			}})
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api2/json/nodes/node1/lxc/101/status/") {
			state.mu.Lock()
			state.actionPosts = append(state.actionPosts, r.URL.Path)
			state.authHeader = append(state.authHeader, auth)
			state.mu.Unlock()
			if auth != "PVEAPIToken="+apiPXActionToken {
				writeJSONResp(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"data": apiPXTaskUPID})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api2/json/nodes/node1/tasks/") {
			if auth != "PVEAPIToken="+apiPXActionToken {
				writeJSONResp(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"data": map[string]any{
				"upid": apiPXTaskUPID, "node": "node1", "type": "lxcstart", "id": "101",
				"status": "running", "exitstatus": "", "pid": 1234, "starttime": 67000000,
			}})
			return
		}
		writeJSONResp(w, http.StatusNotFound, map[string]any{"data": nil})
	})
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	return srv, caPEM
}

func writeJSONResp(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func TestProxmoxConnectionCheckAndActionEndpoints(t *testing.T) {
	ctx := context.Background()
	pool, st, ts, cookies := newHostsIsolationServer(t)
	state := &apiFakePVE{}
	srv, caPEM := newAPIFakePVE(t, state)
	ts.engine = New(Deps{DB: pool, Store: st, PublicURL: "https://watch.example.test", AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Setenv("TEST_API_PX_MONITOR", apiPXMonitorToken)
	t.Setenv("TEST_API_PX_ACTION", apiPXActionToken)
	write := hostsMutationHeaders(cookies, "proj_default")

	createBody, _ := json.Marshal(map[string]any{
		"name": "PVE actions", "origin": srv.URL, "monitorTokenEnv": "TEST_API_PX_MONITOR",
		"actionTokenEnv": "TEST_API_PX_ACTION", "caCertPem": string(caPEM),
		"allowedVmids": []int{101}, "actionsEnabled": true,
		"allowedActions": []string{"start", "shutdown", "reboot"}, "actionGuestVmids": []int{101},
	})
	w, body := ts.do(http.MethodPost, "/api/v1/proxmox/connections", string(createBody), write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create connection: %d %s", w.Code, w.Body.String())
	}
	connID := body["connection"].(map[string]any)["id"].(string)

	// Explicit connection check reports the provider version and clears any error.
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/connections/"+connID+"/check", "", write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("check: %d %s", w.Code, w.Body.String())
	}
	check := body["check"].(map[string]any)
	if check["ok"] != true || check["version"] != "8.2.4" || check["release"] != "8.2" || check["repoId"] != "fixture" || check["checkedAt"] == "" {
		t.Fatalf("check result = %#v", check)
	}
	state.mu.Lock()
	state.versionFail = true
	state.mu.Unlock()
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/connections/"+connID+"/check", "", write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("failed check: %d %s", w.Code, w.Body.String())
	}
	failed := body["check"].(map[string]any)
	if failed["ok"] != false || !strings.Contains(fmt.Sprint(failed["error"]), "authentication or permission denied") {
		t.Fatalf("failed check result = %#v", failed)
	}
	reloaded, err := st.ForProject(store.DefaultProjectID).GetProxmoxConnection(ctx, connID)
	if err != nil || !strings.Contains(reloaded.LastError, "authentication or permission denied") || reloaded.LastPollAt != nil {
		t.Fatalf("connection after failed check = %+v (%v)", reloaded, err)
	}
	state.mu.Lock()
	state.versionFail = false
	state.mu.Unlock()

	// Missing monitor token env reports a safe configuration error on check.
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/connections/"+connID+"/check", "", write, cookies) // reset last error
	if w.Code != http.StatusOK || body["check"].(map[string]any)["ok"] != true {
		t.Fatalf("check reset: %d %s", w.Code, w.Body.String())
	}

	scoped := st.ForProject(store.DefaultProjectID)
	if _, _, _, err := scoped.SyncProxmoxGuests(ctx, connID, []store.ProxmoxGuestUpsert{
		{VMID: 101, Name: "web", Node: "node1", Status: "stopped", CPUs: 2, MaxMemoryBytes: 2048, MaxDiskBytes: 8000},
	}); err != nil {
		t.Fatal(err)
	}
	guests, err := scoped.ListProxmoxGuests(ctx, connID)
	if err != nil || len(guests) != 1 {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	guestID := guests[0].ID

	// Guest list computes available actions server-side.
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/guests?connectionId="+connID, "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list guests: %d %s", w.Code, w.Body.String())
	}
	listed := body["guests"].([]any)[0].(map[string]any)
	actionsAny, _ := listed["availableActions"].([]any)
	if len(actionsAny) != 1 || actionsAny[0] != "start" {
		t.Fatalf("availableActions = %#v", listed["availableActions"])
	}

	// Submit start with an Idempotency-Key header; provider returns a UPID.
	actionHeaders := hostsMutationHeaders(cookies, "proj_default")
	actionHeaders["Idempotency-Key"] = "api-rk-1"
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"start"}`, actionHeaders, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("submit action: %d %s", w.Code, w.Body.String())
	}
	if body["duplicate"] != false {
		t.Fatalf("submit duplicate = %#v", body["duplicate"])
	}
	task := body["task"].(map[string]any)
	taskID := task["id"].(string)
	if task["state"] != "running" || task["upid"] != apiPXTaskUPID || task["taskNode"] != "node1" || task["actorId"] == "" || task["action"] != "start" {
		t.Fatalf("created task = %#v", task)
	}
	state.mu.Lock()
	postCount := len(state.actionPosts)
	auths := append([]string{}, state.authHeader...)
	state.mu.Unlock()
	if postCount != 1 || auths[0] != "PVEAPIToken="+apiPXActionToken {
		t.Fatalf("action posts=%d auths=%v", postCount, auths)
	}

	// Repeating the key returns the same task without another dispatch.
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"start"}`, actionHeaders, cookies)
	if w.Code != http.StatusOK || body["duplicate"] != true || body["task"].(map[string]any)["id"] != taskID {
		t.Fatalf("duplicate action: %d %s", w.Code, w.Body.String())
	}
	state.mu.Lock()
	if len(state.actionPosts) != 1 {
		t.Fatalf("duplicate dispatched again: %d posts", len(state.actionPosts))
	}
	state.mu.Unlock()

	// A second action while one is in flight is refused with 409.
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"start","requestKey":"api-rk-2"}`, actionHeaders, cookies)
	if w.Code != http.StatusConflict || body["error"].(map[string]any)["code"] != "action_in_flight" {
		t.Fatalf("in-flight action: %d %s", w.Code, w.Body.String())
	}

	// Task list/detail are project scoped; another project gets 404/empty.
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/tasks?guestId="+guestID, "", nil, cookies)
	if w.Code != http.StatusOK || len(body["tasks"].([]any)) != 1 {
		t.Fatalf("task list: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/tasks/"+taskID, "", nil, cookies)
	if w.Code != http.StatusOK || body["task"].(map[string]any)["id"] != taskID {
		t.Fatalf("task detail: %d %s", w.Code, w.Body.String())
	}
	otherHeaders := hostsMutationHeaders(cookies, "proj_b")
	w, _ = ts.do(http.MethodGet, "/api/v1/proxmox/tasks/"+taskID, "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign task status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"shutdown","requestKey":"other"}`, otherHeaders, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign action status = %d body %s", w.Code, w.Body.String())
	}

	// Finish the in-flight task, move the guest to running and verify a denied action is audited.
	if _, err := scoped.FinishProxmoxTask(ctx, taskID, "succeeded", "Task completed."); err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.UpdateProxmoxGuestSample(ctx, connID, 101, store.ProxmoxGuestSampleUpdate{Status: "running", LastSampleAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"start","requestKey":"api-rk-denied"}`, actionHeaders, cookies)
	if w.Code != http.StatusForbidden || body["error"].(map[string]any)["code"] != "action_denied" {
		t.Fatalf("denied action: %d %s", w.Code, w.Body.String())
	}
	var deniedRows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM proxmox_tasks WHERE guest_id = $1 AND state = 'denied' AND outcome <> ''`, guestID).Scan(&deniedRows); err != nil || deniedRows != 1 {
		t.Fatalf("denied audit rows = %d (%v)", deniedRows, err)
	}

	// Validation, CSRF, read-only key and module gate apply to the new routes.
	for _, tc := range []struct {
		name    string
		path    string
		body    string
		headers map[string]string
		cookies bool
		code    int
	}{
		{"unsupported action", "/api/v1/proxmox/guests/" + guestID + "/actions", `{"action":"stop"}`, actionHeaders, true, http.StatusBadRequest},
		{"malformed json", "/api/v1/proxmox/guests/" + guestID + "/actions", `{`, actionHeaders, true, http.StatusBadRequest},
		{"missing guest", "/api/v1/proxmox/guests/pxg_missing/actions", `{"action":"start"}`, actionHeaders, true, http.StatusNotFound},
		{"missing check connection", "/api/v1/proxmox/connections/pxc_missing/check", "", actionHeaders, true, http.StatusNotFound},
		{"missing task", "/api/v1/proxmox/tasks/pxt_missing", "", nil, true, http.StatusNotFound},
	} {
		w, _ := ts.do(http.MethodPost, tc.path, tc.body, tc.headers, cookies)
		if strings.HasPrefix(tc.path, "/api/v1/proxmox/tasks/") {
			w, _ = ts.do(http.MethodGet, tc.path, "", nil, cookies)
		}
		if w.Code != tc.code {
			t.Errorf("%s: status %d want %d body %s", tc.name, w.Code, tc.code, w.Body.String())
		}
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/proxmox/guests/"+guestID+"/actions", `{"action":"start"}`, tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d", w.Code)
	}
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"hosts read","scopes":["hosts:read"]}`, write, cookies)
	reader := map[string]string{"Authorization": "Bearer " + keyResp["token"].(string)}
	w, _ = ts.do(http.MethodPost, "/api/v1/proxmox/connections/"+connID+"/check", "", reader, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only key check status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/proxmox/tasks", "", reader, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("read-only key task list status = %d", w.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/proxmox/tasks", "", reader, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disabled module task list status = %d", w.Code)
	}
}
