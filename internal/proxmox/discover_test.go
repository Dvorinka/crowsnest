package proxmox

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// clusterResourcesFixture mixes LXC and QEMU guests, out-of-scope pools,
// quoted numbers, nulls and odd values to exercise safe degradation.
const clusterResourcesFixture = `{"data":[
  {"id":"lxc/100","type":"lxc","vmid":100,"name":"web","node":"pve1","status":"running","pool":"prod","maxcpu":2,"maxmem":536870912,"maxdisk":8589934592},
  {"id":"lxc/101","type":"lxc","vmid":101,"name":"db","node":"pve1","status":"stopped","pool":"prod","maxcpu":4,"maxmem":1073741824,"maxdisk":10737418240},
  {"id":"qemu/200","type":"qemu","vmid":200,"name":"win-vm","node":"pve1","status":"running","pool":"prod","maxcpu":2,"maxmem":2147483648,"maxdisk":32212254720},
  {"id":"lxc/102","type":"lxc","vmid":102,"name":"dev-box","node":"pve2","status":"running","pool":"dev","maxcpu":1,"maxmem":268435456,"maxdisk":1073741824},
  {"id":"lxc/103","type":"lxc","vmid":"103","name":"quoted","node":"pve2","status":"running","pool":"prod","maxcpu":"2","maxmem":"536870912","maxdisk":"8589934592"},
  {"id":"lxc/105","type":"lxc","vmid":null,"name":"no-vmid","node":"pve1","status":"running","pool":"prod"},
  {"id":"lxc/104","type":"lxc","vmid":104,"name":null,"node":"pve1","status":"running","pool":"prod","maxcpu":1,"maxmem":1073741824,"maxdisk":2147483648},
  {"id":"lxc/106","type":"lxc","vmid":106,"name":"no-node","node":null,"status":"running","pool":"prod"},
  {"id":"lxc/107","type":"lxc","vmid":107,"name":"bad-mem","node":"pve1","status":"running","pool":"prod","maxcpu":1,"maxmem":"not-a-number","maxdisk":1073741824},
  {"id":"lxc/108","type":"lxc","vmid":108,"name":"negative-disk","node":"pve1","status":"running","pool":"prod","maxcpu":null,"maxmem":1073741824,"maxdisk":-5},
  {"id":"storage/pve1/local","type":"storage","storage":"local","node":"pve1","status":"available"},
  null,
  42,
  "stray"
]}`

func vmids(items []InventoryItem) []int {
	out := make([]int, 0, len(items))
	for _, it := range items {
		out = append(out, it.VMID)
	}
	return out
}

func TestDiscoverLXC(t *testing.T) {
	var gotPath, gotQuery, gotAuth string
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, clusterResourcesFixture)
	}))
	c := newTestClient(t, srv, caPEM, nil)

	items, err := c.DiscoverLXC(t.Context(), Filter{})
	if err != nil {
		t.Fatalf("DiscoverLXC: %v", err)
	}
	if gotPath != "/api2/json/cluster/resources" || gotQuery != "type=vm" {
		t.Errorf("request = %s?%s", gotPath, gotQuery)
	}
	if want := "PVEAPIToken=" + testTokenID + "=" + testTokenSecret; gotAuth != want {
		t.Errorf("Authorization = %q, want %q", gotAuth, want)
	}
	// QEMU, storage, undecodable and unaddressable entries are excluded;
	// results are sorted by VMID.
	if want := []int{100, 101, 102, 103, 104, 108}; !slices.Equal(vmids(items), want) {
		t.Errorf("vmids = %v, want %v", vmids(items), want)
	}
	byID := make(map[int]InventoryItem, len(items))
	for _, it := range items {
		byID[it.VMID] = it
	}
	web := byID[100]
	if web.Name != "web" || web.Node != "pve1" || web.Status != "running" || web.Pool != "prod" ||
		web.CPUs != 2 || web.MaxMemoryBytes != 536870912 || web.MaxDiskBytes != 8589934592 {
		t.Errorf("item 100 = %+v", web)
	}
	if byID[101].Status != "stopped" {
		t.Errorf("stopped guest missing from inventory: %+v", byID[101])
	}
	if q := byID[103]; q.CPUs != 2 || q.MaxMemoryBytes != 536870912 || q.MaxDiskBytes != 8589934592 {
		t.Errorf("quoted numbers not parsed: %+v", q)
	}
	if byID[104].Name != "" {
		t.Errorf("item 104 name = %q, want empty", byID[104].Name)
	}
	if n := byID[108]; n.CPUs != 0 || n.MaxDiskBytes != 0 {
		t.Errorf("item 108 not clamped: %+v", n)
	}
	if _, ok := byID[200]; ok {
		t.Error("qemu guest included")
	}

	// Filters apply cumulatively.
	items, err = c.DiscoverLXC(t.Context(), Filter{AllowedPool: "prod"})
	if err != nil {
		t.Fatalf("DiscoverLXC pool filter: %v", err)
	}
	if want := []int{100, 101, 103, 104, 108}; !slices.Equal(vmids(items), want) {
		t.Errorf("pool filter vmids = %v, want %v", vmids(items), want)
	}
	items, err = c.DiscoverLXC(t.Context(), Filter{AllowedVMIDs: []int{101, 103, 200}})
	if err != nil {
		t.Fatalf("DiscoverLXC vmid filter: %v", err)
	}
	if want := []int{101, 103}; !slices.Equal(vmids(items), want) {
		t.Errorf("vmid filter vmids = %v, want %v", vmids(items), want)
	}
	items, err = c.DiscoverLXC(t.Context(), Filter{AllowedVMIDs: []int{100, 102}, AllowedPool: "prod"})
	if err != nil {
		t.Fatalf("DiscoverLXC combined filter: %v", err)
	}
	if want := []int{100}; !slices.Equal(vmids(items), want) {
		t.Errorf("combined filter vmids = %v, want %v", vmids(items), want)
	}
	items, err = c.DiscoverLXC(t.Context(), Filter{AllowedVMIDs: []int{999}})
	if err != nil {
		t.Fatalf("DiscoverLXC empty result: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected empty inventory, got %v", vmids(items))
	}
}

func TestDiscoverMalformedData(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"type":"vm"}}`)
	}))
	c := newTestClient(t, srv, caPEM, nil)
	if _, err := c.DiscoverLXC(t.Context(), Filter{}); KindOf(err) != KindMalformed {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
}
