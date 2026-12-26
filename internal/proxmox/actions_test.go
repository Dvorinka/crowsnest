package proxmox

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

const testUPID = "UPID:node1:00001234:0000ABCD:67000000:lxcstart:101:root@pam:"

func TestLXCStatusActionDispatch(t *testing.T) {
	var mu sync.Mutex
	var gotMethod, gotPath, gotAuth, gotQuery string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		mu.Unlock()
		if r.Header.Get("Authorization") != "PVEAPIToken="+testTokenID+"="+testTokenSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api2/json/nodes/node1/lxc/101/status/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": testUPID})
		case "/api2/json/nodes/node1/lxc/101/status/reboot":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": "not-a-upid"})
		case "/api2/json/nodes/node1/lxc/101/status/shutdown":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	srv, caPEM := newFakePVE(t, handler)
	client := newTestClient(t, srv, caPEM, nil)

	upid, err := client.LXCStatusAction(context.Background(), "node1", 101, "start")
	if err != nil || upid != testUPID {
		t.Fatalf("LXCStatusAction = %q (%v)", upid, err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api2/json/nodes/node1/lxc/101/status/start" ||
		gotAuth != "PVEAPIToken="+testTokenID+"="+testTokenSecret || gotQuery != "" {
		t.Fatalf("request method=%s path=%s query=%q auth=%q", gotMethod, gotPath, gotQuery, gotAuth)
	}

	// Rejected requests and malformed UPIDs classify safely.
	if _, err := client.LXCStatusAction(context.Background(), "node1", 101, "shutdown"); KindOf(err) != KindAuth {
		t.Fatalf("shutdown err = %v kind=%s", err, KindOf(err))
	}
	if _, err := client.LXCStatusAction(context.Background(), "node1", 101, "reboot"); KindOf(err) != KindMalformed {
		t.Fatalf("malformed upid err = %v kind=%s", err, KindOf(err))
	}
	for _, tc := range []struct {
		node   string
		vmid   int
		action string
	}{
		{"node1", 101, "stop"},
		{"node1", 101, "reset"},
		{"node1", 101, "shutdown; reboot"},
		{"bad/node", 101, "start"},
		{"node1", 0, "start"},
		{"node1", -1, "start"},
		{"node1", maxVMID + 1, "start"},
	} {
		if _, err := client.LXCStatusAction(context.Background(), tc.node, tc.vmid, tc.action); err == nil {
			t.Errorf("LXCStatusAction(%q,%d,%q) should be rejected before request", tc.node, tc.vmid, tc.action)
		}
	}
}

func TestTaskStatusPolling(t *testing.T) {
	var statusPayload map[string]any
	var gotPath string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "PVEAPIToken="+testTokenID+"="+testTokenSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": statusPayload})
	})
	srv, caPEM := newFakePVE(t, handler)
	client := newTestClient(t, srv, caPEM, nil)

	statusPayload = map[string]any{
		"upid": testUPID, "node": "node1", "type": "lxcstart", "id": "101",
		"status": "running", "exitstatus": "", "pid": 4660, "starttime": 1728053248,
	}
	ts, err := client.TaskStatus(context.Background(), "node1", testUPID)
	if err != nil || ts.Status != "running" || ts.Terminal() || ts.Succeeded() || ts.PID != 0x1234 || ts.Type != "lxcstart" {
		t.Fatalf("running status = %+v (%v)", ts, err)
	}
	if !strings.Contains(gotPath, "/api2/json/nodes/node1/tasks/") || !strings.HasSuffix(gotPath, "/status") {
		t.Fatalf("task status path = %q", gotPath)
	}

	statusPayload["status"] = "stopped"
	statusPayload["exitstatus"] = "OK"
	ts, err = client.TaskStatus(context.Background(), "node1", testUPID)
	if err != nil || !ts.Terminal() || !ts.Succeeded() || ts.ExitStatus != "OK" {
		t.Fatalf("succeeded status = %+v (%v)", ts, err)
	}

	statusPayload["exitstatus"] = "guest shutdown timed out"
	ts, err = client.TaskStatus(context.Background(), "node1", testUPID)
	if err != nil || !ts.Terminal() || ts.Succeeded() || ts.ExitStatus != "guest shutdown timed out" {
		t.Fatalf("failed status = %+v (%v)", ts, err)
	}

	statusPayload["status"] = "queued"
	if _, err := client.TaskStatus(context.Background(), "node1", testUPID); KindOf(err) != KindMalformed {
		t.Fatalf("unknown status err = %v kind=%s", err, KindOf(err))
	}
	for _, tc := range []struct{ node, upid string }{
		{"bad/node", testUPID},
		{"node1", ""},
		{"node1", "not-a-upid"},
		{"node1", "UPID:bad id"},
		{"node1", "UPID:" + strings.Repeat("a", 600)},
	} {
		if _, err := client.TaskStatus(context.Background(), tc.node, tc.upid); err == nil {
			t.Errorf("TaskStatus(%q,%q) should be rejected before request", tc.node, tc.upid)
		}
	}

	// Non-2xx and auth failures keep their classification.
	statusPayload = map[string]any{"status": "running"}
	badAuth := newTestClient(t, srv, caPEM, func(c *Config) {
		c.TokenID = "wrong@pam!token"
	})
	if _, err := badAuth.TaskStatus(context.Background(), "node1", testUPID); KindOf(err) != KindAuth {
		t.Fatalf("auth err = %v kind=%s", err, KindOf(err))
	}
}
