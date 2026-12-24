package store

import (
	"context"
	"errors"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestProxmoxActionPolicyAndTaskAudit(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := New(pool)
	scoped := st.ForProject(DefaultProjectID)

	// Connection validation requires a separate action credential when actions are on.
	for _, conn := range []ProxmoxConnection{
		{Name: "No action token", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_MON", ActionsEnabled: true},
		{Name: "Shared token", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_MON", ActionTokenEnv: "PX_MON", ActionsEnabled: true},
	} {
		if _, err := scoped.CreateProxmoxConnection(ctx, conn); !errors.Is(err, ErrInvalid) {
			t.Fatalf("create %q err = %v, want ErrInvalid", conn.Name, err)
		}
	}
	conn, err := scoped.CreateProxmoxConnection(ctx, ProxmoxConnection{
		Name: "PVE", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_MON",
		ActionTokenEnv: "PX_ACTION", ActionsEnabled: true,
		AllowedVMIDs: []int{101, 102}, ActionGuestVMIDs: []int{101},
		AllowedActions: []string{"start", "shutdown", "reboot"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := scoped.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{
		{VMID: 101, Name: "web", Node: "node1", Status: "running", CPUs: 2},
		{VMID: 102, Name: "db", Node: "node1", Status: "running", CPUs: 1},
	}); err != nil {
		t.Fatal(err)
	}
	guests, err := scoped.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 2 {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	var web, db ProxmoxGuest
	for _, g := range guests {
		if g.VMID == 101 {
			web = g
		} else {
			db = g
		}
	}
	// Running guest: shutdown and reboot are available, start is not.
	actions := ProxmoxGuestAvailableActions(conn, web)
	if len(actions) != 2 || actions[0] != "shutdown" || actions[1] != "reboot" {
		t.Fatalf("running actions = %v", actions)
	}
	// Guest outside the action allowlist has no actions.
	if got := ProxmoxGuestAvailableActions(conn, db); len(got) != 0 {
		t.Fatalf("non-allowlisted actions = %v", got)
	}
	// Actions off or shared credentials disable every action.
	disabled := conn
	disabled.ActionsEnabled = false
	if got := ProxmoxGuestAvailableActions(disabled, web); len(got) != 0 {
		t.Fatalf("disabled actions = %v", got)
	}

	// A disallowed action records an audited denial row and returns a typed error.
	_, duplicate, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{
		GuestID: web.ID, Action: "start", RequestKey: "rk-denied", ActorID: "usr_1", ActorEmail: "operator@example.test",
	})
	if duplicate || err == nil {
		t.Fatalf("denied submit duplicate=%v err=%v", duplicate, err)
	}
	var denied *ProxmoxActionDeniedError
	if !errors.As(err, &denied) || denied.TaskID == "" || denied.Reason == "" {
		t.Fatalf("denied err = %#v", err)
	}
	var state, outcome, actorEmail, action string
	if err := pool.QueryRow(ctx, `SELECT state, outcome, actor_email, action FROM proxmox_tasks WHERE id = $1`, denied.TaskID).
		Scan(&state, &outcome, &actorEmail, &action); err != nil {
		t.Fatal(err)
	}
	if state != "denied" || outcome == "" || actorEmail != "operator@example.test" || action != "start" {
		t.Fatalf("denied row state=%s outcome=%q actor=%q action=%s", state, outcome, actorEmail, action)
	}
	// Submitting to a guest outside the action allowlist is also denied and audited.
	if _, _, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{
		GuestID: db.ID, Action: "reboot", ActorID: "usr_1",
	}); err == nil {
		t.Fatal("non-allowlisted guest action was accepted")
	}
	// Unknown guest and unsupported action are invalid or not found, not audited.
	if _, _, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{GuestID: "pxg_missing", Action: "start", ActorID: "usr_1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing guest err = %v", err)
	}
	if _, _, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{GuestID: web.ID, Action: "stop", ActorID: "usr_1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unsupported action err = %v", err)
	}

	// Move web to stopped so start becomes available.
	if _, err := scoped.UpdateProxmoxGuestSample(ctx, conn.ID, 101, ProxmoxGuestSampleUpdate{Status: "stopped", LastSampleAt: web.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	web, err = scoped.GetProxmoxGuest(ctx, web.ID)
	if err != nil || web.Status != "stopped" {
		t.Fatalf("web after stop = %+v (%v)", web, err)
	}
	if got := ProxmoxGuestAvailableActions(conn, web); len(got) != 1 || got[0] != "start" {
		t.Fatalf("stopped actions = %v", got)
	}

	// Submit reserves the single in-flight slot and deduplicates by request key.
	task, duplicate, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{
		GuestID: web.ID, Action: "start", RequestKey: "rk-start-1", ActorID: "usr_1", ActorEmail: "operator@example.test",
	})
	if err != nil || duplicate || task.State != "pending" || task.Action != "start" || task.RequestKey != "rk-start-1" {
		t.Fatalf("submit task=%+v duplicate=%v err=%v", task, duplicate, err)
	}
	replay, duplicate, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{
		GuestID: web.ID, Action: "start", RequestKey: "rk-start-1", ActorID: "usr_1",
	})
	if err != nil || !duplicate || replay.ID != task.ID {
		t.Fatalf("dedupe replay=%+v duplicate=%v err=%v", replay, duplicate, err)
	}
	if _, _, err := scoped.SubmitProxmoxAction(ctx, ProxmoxActionInput{
		GuestID: web.ID, Action: "start", RequestKey: "rk-start-2", ActorID: "usr_1",
	}); !errors.Is(err, ErrProxmoxActionInFlight) {
		t.Fatalf("in-flight err = %v", err)
	}
	active, err := st.ListAllActiveProxmoxTasks(ctx)
	if err != nil || len(active) != 1 || active[0].ID != task.ID {
		t.Fatalf("active tasks = %+v (%v)", active, err)
	}

	dispatched, err := scoped.MarkProxmoxTaskDispatched(ctx, task.ID, "node1", "UPID:node1:1:2:3:lxcstart:101:root@pam:")
	if err != nil || dispatched.State != "running" || dispatched.UPID == "" || dispatched.TaskNode != "node1" {
		t.Fatalf("dispatched = %+v (%v)", dispatched, err)
	}
	finished, err := scoped.FinishProxmoxTask(ctx, task.ID, "succeeded", "Task completed.")
	if err != nil || finished.State != "succeeded" || finished.FinishedAt == nil {
		t.Fatalf("finished = %+v (%v)", finished, err)
	}
	if _, err := scoped.FinishProxmoxTask(ctx, task.ID, "failed", "late"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finish terminal err = %v", err)
	}
	if _, err := scoped.FinishProxmoxTask(ctx, task.ID, "denied", "bad state"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid finish state err = %v", err)
	}

	// History is project-scoped and filterable.
	listed, err := scoped.ListProxmoxTasks(ctx, web.ID, conn.ID, 10)
	if err != nil || len(listed) != 2 {
		t.Fatalf("history = %+v (%v)", listed, err)
	}
	if listed[0].ID != task.ID || listed[1].ID != denied.TaskID {
		t.Fatalf("history order = %+v", listed)
	}
	if one, err := scoped.GetProxmoxTask(ctx, task.ID); err != nil || one.ID != task.ID {
		t.Fatalf("get task = %+v (%v)", one, err)
	}

	// Another project cannot read or submit against project A's guest/tasks.
	other := st.ForProject("proj_other_proxmox")
	if _, err := other.GetProxmoxTask(ctx, task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign get err = %v", err)
	}
	if list, err := other.ListProxmoxTasks(ctx, "", "", 10); err != nil || len(list) != 0 {
		t.Fatalf("foreign history = %+v (%v)", list, err)
	}
	if _, _, err := other.SubmitProxmoxAction(ctx, ProxmoxActionInput{GuestID: web.ID, Action: "start", ActorID: "usr_1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign submit err = %v", err)
	}

	// Explicit connection checks update only last_error, never last_poll_at.
	if err := scoped.RecordProxmoxConnectionCheck(ctx, conn.ID, "TLS certificate verification failed"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := scoped.GetProxmoxConnection(ctx, conn.ID)
	if err != nil || reloaded.LastError != "TLS certificate verification failed" || reloaded.LastPollAt != nil {
		t.Fatalf("after failed check = %+v (%v)", reloaded, err)
	}
	if err := scoped.RecordProxmoxConnectionCheck(ctx, conn.ID, ""); err != nil {
		t.Fatal(err)
	}
	reloaded, _ = scoped.GetProxmoxConnection(ctx, conn.ID)
	if reloaded.LastError != "" || reloaded.LastPollAt != nil {
		t.Fatalf("after ok check = %+v", reloaded)
	}
	if err := scoped.RecordProxmoxConnectionCheck(ctx, "pxc_missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing connection check err = %v", err)
	}
}
