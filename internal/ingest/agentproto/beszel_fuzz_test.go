package agentproto

import (
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

func FuzzDecodeBeszelAgentResponse(f *testing.F) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	valid, err := cbor.Marshal(BeszelAgentResponse{
		ID: func() *uint32 { v := uint32(7); return &v }(),
		SystemData: &BeszelCombinedData{
			Stats: BeszelStats{
				CPU: 33.5, MemPct: 50, MemBytes: [4]uint64{16 << 30, 8 << 30, 2 << 30, 0},
				Temperatures: map[string]float64{"cpu": 58.5}, Bandwidth: [2]uint64{10, 20},
				NetworkInterfaces: map[string][4]uint64{"eth0": {1, 2, 3, 4}},
				ExtraFs:           map[string]*BeszelFsStats{"/data": {DiskTotalGB: 100, DiskUsedGB: 40}},
				CpuBreakdown:      []float64{10, 20, 3.5, 1, 65, 0, 0, 0},
			},
			Info:       BeszelInfo{Uptime: 3600, AgentVersion: "0.21.2", Hostname: "box", Os: 0},
			Details:    &BeszelDetails{Hostname: "box", Kernel: "6.8", Cores: 4, OS: 0, OSName: "Ubuntu", Arch: "amd64", MemoryTotal: 16 << 30},
			Containers: []*BeszelContainerStats{{Name: "caddy", CPU: 4.2, MemMB: 128, Health: 2, Status: "running", ID: "abc", Image: "caddy:2"}},
		},
		Fingerprint: &BeszelFingerprintResponse{Fingerprint: "fp", Hostname: "box", Port: "45876", Name: "n"},
		Error:       "boom",
		String:      func() *string { s := "hello ✓"; return &s }(),
	})
	if err != nil {
		f.Fatal(err)
	}
	seeds := [][]byte{
		valid,
		{},
		{0x00},
		{0xff, 0xff, 0xff},
		[]byte("not cbor"),
		cbor.RawMessage([]byte{0xa0}),
		cbor.RawMessage([]byte{0xa1, 0x00, 0x1a, 0xff, 0xff, 0xff, 0xff}),
		cbor.RawMessage([]byte{0xa1, 0x01, 0xa0}),
		cbor.RawMessage([]byte{0xa1, 0x03, 0x7f}),
		cbor.RawMessage([]byte("{\"id\":1,\"fingerprint\":\"fp\"}")),
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		resp, err := DecodeBeszelAgentResponse(raw)
		if err != nil {
			return
		}
		if resp.SystemData != nil {
			_ = BeszelCombinedDataToHostSample(resp.SystemData, now)
		}
	})
}
