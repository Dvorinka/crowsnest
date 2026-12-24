package proxmox

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestStatus(t *testing.T) {
	var requests atomic.Int32
	var gotPath string
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"status":"running","cpu":0.25,"cpus":2,"mem":134217728,"maxmem":536870912,"swap":1024,"maxswap":536870912,"disk":1073741824,"maxdisk":8589934592,"diskread":1000,"diskwrite":2000,"netin":3000,"netout":4000,"uptime":3600}}`)
	}))
	c := newTestClient(t, srv, caPEM, nil)

	st, err := c.Status(t.Context(), "pve1", 100)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if gotPath != "/api2/json/nodes/pve1/lxc/100/status/current" {
		t.Errorf("path = %q", gotPath)
	}
	if st.Node != "pve1" || st.VMID != 100 || st.Status != "running" {
		t.Errorf("identity = %+v", st)
	}
	if st.CPUs != 2 || st.CPU != 0.25 {
		t.Errorf("cpu = %+v", st)
	}
	if st.MemoryUsedBytes != 134217728 || st.MemoryMaxBytes != 536870912 ||
		st.SwapUsedBytes != 1024 || st.SwapMaxBytes != 536870912 ||
		st.DiskUsedBytes != 1073741824 || st.DiskMaxBytes != 8589934592 {
		t.Errorf("memory/swap/disk = %+v", st)
	}
	if st.NetInBytes != 3000 || st.NetOutBytes != 4000 ||
		st.DiskReadBytes != 1000 || st.DiskWriteBytes != 2000 || !st.CountersValid {
		t.Errorf("counters = %+v", st)
	}
	if st.UptimeSeconds != 3600 {
		t.Errorf("uptime = %d", st.UptimeSeconds)
	}
	if age := time.Since(st.Timestamp); age < 0 || age > time.Minute {
		t.Errorf("timestamp = %v", st.Timestamp)
	}

	// Invalid inputs fail before any HTTP request.
	before := requests.Load()
	for _, tc := range []struct {
		node string
		vmid int
	}{
		{"", 100},
		{"pve/1", 100},
		{"pve 1", 100},
		{"pve1", 0},
		{"pve1", -5},
		{"pve1", 1000000000},
	} {
		if _, err := c.Status(t.Context(), tc.node, tc.vmid); err == nil {
			t.Errorf("Status(%q, %d): expected error", tc.node, tc.vmid)
		}
	}
	if got := requests.Load(); got != before {
		t.Errorf("invalid inputs triggered %d HTTP requests", got-before)
	}
}

func TestStatusStoppedAndPartialCounters(t *testing.T) {
	cases := []struct {
		name         string
		body         string
		wantStatus   string
		wantCounters bool
	}{
		{
			name:         "stopped",
			body:         `{"data":{"status":"stopped","cpus":2,"maxmem":536870912,"maxdisk":8589934592,"uptime":0}}`,
			wantStatus:   "stopped",
			wantCounters: false,
		},
		{
			name:         "null counters",
			body:         `{"data":{"status":"running","cpu":0.1,"cpus":2,"mem":1,"maxmem":2,"disk":1,"maxdisk":2,"netin":null,"netout":null,"diskread":null,"diskwrite":null,"uptime":10}}`,
			wantStatus:   "running",
			wantCounters: false,
		},
		{
			name:         "partial counters",
			body:         `{"data":{"status":"running","cpus":1,"netin":5,"netout":6,"diskread":7,"uptime":10}}`,
			wantStatus:   "running",
			wantCounters: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tc.body)
			}))
			c := newTestClient(t, srv, caPEM, nil)
			st, err := c.Status(t.Context(), "pve1", 100)
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if st.Status != tc.wantStatus {
				t.Errorf("status = %q, want %q", st.Status, tc.wantStatus)
			}
			if st.CountersValid != tc.wantCounters {
				t.Errorf("CountersValid = %v, want %v", st.CountersValid, tc.wantCounters)
			}
		})
	}
}

func TestStatusPathEscaping(t *testing.T) {
	if got := statusPath("pve1", 100); got != "/nodes/pve1/lxc/100/status/current" {
		t.Errorf("statusPath = %q", got)
	}
	if got := statusPath("my node", 100); got != "/nodes/my%20node/lxc/100/status/current" {
		t.Errorf("statusPath escape = %q", got)
	}
}
