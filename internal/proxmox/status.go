package proxmox

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// maxVMID is the largest VMID Proxmox accepts by default.
const maxVMID = 999999999

// GuestStatus is one direct measurement of an LXC guest.
type GuestStatus struct {
	Node   string
	VMID   int
	Status string // running, stopped, ...

	// CPUs is the allocated core count; CPU is the used fraction of that
	// allocated capacity as reported by Proxmox.
	CPUs int
	CPU  float64

	MemoryUsedBytes int64
	MemoryMaxBytes  int64
	SwapUsedBytes   int64
	SwapMaxBytes    int64
	DiskUsedBytes   int64
	DiskMaxBytes    int64

	// NetInBytes, NetOutBytes, DiskReadBytes and DiskWriteBytes are
	// cumulative counters since boot. CountersValid reports whether all
	// four were present in the response.
	NetInBytes     int64
	NetOutBytes    int64
	DiskReadBytes  int64
	DiskWriteBytes int64
	CountersValid  bool

	UptimeSeconds int64
	// Timestamp is when this sample was taken (client clock, UTC).
	Timestamp time.Time
}

// validNodeName reports whether node is a conservative Proxmox node name.
func validNodeName(node string) bool {
	if node == "" || len(node) > 253 {
		return false
	}
	for _, r := range node {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '.', r == '_':
		default:
			return false
		}
	}
	return true
}

// statusPath builds the escaped status/current path for a guest.
func statusPath(node string, vmid int) string {
	return "/nodes/" + url.PathEscape(node) + "/lxc/" + strconv.Itoa(vmid) + "/status/current"
}

// Status reads the direct current status of one LXC guest. The node and
// vmid are validated before any request is made.
func (c *Client) Status(ctx context.Context, node string, vmid int) (GuestStatus, error) {
	if !validNodeName(node) {
		return GuestStatus{}, fmt.Errorf("proxmox: invalid node name %q", node)
	}
	if vmid <= 0 || vmid > maxVMID {
		return GuestStatus{}, fmt.Errorf("proxmox: invalid vmid %d", vmid)
	}
	var data struct {
		Status    string  `json:"status"`
		CPU       float64 `json:"cpu"`
		CPUs      intish  `json:"cpus"`
		Mem       intish  `json:"mem"`
		MaxMem    intish  `json:"maxmem"`
		Swap      intish  `json:"swap"`
		MaxSwap   intish  `json:"maxswap"`
		Disk      intish  `json:"disk"`
		MaxDisk   intish  `json:"maxdisk"`
		DiskRead  *intish `json:"diskread"`
		DiskWrite *intish `json:"diskwrite"`
		NetIn     *intish `json:"netin"`
		NetOut    *intish `json:"netout"`
		Uptime    intish  `json:"uptime"`
	}
	if err := c.get(ctx, statusPath(node, vmid), nil, &data); err != nil {
		return GuestStatus{}, err
	}
	cpu := data.CPU
	if cpu < 0 {
		cpu = 0
	}
	st := GuestStatus{
		Node:            node,
		VMID:            vmid,
		Status:          data.Status,
		CPUs:            clampInt(int(data.CPUs)),
		CPU:             cpu,
		MemoryUsedBytes: clampInt64(int64(data.Mem)),
		MemoryMaxBytes:  clampInt64(int64(data.MaxMem)),
		SwapUsedBytes:   clampInt64(int64(data.Swap)),
		SwapMaxBytes:    clampInt64(int64(data.MaxSwap)),
		DiskUsedBytes:   clampInt64(int64(data.Disk)),
		DiskMaxBytes:    clampInt64(int64(data.MaxDisk)),
		UptimeSeconds:   clampInt64(int64(data.Uptime)),
		Timestamp:       time.Now().UTC(),
	}
	if data.NetIn != nil && data.NetOut != nil && data.DiskRead != nil && data.DiskWrite != nil {
		st.NetInBytes = clampInt64(int64(*data.NetIn))
		st.NetOutBytes = clampInt64(int64(*data.NetOut))
		st.DiskReadBytes = clampInt64(int64(*data.DiskRead))
		st.DiskWriteBytes = clampInt64(int64(*data.DiskWrite))
		st.CountersValid = true
	}
	return st, nil
}
