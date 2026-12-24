// Ported from henrygd/beszel v0.21.2 wire format tests (MIT, henrygd).
package agentproto

import (
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

func TestBeszelCombinedDataToHostSample(t *testing.T) {
	now := time.Unix(1700000000, 0)
	cd := &BeszelCombinedData{
		Stats: BeszelStats{
			CPU:            33.5,
			MemPct:         50,
			MemBytes:       [4]uint64{16 << 30, 8 << 30, 2 << 30, 0},
			SwapBytes:      [2]uint64{4 << 30, 1 << 30},
			DiskTotalGB:    100,
			DiskUsedGB:     40,
			DiskPct:        40,
			NetworkSentMBs: 0.5,
			NetworkRecvMBs: 1.5,
			DiskIO:         [2]uint64{1024, 2048},
			LoadAvg:        [3]float64{1.2, 0.8, 0.6},
			Temperatures:   map[string]float64{"cpu": 58.5},
			CpuBreakdown:   []float64{10, 20, 3.5, 1.0, 65.5, 0, 0, 0},
		},
		Info: BeszelInfo{
			Uptime:       3600,
			AgentVersion: "0.21.2",
			LoadAvg:      [3]float64{1.2, 0.8, 0.6},
		},
		Details: &BeszelDetails{
			Hostname:    "beszel-1",
			Kernel:      "6.8.0",
			Cores:       4,
			OS:          0, // Linux
			OSName:      "Ubuntu 24.04",
			Arch:        "amd64",
			MemoryTotal: 16 << 30,
		},
		Containers: []*BeszelContainerStats{
			{
				Name:      "caddy",
				CPU:       4.2,
				MemMB:     128,
				Health:    2, // healthy
				Status:    "running",
				ID:        "abc123",
				Image:     "caddy:2",
				Bandwidth: [2]uint64{500, 1000},
			},
		},
	}

	got := BeszelCombinedDataToHostSample(cd, now)
	if got.Hostname != "beszel-1" {
		t.Errorf("hostname: got %q, want %q", got.Hostname, "beszel-1")
	}
	if got.CPUPct != 33.5 {
		t.Errorf("cpu: got %v, want 33.5", got.CPUPct)
	}
	if got.MemPct != 50 {
		t.Errorf("memPct: got %v, want 50", got.MemPct)
	}
	if got.MemTotalBytes != 16<<30 {
		t.Errorf("memTotal: got %d, want %d", got.MemTotalBytes, 16<<30)
	}
	if got.MemUsedBytes != 8<<30 {
		t.Errorf("memUsed: got %d, want %d", got.MemUsedBytes, 8<<30)
	}
	if got.Load1 != 1.2 || got.Load5 != 0.8 || got.Load15 != 0.6 {
		t.Errorf("load: got %v/%v/%v", got.Load1, got.Load5, got.Load15)
	}
	if got.CPUIOWaitPct != 3.5 {
		t.Errorf("iowait: got %v, want 3.5", got.CPUIOWaitPct)
	}
	if got.CPUStealPct != 1.0 {
		t.Errorf("steal: got %v, want 1.0", got.CPUStealPct)
	}
	if got.OS != "linux" {
		t.Errorf("os: got %q, want %q", got.OS, "linux")
	}
	if got.Arch != "amd64" {
		t.Errorf("arch: got %q, want %q", got.Arch, "amd64")
	}
	if got.Kernel != "6.8.0" {
		t.Errorf("kernel: got %q, want %q", got.Kernel, "6.8.0")
	}
	if got.Cores != 4 {
		t.Errorf("cores: got %d, want 4", got.Cores)
	}
	if got.UptimeSeconds != 3600 {
		t.Errorf("uptime: got %d, want 3600", got.UptimeSeconds)
	}
	if got.AgentVersion != "0.21.2" {
		t.Errorf("agentVersion: got %q, want %q", got.AgentVersion, "0.21.2")
	}
	if len(got.Containers) != 1 {
		t.Fatalf("containers: got %d, want 1", len(got.Containers))
	}
	c := got.Containers[0]
	if c.Name != "caddy" || c.ID != "abc123" || c.Image != "caddy:2" {
		t.Errorf("container: got %+v", c)
	}
	if c.Health != "healthy" {
		t.Errorf("container health: got %q, want %q", c.Health, "healthy")
	}
	if c.State != "running" {
		t.Errorf("container state: got %q, want %q", c.State, "running")
	}
	if len(got.Disks) == 0 {
		t.Error("expected at least one disk")
	}
	if len(got.Temps) != 1 || got.Temps[0].Sensor != "cpu" || got.Temps[0].Celsius != 58.5 {
		t.Errorf("temps: got %+v", got.Temps)
	}
	if got.SwapTotalBytes != 4<<30 || got.SwapUsedBytes != 1<<30 {
		t.Errorf("swap: got %d/%d", got.SwapTotalBytes, got.SwapUsedBytes)
	}
}

func TestBeszelCombinedDataToHostSampleDeprecatedGBFields(t *testing.T) {
	now := time.Unix(1700000000, 0)
	// Old agent that only sends deprecated GB float fields (no MemBytes/SwapBytes).
	cd := &BeszelCombinedData{
		Stats: BeszelStats{
			CPU:         21.0,
			MemGB:       32,
			MemUsedGB:   16,
			MemPct:      50,
			SwapGB:      8,
			SwapUsedGB:  2,
			DiskTotalGB: 500,
			DiskUsedGB:  250,
			DiskPct:     50,
		},
		Info: BeszelInfo{
			Uptime:       7200,
			AgentVersion: "0.12.0",
		},
		Details: &BeszelDetails{
			Hostname: "old-agent",
			Cores:    8,
			OS:       0,
			Arch:     "amd64",
		},
	}

	got := BeszelCombinedDataToHostSample(cd, now)
	if got.MemTotalBytes != 32<<30 {
		t.Errorf("memTotal from GB: got %d, want %d", got.MemTotalBytes, 32<<30)
	}
	if got.MemUsedBytes != 16<<30 {
		t.Errorf("memUsed from GB: got %d, want %d", got.MemUsedBytes, 16<<30)
	}
	if got.SwapTotalBytes != 8<<30 {
		t.Errorf("swapTotal from GB: got %d, want %d", got.SwapTotalBytes, 8<<30)
	}
	if got.CPUPct != 21.0 {
		t.Errorf("cpu: got %v, want 21.0", got.CPUPct)
	}
}

func TestBeszelWireFormatRoundTrip(t *testing.T) {
	// Encode a HubRequest the way the v0.21.2 hub does and verify it decodes.
	requestID := uint32(42)
	fpReq := BeszelFingerprintRequest{
		Signature:   []byte{0x01, 0x02, 0x03},
		NeedSysInfo: true,
	}
	raw, err := EncodeBeszelHubRequest(BeszelActionCheckFingerprint, fpReq, &requestID)
	if err != nil {
		t.Fatal(err)
	}

	var decoded BeszelHubRequest
	if err := cbor.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Action != BeszelActionCheckFingerprint {
		t.Errorf("action: got %d, want %d", decoded.Action, BeszelActionCheckFingerprint)
	}
	if decoded.ID == nil || *decoded.ID != 42 {
		t.Errorf("id: got %v, want 42", decoded.ID)
	}

	var decodedFp BeszelFingerprintRequest
	if err := cbor.Unmarshal(decoded.Data, &decodedFp); err != nil {
		t.Fatal(err)
	}
	if !decodedFp.NeedSysInfo {
		t.Error("needSysInfo should be true")
	}
	if len(decodedFp.Signature) != 3 {
		t.Errorf("signature length: got %d, want 3", len(decodedFp.Signature))
	}
}

func TestBeszelAgentResponseDecode(t *testing.T) {
	// Simulate an agent response with CombinedData in the SystemData field (key 1),
	// as sent by v0.21.2 agents for GetData requests.
	requestID := uint32(7)
	cd := BeszelCombinedData{
		Stats: BeszelStats{CPU: 15.5, MemPct: 60},
		Info:  BeszelInfo{Uptime: 100, AgentVersion: "0.21.2"},
		Details: &BeszelDetails{
			Hostname: "test-host",
			Cores:    2,
			OS:       0,
			Arch:     "arm64",
		},
	}
	resp := BeszelAgentResponse{
		ID:         &requestID,
		SystemData: &cd,
	}
	raw, err := cbor.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeBeszelAgentResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.ID == nil || *decoded.ID != 7 {
		t.Errorf("id: got %v, want 7", decoded.ID)
	}
	if decoded.SystemData == nil {
		t.Fatal("SystemData is nil")
	}
	if decoded.SystemData.Stats.CPU != 15.5 {
		t.Errorf("cpu: got %v, want 15.5", decoded.SystemData.Stats.CPU)
	}
	if decoded.SystemData.Details == nil || decoded.SystemData.Details.Hostname != "test-host" {
		t.Errorf("details: got %+v", decoded.SystemData.Details)
	}

	// Map to HostSample.
	sample := BeszelCombinedDataToHostSample(decoded.SystemData, time.Now())
	if sample.Hostname != "test-host" || sample.CPUPct != 15.5 || sample.Cores != 2 {
		t.Errorf("sample: got %+v", sample)
	}
}

func TestBeszelFingerprintResponseRoundTrip(t *testing.T) {
	requestID := uint32(1)
	fpResp := BeszelFingerprintResponse{
		Fingerprint: "test-fingerprint-abc123",
		Hostname:    "agent-host",
		Port:        "45876",
		Name:        "My Server",
	}
	resp := BeszelAgentResponse{
		ID:          &requestID,
		Fingerprint: &fpResp,
	}
	raw, err := cbor.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeBeszelAgentResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Fingerprint == nil {
		t.Fatal("Fingerprint is nil")
	}
	if decoded.Fingerprint.Fingerprint != "test-fingerprint-abc123" {
		t.Errorf("fingerprint: got %q", decoded.Fingerprint.Fingerprint)
	}
	if decoded.Fingerprint.Hostname != "agent-host" {
		t.Errorf("hostname: got %q", decoded.Fingerprint.Hostname)
	}
}

func TestBeszelGetDataRequestEncoding(t *testing.T) {
	requestID := uint32(100)
	opts := BeszelDataRequestOptions{
		CacheTimeMs:    5000,
		IncludeDetails: true,
	}
	raw, err := EncodeBeszelHubRequest(BeszelActionGetData, opts, &requestID)
	if err != nil {
		t.Fatal(err)
	}

	var decoded BeszelHubRequest
	if err := cbor.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Action != BeszelActionGetData {
		t.Errorf("action: got %d, want %d", decoded.Action, BeszelActionGetData)
	}

	var decodedOpts BeszelDataRequestOptions
	if err := cbor.Unmarshal(decoded.Data, &decodedOpts); err != nil {
		t.Fatal(err)
	}
	if decodedOpts.CacheTimeMs != 5000 {
		t.Errorf("cacheTimeMs: got %d, want 5000", decodedOpts.CacheTimeMs)
	}
	if !decodedOpts.IncludeDetails {
		t.Error("includeDetails should be true")
	}
}
