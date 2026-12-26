package work

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/proxmox"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// DispatchProxmoxTask re-resolves the guest with the monitoring credential,
// dispatches the allow-listed action with the separate action credential and
// stores the provider UPID. Ambiguous requests become unknown rather than
// failed so an operator verifies provider state before retrying.
func DispatchProxmoxTask(ctx context.Context, d Deps, task store.ProxmoxTask) (store.ProxmoxTask, error) {
	if d.Store == nil {
		return task, store.ErrInvalid
	}
	scoped := d.Store.ForProject(task.ProjectID)
	writeCtx := store.WithProject(ctx, task.ProjectID)
	conn, err := scoped.GetProxmoxConnection(writeCtx, task.ConnectionID)
	if err != nil {
		return task, err
	}
	guest, err := scoped.GetProxmoxGuest(writeCtx, task.GuestID)
	if err != nil {
		return task, err
	}
	finish := func(state, outcome string) (store.ProxmoxTask, error) {
		updated, ferr := scoped.FinishProxmoxTask(writeCtx, task.ID, state, outcome)
		if ferr != nil {
			d.logWarn("finish proxmox task", "task", task.ID, "error", ferr)
			return task, ferr
		}
		return updated, nil
	}

	actionID, actionSecret, err := parseProxmoxTokenRef(conn.ActionTokenEnv)
	if err != nil {
		return finish("failed", err.Error())
	}
	monitorID, monitorSecret, err := parseProxmoxTokenRef(conn.MonitorTokenEnv)
	if err != nil {
		return finish("failed", err.Error())
	}
	monitorClient, err := proxmox.NewClient(proxmox.Config{
		Origin: conn.Origin, TokenID: monitorID, TokenSecret: monitorSecret,
		ClusterCAPEM: []byte(conn.CACertPEM), Timeout: 10 * time.Second, AllowPrivate: d.AllowPrivate,
	})
	if err != nil {
		return finish("failed", err.Error())
	}
	items, err := monitorClient.DiscoverLXC(writeCtx, proxmox.Filter{AllowedVMIDs: conn.AllowedVMIDs, AllowedPool: conn.AllowedPool})
	if err != nil {
		return finish("failed", "Could not refresh guest state before dispatch: "+err.Error())
	}
	var current *store.ProxmoxGuest
	for i := range items {
		if items[i].VMID == guest.VMID {
			fresh := guest
			fresh.Node = items[i].Node
			fresh.Status = items[i].Status
			current = &fresh
			break
		}
	}
	if current == nil {
		return finish("failed", "The guest is no longer in the connection scope.")
	}
	if !actionAvailable(store.ProxmoxGuestAvailableActions(conn, *current), task.Action) {
		return finish("failed", "The guest state changed before dispatch; "+guestActionStateMessage(task.Action, current.Status))
	}
	actionClient, err := proxmox.NewClient(proxmox.Config{
		Origin: conn.Origin, TokenID: actionID, TokenSecret: actionSecret,
		ClusterCAPEM: []byte(conn.CACertPEM), Timeout: 10 * time.Second, AllowPrivate: d.AllowPrivate,
	})
	if err != nil {
		return finish("failed", err.Error())
	}
	upid, err := actionClient.LXCStatusAction(writeCtx, current.Node, guest.VMID, task.Action)
	if err != nil {
		if proxmoxActionOutcomeAmbiguous(err) {
			return finish("unknown", "The action request may have reached Proxmox but no task id came back. Verify the guest state before another attempt.")
		}
		return finish("failed", err.Error())
	}
	updated, err := scoped.MarkProxmoxTaskDispatched(writeCtx, task.ID, current.Node, upid)
	if err != nil {
		return task, err
	}
	return updated, nil
}

func actionAvailable(actions []string, action string) bool {
	for _, a := range actions {
		if a == action {
			return true
		}
	}
	return false
}

func guestActionStateMessage(action, status string) string {
	if status == "" {
		status = "unknown"
	}
	switch action {
	case "start":
		if status == "running" {
			return "the guest is already running."
		}
		return "only a stopped guest can be started."
	case "shutdown", "reboot":
		return "the guest must be running for " + action + "."
	default:
		return "the action is not available."
	}
}

// proxmoxActionOutcomeAmbiguous reports whether an action request may have
// reached Proxmox before the failure.
func proxmoxActionOutcomeAmbiguous(err error) bool {
	var pe *proxmox.Error
	if !errors.As(err, &pe) {
		return false
	}
	switch pe.Kind {
	case proxmox.KindTimeout, proxmox.KindTransport, proxmox.KindCanceled,
		proxmox.KindMalformed, proxmox.KindTooLarge, proxmox.KindRedirect:
		return true
	default:
		return false
	}
}

// PollProxmoxTasks polls provider task status for active tasks, expires
// abandoned pending dispatches and finishes terminal tasks with a sanitized
// outcome. It returns the connection ids whose guest state should be
// reconciled by the next poll.
func PollProxmoxTasks(ctx context.Context, d Deps, now time.Time) (map[string]bool, error) {
	resolved := map[string]bool{}
	if d.Store == nil {
		return resolved, store.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tasks, err := d.Store.ListAllActiveProxmoxTasks(ctx)
	if err != nil {
		return resolved, err
	}
	for _, task := range tasks {
		if ctx.Err() != nil {
			return resolved, ctx.Err()
		}
		scoped := d.Store.ForProject(task.ProjectID)
		writeCtx := store.WithProject(ctx, task.ProjectID)
		finish := func(state, outcome string) {
			if _, err := scoped.FinishProxmoxTask(writeCtx, task.ID, state, outcome); err != nil && !errors.Is(err, store.ErrNotFound) {
				d.logWarn("finish proxmox task", "task", task.ID, "error", err)
				return
			}
			resolved[task.ConnectionID] = true
		}
		if task.UPID == "" {
			if task.State == "pending" && now.Sub(task.CreatedAt) >= time.Minute {
				finish("unknown", "The action dispatch did not complete. Verify the guest state before another attempt.")
			}
			continue
		}
		conn, err := scoped.GetProxmoxConnection(writeCtx, task.ConnectionID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				finish("failed", "The Proxmox connection no longer exists.")
			} else {
				d.logWarn("load proxmox task connection", "task", task.ID, "error", err)
			}
			continue
		}
		actionID, actionSecret, err := parseProxmoxTokenRef(conn.ActionTokenEnv)
		if err != nil {
			finish("failed", "The action credential is not configured.")
			continue
		}
		client, err := proxmox.NewClient(proxmox.Config{
			Origin: conn.Origin, TokenID: actionID, TokenSecret: actionSecret,
			ClusterCAPEM: []byte(conn.CACertPEM), Timeout: 10 * time.Second, AllowPrivate: d.AllowPrivate,
		})
		if err != nil {
			finish("failed", err.Error())
			continue
		}
		status, err := client.TaskStatus(writeCtx, task.TaskNode, task.UPID)
		if err != nil {
			switch proxmox.KindOf(err) {
			case proxmox.KindAuth:
				finish("failed", "Proxmox rejected the action credential while checking task status.")
			case proxmox.KindNotFound:
				finish("failed", "Proxmox no longer reports this task.")
			default:
				d.logWarn("poll proxmox task status", "task", task.ID, "error", err)
			}
			continue
		}
		if !status.Terminal() {
			continue
		}
		if status.Succeeded() {
			finish("succeeded", "Task completed.")
			continue
		}
		outcome := strings.TrimSpace(status.ExitStatus)
		if outcome == "" {
			outcome = "task failed"
		}
		finish("failed", "Proxmox reported: "+outcome)
	}
	return resolved, nil
}
