package work

import (
	"context"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/proxmox"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

const (
	testMonitorToken = "monitor@pam!crowsnest=fixture-monitor-secret"
	testActionToken  = "action@pam!crowsnest=fixture-action-secret"
	testTaskUPID     = "UPID:node1:00001234:0000ABCD:67000000:lxcstart:101:root@pam:"
)

type fakePVEActionState struct {
	mu             sync.Mutex
	guestStatus    string
	actionMode     string // "", "malformed", "auth"
	taskStatus     string // running, stopped
	taskExit       string
	taskStatusAuth bool
	actionPosts    []string
	actionAuth     []string
	taskPolls      int
}

func newFakePVEActionsServer(t *testing.T, state *fakePVEActionState) (*httptest.Server, []byte) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		guestStatus, actionMode := state.guestStatus, state.actionMode
		taskStatus, taskExit, taskStatusAuth := state.taskStatus, state.taskExit, state.taskStatusAuth
		state.mu.Unlock()
		auth := r.Header.Get("Authorization")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api2/json/cluster/resources"):
			if auth != "PVEAPIToken="+testMonitorToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]any{
				{"type": "lxc", "vmid": 101, "name": "web", "node": "node1", "status": guestStatus, "maxcpu": 2, "maxmem": 2048, "maxdisk": 8000},
			}})
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/node1/lxc/101/status/current"):
			if auth != "PVEAPIToken="+testMonitorToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"status": guestStatus, "cpu": 0.1, "cpus": 2, "mem": 256, "maxmem": 2048,
				"swap": 0, "maxswap": 64, "disk": 1000, "maxdisk": 8000, "uptime": 600,
			}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api2/json/nodes/node1/lxc/101/status/"):
			state.mu.Lock()
			state.actionAuth = append(state.actionAuth, auth)
			state.actionPosts = append(state.actionPosts, r.URL.Path)
			state.mu.Unlock()
			if actionMode == "auth" {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			if auth != "PVEAPIToken="+testActionToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			if actionMode == "malformed" {
				writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"unexpected": true}})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": testTaskUPID})
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/node1/tasks/"):
			state.mu.Lock()
			state.taskPolls++
			state.mu.Unlock()
			if taskStatusAuth || auth != "PVEAPIToken="+testActionToken {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"data": nil})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"upid": testTaskUPID, "node": "node1", "type": "lxcstart", "id": "101",
				"status": taskStatus, "exitstatus": taskExit, "pid": 1234, "starttime": 67000000,
			}})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"data": nil})
		}
	})
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	return srv, caPEM
}

func newProxmoxActionsTestSetup(t *testing.T) (*store.Store, store.ProxmoxConnection, store.ProxmoxGuest, *fakePVEActionState) {
	t.Helper()
	ctx := context.Background()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES
			('proj_default', 'hosts', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	state := &fakePVEActionState{guestStatus: "stopped", taskStatus: "running"}
	srv, caPEM := newFakePVEActionsServer(t, state)
	scoped := st.ForProject(store.DefaultProjectID)
	conn, err := scoped.CreateProxmoxConnection(ctx, store.ProxmoxConnection{
		Name: "PVE actions", Origin: srv.URL, MonitorTokenEnv: "TEST_PX_MONITOR_TOKEN",
		ActionTokenEnv: "TEST_PX_ACTION_TOKEN", CACertPEM: string(caPEM), ActionsEnabled: true,
		AllowedVMIDs: []int{101}, ActionGuestVMIDs: []int{101}, AllowedActions: []string{"start", "shutdown", "reboot"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := scoped.SyncProxmoxGuests(ctx, conn.ID, []store.ProxmoxGuestUpsert{
		{VMID: 101, Name: "web", Node: "node1", Status: "stopped", CPUs: 2, MaxMemoryBytes: 2048, MaxDiskBytes: 8000},
	}); err != nil {
		t.Fatal(err)
	}
	guests, err := scoped.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 1 {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	t.Setenv("TEST_PX_MONITOR_TOKEN", testMonitorToken)
	t.Setenv("TEST_PX_ACTION_TOKEN", testActionToken)
	return st, conn, guests[0], state
}

func taskDeps(st *store.Store) Deps {
	return Deps{Store: st, AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestDispatchAndPollProxmoxAction(t *testing.T) {
	ctx := context.Background()
	st, conn, guest, state := newProxmoxActionsTestSetup(t)
	scoped := st.ForProject(store.DefaultProjectID)
	d := taskDeps(st)
	task, _, err := scoped.SubmitProxmoxAction(ctx, store.ProxmoxActionInput{
		GuestID: guest.ID, Action: "start", RequestKey: "rk-1", ActorID: "usr_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	dispatched, err := DispatchProxmoxTask(ctx, d, task)
	if err != nil || dispatched.State != "running" || dispatched.UPID != testTaskUPID || dispatched.TaskNode != "node1" {
		t.Fatalf("dispatched = %+v (%v)", dispatched, err)
	}
	state.mu.Lock()
	posts, auths := append([]string{}, state.actionPosts...), append([]string{}, state.actionAuth...)
	state.mu.Unlock()
	if len(posts) != 1 || posts[0] != "/api2/json/nodes/node1/lxc/101/status/start" {
		t.Fatalf("action posts = %v", posts)
	}
	if len(auths) != 1 || auths[0] != "PVEAPIToken="+testActionToken {
		t.Fatalf("action auth did not use separate action token: %v", auths)
	}

	// Running provider task stays active and is polled.
	resolved, err := PollProxmoxTasks(ctx, d, time.Now().UTC())
	if err != nil || len(resolved) != 0 {
		t.Fatalf("running poll resolved=%v err=%v", resolved, err)
	}
	current, err := scoped.GetProxmoxTask(ctx, task.ID)
	if err != nil || current.State != "running" {
		t.Fatalf("running task = %+v (%v)", current, err)
	}

	// Terminal OK finishes succeeded and reports the connection for reconciliation.
	state.mu.Lock()
	state.taskStatus = "stopped"
	state.taskExit = "OK"
	state.guestStatus = "running"
	state.mu.Unlock()
	resolved, err = PollProxmoxTasks(ctx, d, time.Now().UTC())
	if err != nil || !resolved[conn.ID] {
		t.Fatalf("succeeded poll resolved=%v err=%v", resolved, err)
	}
	done, err := scoped.GetProxmoxTask(ctx, task.ID)
	if err != nil || done.State != "succeeded" || done.FinishedAt == nil || done.Outcome != "Task completed." {
		t.Fatalf("finished task = %+v (%v)", done, err)
	}
	// Reconciling the guest uses the monitoring credential and sees it running.
	tracker := proxmox.NewDeltaTracker()
	if err := PollProxmoxConnection(ctx, d, conn, time.Now().UTC(), tracker); err != nil {
		t.Fatal(err)
	}
	refreshed, err := scoped.GetProxmoxGuest(ctx, guest.ID)
	if err != nil || refreshed.Status != "running" {
		t.Fatalf("reconciled guest = %+v (%v)", refreshed, err)
	}
}

func TestDispatchProxmoxActionErrorsAndUnknown(t *testing.T) {
	ctx := context.Background()
	st, conn, guest, state := newProxmoxActionsTestSetup(t)
	scoped := st.ForProject(store.DefaultProjectID)
	d := taskDeps(st)
	submitStart := func(key string) store.ProxmoxTask {
		t.Helper()
		// Reset stored guest status to stopped and finish any active task.
		if _, err := scoped.UpdateProxmoxGuestSample(ctx, conn.ID, 101, store.ProxmoxGuestSampleUpdate{Status: "stopped"}); err != nil {
			t.Fatal(err)
		}
		task, _, err := scoped.SubmitProxmoxAction(ctx, store.ProxmoxActionInput{GuestID: guest.ID, Action: "start", RequestKey: key, ActorID: "usr_1"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}

	// State changed before dispatch: nothing is sent and the task fails.
	task := submitStart("rk-state")
	state.mu.Lock()
	state.guestStatus = "running"
	state.mu.Unlock()
	updated, err := DispatchProxmoxTask(ctx, d, task)
	if err != nil || updated.State != "failed" || !strings.Contains(updated.Outcome, "state changed") {
		t.Fatalf("state changed dispatch = %+v (%v)", updated, err)
	}
	state.mu.Lock()
	if len(state.actionPosts) != 0 {
		t.Fatalf("action POST sent despite state change: %v", state.actionPosts)
	}
	state.guestStatus = "stopped"
	state.mu.Unlock()

	// A malformed provider response may have executed: task becomes unknown.
	task = submitStart("rk-unknown")
	state.mu.Lock()
	state.actionMode = "malformed"
	state.mu.Unlock()
	updated, err = DispatchProxmoxTask(ctx, d, task)
	if err != nil || updated.State != "unknown" || updated.UPID != "" || !strings.Contains(updated.Outcome, "Verify the guest state") {
		t.Fatalf("malformed dispatch = %+v (%v)", updated, err)
	}

	// A definitive auth failure is failed with a safe message, not unknown.
	task = submitStart("rk-auth")
	state.mu.Lock()
	state.actionMode = "auth"
	state.mu.Unlock()
	updated, err = DispatchProxmoxTask(ctx, d, task)
	if err != nil || updated.State != "failed" || updated.Outcome == "" || strings.Contains(updated.Outcome, "fixture-action-secret") {
		t.Fatalf("auth dispatch = %+v (%v)", updated, err)
	}
	state.mu.Lock()
	state.actionMode = ""
	state.mu.Unlock()

	// Provider task failure text is captured as a failed outcome.
	task = submitStart("rk-exit")
	dispatched, err := DispatchProxmoxTask(ctx, d, task)
	if err != nil || dispatched.State != "running" {
		t.Fatalf("dispatch = %+v (%v)", dispatched, err)
	}
	state.mu.Lock()
	state.taskStatus = "stopped"
	state.taskExit = "CT is not running"
	state.mu.Unlock()
	resolved, err := PollProxmoxTasks(ctx, d, time.Now().UTC())
	if err != nil || !resolved[conn.ID] {
		t.Fatalf("failed task poll resolved=%v err=%v", resolved, err)
	}
	done, err := scoped.GetProxmoxTask(ctx, task.ID)
	if err != nil || done.State != "failed" || !strings.Contains(done.Outcome, "CT is not running") {
		t.Fatalf("failed task = %+v (%v)", done, err)
	}

	// Task status auth failure finishes the task as failed rather than wedging it.
	task = submitStart("rk-status-auth")
	if _, err := DispatchProxmoxTask(ctx, d, task); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	state.taskStatusAuth = true
	state.taskStatus = "running"
	state.mu.Unlock()
	_, err = PollProxmoxTasks(ctx, d, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	done, err = scoped.GetProxmoxTask(ctx, task.ID)
	if err != nil || done.State != "failed" || !strings.Contains(done.Outcome, "rejected the action credential") {
		t.Fatalf("status auth task = %+v (%v)", done, err)
	}
	state.mu.Lock()
	state.taskStatusAuth = false
	state.mu.Unlock()

	// An abandoned pending dispatch becomes unknown after one minute.
	task = submitStart("rk-stale")
	if _, err := st.DB().Exec(ctx, `UPDATE proxmox_tasks SET created_at = now() - interval '2 minutes' WHERE id = $1`, task.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err = PollProxmoxTasks(ctx, d, time.Now().UTC())
	if err != nil || !resolved[conn.ID] {
		t.Fatalf("stale pending resolved=%v err=%v", resolved, err)
	}
	done, err = scoped.GetProxmoxTask(ctx, task.ID)
	if err != nil || done.State != "unknown" || !strings.Contains(done.Outcome, "Verify the guest state") {
		t.Fatalf("stale pending task = %+v (%v)", done, err)
	}
}

func TestProxmoxPollerTickPollsTasksAndReconciles(t *testing.T) {
	ctx := context.Background()
	st, conn, guest, state := newProxmoxActionsTestSetup(t)
	scoped := st.ForProject(store.DefaultProjectID)
	if _, _, err := scoped.SubmitProxmoxAction(ctx, store.ProxmoxActionInput{
		GuestID: guest.ID, Action: "start", RequestKey: "rk-tick", ActorID: "usr_1",
	}); err != nil {
		t.Fatal(err)
	}
	// Insert a running task directly so Tick reconciles without API dispatch.
	tasks, err := scoped.ListProxmoxTasks(ctx, guest.ID, "", 1)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks = %+v (%v)", tasks, err)
	}
	if _, err := scoped.MarkProxmoxTaskDispatched(ctx, tasks[0].ID, "node1", testTaskUPID); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	state.taskStatus = "stopped"
	state.taskExit = "OK"
	state.guestStatus = "running"
	state.mu.Unlock()
	p := NewProxmoxPoller()
	d := taskDeps(st)
	p.Tick(ctx, d, time.Now().UTC())
	// Wait briefly for the async connection poll to complete.
	deadline := time.Now().Add(3 * time.Second)
	for {
		refreshed, err := scoped.GetProxmoxGuest(ctx, guest.ID)
		if err == nil && refreshed.Status == "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("guest was not reconciled after terminal task: %+v (%v)", refreshed, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	task, err := scoped.GetProxmoxTask(ctx, tasks[0].ID)
	if err != nil || task.State != "succeeded" {
		t.Fatalf("task = %+v (%v)", task, err)
	}
	if conn.ID == "" {
		t.Fatal("missing connection")
	}
}
