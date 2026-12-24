package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
)

// Version is the Proxmox VE version report from GET /version.
type Version struct {
	Version string
	Release string
	RepoID  string
}

// Version fetches the cluster version report, verifying authentication and
// reachability.
func (c *Client) Version(ctx context.Context) (Version, error) {
	var data struct {
		Version string `json:"version"`
		Release string `json:"release"`
		RepoID  string `json:"repoid"`
	}
	if err := c.get(ctx, "/version", nil, &data); err != nil {
		return Version{}, err
	}
	if data.Version == "" {
		return Version{}, &Error{Kind: KindMalformed, Op: "GET /version", Err: errors.New("version field is missing")}
	}
	return Version{Version: data.Version, Release: data.Release, RepoID: data.RepoID}, nil
}

// CheckConnection verifies that the credential and origin answer on
// /version.
func (c *Client) CheckConnection(ctx context.Context) error {
	_, err := c.Version(ctx)
	return err
}

// Filter restricts which discovered guests are returned.
type Filter struct {
	// AllowedVMIDs, when non-empty, limits results to these VMIDs.
	AllowedVMIDs []int
	// AllowedPool, when non-empty, limits results to this resource pool.
	AllowedPool string
}

// InventoryItem is one discovered LXC guest.
type InventoryItem struct {
	VMID           int
	Name           string // may be empty when Proxmox reports none
	Node           string
	Status         string // running, stopped, ...
	Pool           string
	CPUs           int
	MaxMemoryBytes int64
	MaxDiskBytes   int64
}

// resourceEntry mirrors one element of cluster/resources?type=vm. Numeric
// fields use intish because Proxmox returns them inconsistently.
type resourceEntry struct {
	Type    string `json:"type"`
	VMID    intish `json:"vmid"`
	Name    string `json:"name"`
	Node    string `json:"node"`
	Status  string `json:"status"`
	Pool    string `json:"pool"`
	MaxCPU  intish `json:"maxcpu"`
	MaxMem  intish `json:"maxmem"`
	MaxDisk intish `json:"maxdisk"`
}

// DiscoverLXC returns the LXC guests visible to the token, filtered and
// sorted by VMID ascending. QEMU guests and other resource types are never
// included. Entries that cannot be addressed safely (missing vmid or node)
// or fail to decode are skipped; a missing name degrades to an empty
// string and negative capacity values clamp to zero.
func (c *Client) DiscoverLXC(ctx context.Context, filter Filter) ([]InventoryItem, error) {
	query := url.Values{"type": {"vm"}}
	var raws []json.RawMessage
	if err := c.get(ctx, "/cluster/resources", query, &raws); err != nil {
		return nil, err
	}
	var allowed map[int]struct{}
	if len(filter.AllowedVMIDs) > 0 {
		allowed = make(map[int]struct{}, len(filter.AllowedVMIDs))
		for _, id := range filter.AllowedVMIDs {
			allowed[id] = struct{}{}
		}
	}
	items := make([]InventoryItem, 0, len(raws))
	for _, raw := range raws {
		var e resourceEntry
		if err := json.Unmarshal(raw, &e); err != nil {
			continue // degrade: skip entries with odd field values
		}
		if e.Type != "lxc" {
			continue // never include QEMU or other resource types
		}
		vmid := int(e.VMID)
		if vmid <= 0 || e.Node == "" {
			continue // cannot address the guest safely
		}
		if allowed != nil {
			if _, ok := allowed[vmid]; !ok {
				continue
			}
		}
		if filter.AllowedPool != "" && e.Pool != filter.AllowedPool {
			continue
		}
		items = append(items, InventoryItem{
			VMID:           vmid,
			Name:           e.Name,
			Node:           e.Node,
			Status:         e.Status,
			Pool:           e.Pool,
			CPUs:           clampInt(int(e.MaxCPU)),
			MaxMemoryBytes: clampInt64(int64(e.MaxMem)),
			MaxDiskBytes:   clampInt64(int64(e.MaxDisk)),
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].VMID < items[j].VMID })
	return items, nil
}
