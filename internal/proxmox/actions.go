package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// LXCStatusActions are the only power actions the client dispatches. Forced
// stop, backups, migration and configuration changes are deliberately absent.
var lxcStatusActions = map[string]bool{"start": true, "shutdown": true, "reboot": true}

// TaskStatus is the provider state of one Proxmox worker task (UPID).
type TaskStatus struct {
	UPID       string
	Node       string
	Type       string
	ID         string
	Status     string // running | stopped
	ExitStatus string // OK on success, otherwise the provider error text
	PID        int
	StartTime  int64
}

// Terminal reports whether the provider task stopped.
func (t TaskStatus) Terminal() bool { return t.Status == "stopped" }

// Succeeded reports whether the terminal provider task completed with OK.
func (t TaskStatus) Succeeded() bool { return t.Terminal() && t.ExitStatus == "OK" }

func validUPID(upid string) bool {
	if len(upid) == 0 || len(upid) > 512 || !strings.HasPrefix(upid, "UPID:") {
		return false
	}
	for _, r := range upid {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == ':', r == '.', r == '-', r == '_', r == '@':
		default:
			return false
		}
	}
	return true
}

// post performs one fixed-input POST under /api2/json and decodes the
// {"data": ...} envelope into out. No caller-supplied parameters are sent.
func (c *Client) post(ctx context.Context, path string, out any) error {
	op := "POST " + path
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+apiPrefix+path, nil)
	if err != nil {
		return &Error{Kind: KindTransport, Op: op, Err: err}
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.tokenID+"="+c.tokenSecret)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return classifyError(op, ctx, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBodyBytes+1))
	if err != nil {
		return classifyError(op, ctx, err)
	}
	if int64(len(raw)) > c.maxBodyBytes {
		return &Error{Kind: KindTooLarge, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("response body exceeds %d bytes", c.maxBodyBytes)}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Kind: statusKind(resp.StatusCode), Op: op, Status: resp.StatusCode}
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("decode response envelope: %w", err)}
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: errors.New("response carries no data")}
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return &Error{Kind: KindMalformed, Op: op, Status: resp.StatusCode, Err: fmt.Errorf("decode response data: %w", err)}
		}
	}
	return nil
}

// LXCStatusAction dispatches start, shutdown (graceful) or reboot for one
// LXC guest and returns the provider task UPID. Node, VMID and action are
// validated before any request is made; no parameters are accepted.
func (c *Client) LXCStatusAction(ctx context.Context, node string, vmid int, action string) (string, error) {
	if !validNodeName(node) {
		return "", fmt.Errorf("proxmox: invalid node name %q", node)
	}
	if vmid <= 0 || vmid > maxVMID {
		return "", fmt.Errorf("proxmox: invalid vmid %d", vmid)
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if !lxcStatusActions[action] {
		return "", errors.New("proxmox: unsupported guest action")
	}
	path := "/nodes/" + url.PathEscape(node) + "/lxc/" + strconv.Itoa(vmid) + "/status/" + action
	var upid string
	if err := c.post(ctx, path, &upid); err != nil {
		return "", err
	}
	upid = strings.TrimSpace(upid)
	if !validUPID(upid) {
		return "", &Error{Kind: KindMalformed, Op: "POST " + path, Err: errors.New("response task id is not a valid UPID")}
	}
	return upid, nil
}

// TaskStatus reads one provider task at /nodes/{node}/tasks/{upid}/status.
// Callers pass the node returned when the task was created even if the guest
// moved afterwards.
func (c *Client) TaskStatus(ctx context.Context, node, upid string) (TaskStatus, error) {
	if !validNodeName(node) {
		return TaskStatus{}, fmt.Errorf("proxmox: invalid node name %q", node)
	}
	upid = strings.TrimSpace(upid)
	if !validUPID(upid) {
		return TaskStatus{}, errors.New("proxmox: invalid task id")
	}
	path := "/nodes/" + url.PathEscape(node) + "/tasks/" + url.PathEscape(upid) + "/status"
	var data struct {
		UPID       string `json:"upid"`
		Node       string `json:"node"`
		Type       string `json:"type"`
		ID         string `json:"id"`
		Status     string `json:"status"`
		ExitStatus string `json:"exitstatus"`
		PID        intish `json:"pid"`
		StartTime  intish `json:"starttime"`
	}
	if err := c.get(ctx, path, nil, &data); err != nil {
		return TaskStatus{}, err
	}
	status := strings.ToLower(strings.TrimSpace(data.Status))
	if status != "running" && status != "stopped" {
		return TaskStatus{}, &Error{Kind: KindMalformed, Op: "GET " + path, Err: errors.New("task status is not running or stopped")}
	}
	ts := TaskStatus{
		UPID:       strings.TrimSpace(data.UPID),
		Node:       strings.TrimSpace(data.Node),
		Type:       strings.TrimSpace(data.Type),
		ID:         strings.TrimSpace(data.ID),
		Status:     status,
		ExitStatus: strings.TrimSpace(data.ExitStatus),
		PID:        clampInt(int(data.PID)),
		StartTime:  int64(data.StartTime),
	}
	if ts.UPID == "" {
		ts.UPID = upid
	}
	if ts.Node == "" {
		ts.Node = node
	}
	return ts, nil
}
