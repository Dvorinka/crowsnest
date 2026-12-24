// Ported from henrygd/beszel v0.21.2 internal/common/common-ws.go,
// internal/entities/system/system.go and internal/entities/container/container.go
// (MIT, henrygd). https://github.com/henrygd/beszel/tree/v0.21.2
//
// Package agentproto translates pinned Beszel agent WebSocket frames (CBOR with
// integer map keys, "keyasint") into crowsnest's normalized HostSample model
// during migrations. The wire format below matches henrygd/beszel v0.21.2
// exactly: HubRequest/AgentResponse envelopes, CheckFingerprint handshake and
// GetData CombinedData payloads all use CBOR keyasint encoding.
package agentproto

import (
	"errors"
	"fmt"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

// Beszel WebSocket action codes (internal/common/common-ws.go, v0.21.2).
type BeszelAction = uint8

const (
	BeszelActionGetData             BeszelAction = 0
	BeszelActionCheckFingerprint    BeszelAction = 1
	BeszelActionGetContainerLogs    BeszelAction = 2
	BeszelActionGetContainerInfo    BeszelAction = 3
	BeszelActionGetSmartData        BeszelAction = 4
	BeszelActionGetSystemdInfo      BeszelAction = 5
	BeszelActionGetZfsData          BeszelAction = 6
	BeszelActionSyncNetworkMonitors BeszelAction = 7
	BeszelActionGetPackageUpdates   BeszelAction = 8
	BeszelActionGetSystemdLogs      BeszelAction = 9
)

// BeszelHubRequest is the CBOR envelope the hub sends to the agent.
// Wire: {0: action uint8, 1: data, 2: id *uint32} (keyasint).
type BeszelHubRequest struct {
	Action BeszelAction    `cbor:"0,keyasint"`
	Data   cbor.RawMessage `cbor:"1,keyasint,omitempty,omitzero"`
	ID     *uint32         `cbor:"2,keyasint,omitempty"`
}

// BeszelAgentResponse is the CBOR envelope the agent sends back to the hub.
// Wire: {0: id, 1: SystemData, 2: Fingerprint, 3: Error, 4: String,
//
//	5: SmartData, 6: ServiceInfo, 7: Data, 8: SmartComplete} (keyasint).
type BeszelAgentResponse struct {
	ID            *uint32                    `cbor:"0,keyasint,omitempty"`
	SystemData    *BeszelCombinedData        `cbor:"1,keyasint,omitempty,omitzero"`
	Fingerprint   *BeszelFingerprintResponse `cbor:"2,keyasint,omitempty,omitzero"`
	Error         string                     `cbor:"3,keyasint,omitempty,omitzero"`
	String        *string                    `cbor:"4,keyasint,omitempty,omitzero"`
	Data          cbor.RawMessage            `cbor:"7,keyasint,omitempty,omitzero"`
	SmartComplete bool                       `cbor:"8,keyasint,omitempty,omitzero"`
}

// BeszelFingerprintRequest is the CheckFingerprint challenge payload.
// Wire: {0: signature []byte, 1: needSysInfo bool} (keyasint).
type BeszelFingerprintRequest struct {
	Signature   []byte `cbor:"0,keyasint"`
	NeedSysInfo bool   `cbor:"1,keyasint"`
}

// BeszelFingerprintResponse is the agent's answer to CheckFingerprint.
// Wire: {0: fingerprint, 1: hostname, 2: port, 3: name} (keyasint).
type BeszelFingerprintResponse struct {
	Fingerprint string `cbor:"0,keyasint"`
	Hostname    string `cbor:"1,keyasint,omitzero"`
	Port        string `cbor:"2,keyasint,omitzero"`
	Name        string `cbor:"3,keyasint,omitzero"`
}

// BeszelDataRequestOptions is the GetData request payload.
// Wire: {0: cacheTimeMs uint16, 1: includeDetails bool} (keyasint).
type BeszelDataRequestOptions struct {
	CacheTimeMs    uint16 `cbor:"0,keyasint"`
	IncludeDetails bool   `cbor:"1,keyasint"`
}

// BeszelStats mirrors internal/entities/system/system.go Stats (v0.21.2).
// All fields use CBOR keyasint; only fields crowsnest maps are listed.
type BeszelStats struct {
	CPU               float64                   `cbor:"0,keyasint"`
	MemGB             float64                   `cbor:"2,keyasint"` // deprecated GB
	MemUsedGB         float64                   `cbor:"3,keyasint"` // deprecated GB
	MemPct            float64                   `cbor:"4,keyasint"`
	MemBuffCacheGB    float64                   `cbor:"5,keyasint"` // deprecated GB
	SwapGB            float64                   `cbor:"7,keyasint,omitempty"`
	SwapUsedGB        float64                   `cbor:"8,keyasint,omitempty"`
	DiskTotalGB       float64                   `cbor:"9,keyasint"`
	DiskUsedGB        float64                   `cbor:"10,keyasint"`
	DiskPct           float64                   `cbor:"11,keyasint"`
	NetworkSentMBs    float64                   `cbor:"16,keyasint,omitzero"`
	NetworkRecvMBs    float64                   `cbor:"17,keyasint,omitzero"`
	Temperatures      map[string]float64        `cbor:"20,keyasint,omitempty"`
	ExtraFs           map[string]*BeszelFsStats `cbor:"21,keyasint,omitempty"`
	Bandwidth         [2]uint64                 `cbor:"26,keyasint,omitzero"` // [sent, recv] bytes
	LoadAvg           [3]float64                `cbor:"28,keyasint"`
	Battery           [2]uint8                  `cbor:"29,keyasint,omitzero"` // [percent, chargeState]
	NetworkInterfaces map[string][4]uint64      `cbor:"31,keyasint,omitempty"`
	DiskIO            [2]uint64                 `cbor:"32,keyasint,omitzero"`  // [read, write] bytes
	CpuBreakdown      []float64                 `cbor:"33,keyasint,omitempty"` // [user, system, iowait, steal, idle, ...]
	MemBytes          [4]uint64                 `cbor:"41,keyasint,omitzero"`  // [total, used, buff/cache, zfs arc]
	SwapBytes         [2]uint64                 `cbor:"42,keyasint,omitzero"`  // [total, used]
}

// BeszelFsStats mirrors FsStats for extra filesystems (keyasint).
type BeszelFsStats struct {
	DiskTotalGB float64 `cbor:"0,keyasint"`
	DiskUsedGB  float64 `cbor:"1,keyasint"`
}

// BeszelInfo mirrors internal/entities/system/system.go Info (v0.21.2, keyasint).
type BeszelInfo struct {
	Hostname       string     `cbor:"0,keyasint,omitempty"` // legacy info fields
	KernelVersion  string     `cbor:"1,keyasint,omitempty"`
	Cores          int        `cbor:"2,keyasint,omitzero"`
	Threads        int        `cbor:"3,keyasint,omitzero"`
	CpuModel       string     `cbor:"4,keyasint,omitempty"`
	Uptime         uint64     `cbor:"5,keyasint"`
	CPU            float64    `cbor:"6,keyasint"`
	MemPct         float64    `cbor:"7,keyasint"`
	DiskPct        float64    `cbor:"8,keyasint"`
	AgentVersion   string     `cbor:"10,keyasint"`
	BandwidthBytes uint64     `cbor:"18,keyasint"`
	LoadAvg        [3]float64 `cbor:"19,keyasint"`
	ConnectionType uint8      `cbor:"20,keyasint,omitempty,omitzero"`
	Os             uint8      `cbor:"14,keyasint,omitempty,omitzero"`
}

// BeszelDetails mirrors internal/entities/system/system.go Details (v0.21.2, keyasint).
type BeszelDetails struct {
	Hostname    string `cbor:"0,keyasint"`
	Kernel      string `cbor:"1,keyasint,omitempty"`
	Cores       int    `cbor:"2,keyasint"`
	Threads     int    `cbor:"3,keyasint"`
	CpuModel    string `cbor:"4,keyasint"`
	OS          uint8  `cbor:"5,keyasint"` // 0=Linux, 1=Darwin, 2=Windows, 3=Freebsd
	OSName      string `cbor:"6,keyasint"`
	Arch        string `cbor:"7,keyasint"`
	MemoryTotal uint64 `cbor:"9,keyasint"`
}

// BeszelContainerStats mirrors internal/entities/container/container.go Stats
// (v0.21.2, keyasint).
type BeszelContainerStats struct {
	Name      string    `cbor:"0,keyasint"`
	CPU       float64   `cbor:"1,keyasint"`
	MemMB     float64   `cbor:"2,keyasint"`
	Health    uint8     `cbor:"5,keyasint"` // 0=None, 1=Starting, 2=Healthy, 3=Unhealthy
	Status    string    `cbor:"6,keyasint"`
	ID        string    `cbor:"7,keyasint"`
	Image     string    `cbor:"8,keyasint"`
	Bandwidth [2]uint64 `cbor:"9,keyasint,omitzero"` // [sent, recv] bytes
	Ports     string    `cbor:"10,keyasint"`
}

// BeszelCombinedData mirrors internal/entities/system/system.go CombinedData
// (v0.21.2, keyasint). This is the GetData response payload.
type BeszelCombinedData struct {
	Stats      BeszelStats             `cbor:"0,keyasint"`
	Info       BeszelInfo              `cbor:"1,keyasint"`
	Containers []*BeszelContainerStats `cbor:"2,keyasint"`
	Details    *BeszelDetails          `cbor:"4,keyasint,omitempty"`
}

const (
	beszelGIB = float64(1 << 30)
	beszelMIB = float64(1 << 20)
)

// beszelOSToString maps the Beszel Os uint8 enum to a crowsnest OS string.
func beszelOSToString(os uint8) string {
	switch os {
	case 0:
		return "linux"
	case 1:
		return "darwin"
	case 2:
		return "windows"
	case 3:
		return "freebsd"
	default:
		return ""
	}
}

// beszelHealthToString maps the DockerHealth uint8 enum to a crowsnest health string.
func beszelHealthToString(h uint8) string {
	switch h {
	case 1:
		return "starting"
	case 2:
		return "healthy"
	case 3:
		return "unhealthy"
	default:
		return ""
	}
}

// DecodeBeszelAgentResponse parses a CBOR AgentResponse envelope from the agent.
func DecodeBeszelAgentResponse(raw []byte) (BeszelAgentResponse, error) {
	if len(raw) == 0 {
		return BeszelAgentResponse{}, errors.New("empty beszel agent response")
	}
	var resp BeszelAgentResponse
	if err := cbor.Unmarshal(raw, &resp); err != nil {
		return BeszelAgentResponse{}, fmt.Errorf("decode beszel agent response: %w", err)
	}
	return resp, nil
}

// EncodeBeszelHubRequest encodes a hub-to-agent request as CBOR keyasint.
func EncodeBeszelHubRequest(action BeszelAction, data any, id *uint32) ([]byte, error) {
	var rawData cbor.RawMessage
	if data != nil {
		b, err := cbor.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("encode beszel request data: %w", err)
		}
		rawData = b
	}
	req := BeszelHubRequest{Action: action, Data: rawData, ID: id}
	return cbor.Marshal(req)
}

// BeszelCombinedDataToHostSample maps a pinned v0.21.2 CombinedData payload
// into crowsnest's normalized HostSample. Byte fields (MemBytes, SwapBytes,
// Bandwidth, DiskIO) are preferred over the deprecated GB/MB float fields when
// present, matching how the v0.21.2 hub itself migrates old agents.
func BeszelCombinedDataToHostSample(cd *BeszelCombinedData, now time.Time) proto.HostSample {
	st := cd.Stats
	info := cd.Info
	s := proto.HostSample{
		TimestampMS:   now.UnixMilli(),
		AgentVersion:  info.AgentVersion,
		UptimeSeconds: info.Uptime,
		CPUPct:        st.CPU,
		MemPct:        st.MemPct,
		DiskPct:       st.DiskPct,
	}

	// Details carry hostname, OS, arch, kernel, cores and total memory.
	if cd.Details != nil {
		d := cd.Details
		s.Hostname = d.Hostname
		s.OS = beszelOSToString(d.OS)
		if s.OS == "" {
			s.OS = d.OSName
		}
		s.Arch = d.Arch
		s.Kernel = d.Kernel
		s.Cores = d.Cores
		if d.MemoryTotal > 0 {
			s.MemTotalBytes = d.MemoryTotal
			s.MemoryBytes = d.MemoryTotal
		}
	}

	// Older agents and responses without Details still carry legacy host
	// fields in Info; fill any gaps without overriding Details.
	if s.Hostname == "" {
		s.Hostname = info.Hostname
	}
	if s.OS == "" && info.Os <= 3 {
		s.OS = beszelOSToString(info.Os)
	}
	if s.Kernel == "" {
		s.Kernel = info.KernelVersion
	}
	if s.Cores == 0 {
		s.Cores = info.Cores
	}

	// Memory: prefer MemBytes [total, used, buff/cache, zfs arc] (bytes) over
	// the deprecated GB floats.
	if st.MemBytes[0] > 0 {
		s.MemTotalBytes = st.MemBytes[0]
		s.MemoryBytes = st.MemBytes[0]
		s.MemUsedBytes = st.MemBytes[1]
		if st.MemBytes[0] > st.MemBytes[1] {
			s.MemAvailBytes = st.MemBytes[0] - st.MemBytes[1]
		}
	} else {
		s.MemTotalBytes = uint64(st.MemGB * beszelGIB)
		s.MemoryBytes = uint64(st.MemGB * beszelGIB)
		s.MemUsedBytes = uint64(st.MemUsedGB * beszelGIB)
		if s.MemTotalBytes > s.MemUsedBytes {
			s.MemAvailBytes = s.MemTotalBytes - s.MemUsedBytes
		}
	}

	// Swap: prefer SwapBytes [total, used] over GB floats.
	if st.SwapBytes[0] > 0 {
		s.SwapTotalBytes = st.SwapBytes[0]
		s.SwapUsedBytes = st.SwapBytes[1]
	} else {
		s.SwapTotalBytes = uint64(st.SwapGB * beszelGIB)
		s.SwapUsedBytes = uint64(st.SwapUsedGB * beszelGIB)
	}
	if s.SwapTotalBytes > 0 {
		s.SwapPct = float64(s.SwapUsedBytes) / float64(s.SwapTotalBytes) * 100
	}

	// Load average: Info.LoadAvg (key 19) is the current field; Stats.LoadAvg
	// (key 28) is the same data on the stats object. Prefer Info.
	la := info.LoadAvg
	if la == [3]float64{} {
		la = st.LoadAvg
	}
	s.Load1 = la[0]
	s.Load5 = la[1]
	s.Load15 = la[2]

	// Network: Bandwidth [sent, recv] cumulative bytes; derive per-second rates
	// from NetworkSentMBs/NetworkRecvMBs (MB/s) when available.
	s.NetTxBPS = st.NetworkSentMBs * beszelMIB
	s.NetRxBPS = st.NetworkRecvMBs * beszelMIB
	for iface, counters := range st.NetworkInterfaces {
		// [upload bytes, download bytes, total upload, total download]
		s.Net = append(s.Net, proto.NetSample{
			Iface: iface,
			RxBPS: float64(counters[1]),
			TxBPS: float64(counters[0]),
		})
	}

	// Disk IO: DiskIO [read, write] bytes (cumulative deltas per interval).
	s.DiskReadBPS = float64(st.DiskIO[0])
	s.DiskWriteBPS = float64(st.DiskIO[1])

	// CPU breakdown: [user, system, iowait, steal, idle, irq, softirq, nice]
	if len(st.CpuBreakdown) >= 4 {
		s.CPUIOWaitPct = st.CpuBreakdown[2]
		s.CPUStealPct = st.CpuBreakdown[3]
	}

	// Root disk from GB floats (the only disk capacity fields Beszel sends).
	if st.DiskTotalGB > 0 {
		tot := uint64(st.DiskTotalGB * beszelGIB)
		used := uint64(st.DiskUsedGB * beszelGIB)
		avail := uint64(0)
		if tot > used {
			avail = tot - used
		}
		s.Disks = append(s.Disks, proto.DiskSample{
			Device:     "/",
			Mountpoint: "/",
			TotalBytes: tot,
			UsedBytes:  used,
			AvailBytes: avail,
			Pct:        st.DiskPct,
			ReadBPS:    float64(st.DiskIO[0]),
			WriteBPS:   float64(st.DiskIO[1]),
		})
	}

	// Extra filesystems.
	for mount, fs := range st.ExtraFs {
		if fs == nil || fs.DiskTotalGB <= 0 {
			continue
		}
		tot := uint64(fs.DiskTotalGB * beszelGIB)
		used := uint64(fs.DiskUsedGB * beszelGIB)
		avail := uint64(0)
		if tot > used {
			avail = tot - used
		}
		pct := float64(0)
		if tot > 0 {
			pct = float64(used) / float64(tot) * 100
		}
		s.Disks = append(s.Disks, proto.DiskSample{
			Device:     mount,
			Mountpoint: mount,
			TotalBytes: tot,
			UsedBytes:  used,
			AvailBytes: avail,
			Pct:        pct,
		})
	}

	// Temperatures.
	for name, temp := range st.Temperatures {
		s.Temps = append(s.Temps, proto.TempSample{Sensor: name, Celsius: temp})
	}

	// Battery: [percent, chargeState] where chargeState 0=unknown, 1=charging,
	// 2=discharging, 3=full (beszel agent battery package).
	if st.Battery[0] > 0 || st.Battery[1] > 0 {
		status := "unknown"
		switch st.Battery[1] {
		case 1:
			status = "charging"
		case 2:
			status = "discharging"
		case 3:
			status = "full"
		}
		s.Battery = &proto.BatterySample{
			Present: true,
			Pct:     float64(st.Battery[0]),
			Status:  status,
		}
	}

	// Containers.
	for _, c := range cd.Containers {
		if c == nil {
			continue
		}
		state := "running"
		if c.Status == "exited" || c.Status == "stopped" || c.Status == "dead" {
			state = "exited"
		} else if c.Status == "paused" {
			state = "paused"
		} else if c.Status == "restarting" {
			state = "restarting"
		}
		id := c.ID
		if id == "" {
			id = c.Name
		}
		s.Containers = append(s.Containers, proto.ContainerSample{
			ID:       id,
			Name:     c.Name,
			Image:    c.Image,
			Runtime:  "docker",
			State:    state,
			Health:   beszelHealthToString(c.Health),
			CPUPct:   c.CPU,
			MemBytes: uint64(c.MemMB * beszelMIB),
			NetTxBPS: float64(c.Bandwidth[0]),
			NetRxBPS: float64(c.Bandwidth[1]),
		})
	}

	return s
}
