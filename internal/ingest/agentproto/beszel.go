// Package agentproto translates the pinned Beszel v0.21.2 agent WebSocket wire
// contract (CBOR maps with integer keys) into crowsnest's normalized host
// sample model for migration adoption.
package agentproto

import (
	"errors"
	"fmt"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

// Action codes used in Beszel v0.21.2 hub-to-agent request envelopes.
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

// BeszelHubRequest is the CBOR request envelope sent from the hub to an agent.
// Encoding: {0: action, 1: payload, 2: request id}.
type BeszelHubRequest struct {
	Action BeszelAction    `cbor:"0,keyasint"`
	Data   cbor.RawMessage `cbor:"1,keyasint,omitempty,omitzero"`
	ID     *uint32         `cbor:"2,keyasint,omitempty"`
}

// BeszelAgentResponse is the CBOR response envelope sent from an agent.
// Fields occupy keys 0 through 4, 7 and 8 according to the v0.21.2 contract.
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
type BeszelFingerprintRequest struct {
	Signature   []byte `cbor:"0,keyasint"`
	NeedSysInfo bool   `cbor:"1,keyasint"`
}

// BeszelFingerprintResponse is the agent answer to CheckFingerprint.
type BeszelFingerprintResponse struct {
	Fingerprint string `cbor:"0,keyasint"`
	Hostname    string `cbor:"1,keyasint,omitzero"`
	Port        string `cbor:"2,keyasint,omitzero"`
	Name        string `cbor:"3,keyasint,omitzero"`
}

// BeszelDataRequestOptions is the GetData request payload.
type BeszelDataRequestOptions struct {
	CacheTimeMs    uint16 `cbor:"0,keyasint"`
	IncludeDetails bool   `cbor:"1,keyasint"`
}

// BeszelStats is the subset of pinned agent statistics that maps onto
// crowsnest host samples. Deprecated GB/MB float fields remain for old agents;
// byte-array fields take precedence.
type BeszelStats struct {
	CPU               float64                   `cbor:"0,keyasint"`
	MemGB             float64                   `cbor:"2,keyasint"`
	MemUsedGB         float64                   `cbor:"3,keyasint"`
	MemPct            float64                   `cbor:"4,keyasint"`
	MemBuffCacheGB    float64                   `cbor:"5,keyasint"`
	SwapGB            float64                   `cbor:"7,keyasint,omitempty"`
	SwapUsedGB        float64                   `cbor:"8,keyasint,omitempty"`
	DiskTotalGB       float64                   `cbor:"9,keyasint"`
	DiskUsedGB        float64                   `cbor:"10,keyasint"`
	DiskPct           float64                   `cbor:"11,keyasint"`
	NetworkSentMBs    float64                   `cbor:"16,keyasint,omitzero"`
	NetworkRecvMBs    float64                   `cbor:"17,keyasint,omitzero"`
	Temperatures      map[string]float64        `cbor:"20,keyasint,omitempty"`
	ExtraFs           map[string]*BeszelFsStats `cbor:"21,keyasint,omitempty"`
	Bandwidth         [2]uint64                 `cbor:"26,keyasint,omitzero"`
	LoadAvg           [3]float64                `cbor:"28,keyasint"`
	Battery           [2]uint8                  `cbor:"29,keyasint,omitzero"`
	NetworkInterfaces map[string][4]uint64      `cbor:"31,keyasint,omitempty"`
	DiskIO            [2]uint64                 `cbor:"32,keyasint,omitzero"`
	CpuBreakdown      []float64                 `cbor:"33,keyasint,omitempty"`
	MemBytes          [4]uint64                 `cbor:"41,keyasint,omitzero"`
	SwapBytes         [2]uint64                 `cbor:"42,keyasint,omitzero"`
}

// BeszelFsStats describes one extra filesystem in the pinned payload.
type BeszelFsStats struct {
	DiskTotalGB float64 `cbor:"0,keyasint"`
	DiskUsedGB  float64 `cbor:"1,keyasint"`
}

// BeszelInfo carries legacy host metadata and scalar telemetry.
type BeszelInfo struct {
	Hostname       string     `cbor:"0,keyasint,omitempty"`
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

// BeszelDetails carries current host identity fields.
type BeszelDetails struct {
	Hostname    string `cbor:"0,keyasint"`
	Kernel      string `cbor:"1,keyasint,omitempty"`
	Cores       int    `cbor:"2,keyasint"`
	Threads     int    `cbor:"3,keyasint"`
	CpuModel    string `cbor:"4,keyasint"`
	OS          uint8  `cbor:"5,keyasint"`
	OSName      string `cbor:"6,keyasint"`
	Arch        string `cbor:"7,keyasint"`
	MemoryTotal uint64 `cbor:"9,keyasint"`
}

// BeszelContainerStats is one container row from the pinned payload.
type BeszelContainerStats struct {
	Name      string    `cbor:"0,keyasint"`
	CPU       float64   `cbor:"1,keyasint"`
	MemMB     float64   `cbor:"2,keyasint"`
	Health    uint8     `cbor:"5,keyasint"`
	Status    string    `cbor:"6,keyasint"`
	ID        string    `cbor:"7,keyasint"`
	Image     string    `cbor:"8,keyasint"`
	Bandwidth [2]uint64 `cbor:"9,keyasint,omitzero"`
	Ports     string    `cbor:"10,keyasint"`
}

// BeszelCombinedData is the GetData response payload.
type BeszelCombinedData struct {
	Stats      BeszelStats             `cbor:"0,keyasint"`
	Info       BeszelInfo              `cbor:"1,keyasint"`
	Containers []*BeszelContainerStats `cbor:"2,keyasint"`
	Details    *BeszelDetails          `cbor:"4,keyasint,omitempty"`
}

const (
	gibibyte = float64(1 << 30)
	mebibyte = float64(1 << 20)
)

func osNameFromCode(code uint8) string {
	switch code {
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

func containerHealthFromCode(code uint8) string {
	switch code {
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

// DecodeBeszelAgentResponse decodes a CBOR agent response envelope.
func DecodeBeszelAgentResponse(raw []byte) (BeszelAgentResponse, error) {
	if len(raw) == 0 {
		return BeszelAgentResponse{}, errors.New("empty beszel agent response")
	}
	var response BeszelAgentResponse
	if err := cbor.Unmarshal(raw, &response); err != nil {
		return BeszelAgentResponse{}, fmt.Errorf("decode beszel agent response: %w", err)
	}
	return response, nil
}

// EncodeBeszelHubRequest encodes a hub request envelope using CBOR integer keys.
func EncodeBeszelHubRequest(action BeszelAction, data any, id *uint32) ([]byte, error) {
	var payload cbor.RawMessage
	if data != nil {
		encoded, err := cbor.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("encode beszel request data: %w", err)
		}
		payload = encoded
	}
	return cbor.Marshal(BeszelHubRequest{Action: action, Data: payload, ID: id})
}

// BeszelCombinedDataToHostSample normalizes one pinned GetData payload. MemBytes,
// SwapBytes and other byte arrays win over deprecated GB float fields.
func BeszelCombinedDataToHostSample(data *BeszelCombinedData, now time.Time) proto.HostSample {
	stats := data.Stats
	info := data.Info
	sample := proto.HostSample{
		TimestampMS:   now.UnixMilli(),
		AgentVersion:  info.AgentVersion,
		UptimeSeconds: info.Uptime,
		CPUPct:        stats.CPU,
		MemPct:        stats.MemPct,
		DiskPct:       stats.DiskPct,
	}

	if details := data.Details; details != nil {
		sample.Hostname = details.Hostname
		sample.OS = osNameFromCode(details.OS)
		if sample.OS == "" {
			sample.OS = details.OSName
		}
		sample.Arch = details.Arch
		sample.Kernel = details.Kernel
		sample.Cores = details.Cores
		if details.MemoryTotal > 0 {
			sample.MemTotalBytes = details.MemoryTotal
			sample.MemoryBytes = details.MemoryTotal
		}
	}

	if sample.Hostname == "" {
		sample.Hostname = info.Hostname
	}
	if sample.OS == "" && info.Os <= 3 {
		sample.OS = osNameFromCode(info.Os)
	}
	if sample.Kernel == "" {
		sample.Kernel = info.KernelVersion
	}
	if sample.Cores == 0 {
		sample.Cores = info.Cores
	}

	if stats.MemBytes[0] > 0 {
		sample.MemTotalBytes = stats.MemBytes[0]
		sample.MemoryBytes = stats.MemBytes[0]
		sample.MemUsedBytes = stats.MemBytes[1]
		if stats.MemBytes[0] > stats.MemBytes[1] {
			sample.MemAvailBytes = stats.MemBytes[0] - stats.MemBytes[1]
		}
	} else {
		sample.MemTotalBytes = uint64(stats.MemGB * gibibyte)
		sample.MemoryBytes = uint64(stats.MemGB * gibibyte)
		sample.MemUsedBytes = uint64(stats.MemUsedGB * gibibyte)
		if sample.MemTotalBytes > sample.MemUsedBytes {
			sample.MemAvailBytes = sample.MemTotalBytes - sample.MemUsedBytes
		}
	}

	if stats.SwapBytes[0] > 0 {
		sample.SwapTotalBytes = stats.SwapBytes[0]
		sample.SwapUsedBytes = stats.SwapBytes[1]
	} else {
		sample.SwapTotalBytes = uint64(stats.SwapGB * gibibyte)
		sample.SwapUsedBytes = uint64(stats.SwapUsedGB * gibibyte)
	}
	if sample.SwapTotalBytes > 0 {
		sample.SwapPct = float64(sample.SwapUsedBytes) / float64(sample.SwapTotalBytes) * 100
	}

	load := info.LoadAvg
	if load == [3]float64{} {
		load = stats.LoadAvg
	}
	sample.Load1 = load[0]
	sample.Load5 = load[1]
	sample.Load15 = load[2]

	sample.NetTxBPS = stats.NetworkSentMBs * mebibyte
	sample.NetRxBPS = stats.NetworkRecvMBs * mebibyte
	for name, counters := range stats.NetworkInterfaces {
		sample.Net = append(sample.Net, proto.NetSample{
			Iface: name,
			RxBPS: float64(counters[1]),
			TxBPS: float64(counters[0]),
		})
	}
	sample.DiskReadBPS = float64(stats.DiskIO[0])
	sample.DiskWriteBPS = float64(stats.DiskIO[1])

	if len(stats.CpuBreakdown) >= 4 {
		sample.CPUIOWaitPct = stats.CpuBreakdown[2]
		sample.CPUStealPct = stats.CpuBreakdown[3]
	}

	if stats.DiskTotalGB > 0 {
		total := uint64(stats.DiskTotalGB * gibibyte)
		used := uint64(stats.DiskUsedGB * gibibyte)
		var available uint64
		if total > used {
			available = total - used
		}
		sample.Disks = append(sample.Disks, proto.DiskSample{
			Device:     "/",
			Mountpoint: "/",
			TotalBytes: total,
			UsedBytes:  used,
			AvailBytes: available,
			Pct:        stats.DiskPct,
			ReadBPS:    float64(stats.DiskIO[0]),
			WriteBPS:   float64(stats.DiskIO[1]),
		})
	}
	for mountpoint, filesystem := range stats.ExtraFs {
		if filesystem == nil || filesystem.DiskTotalGB <= 0 {
			continue
		}
		total := uint64(filesystem.DiskTotalGB * gibibyte)
		used := uint64(filesystem.DiskUsedGB * gibibyte)
		var available uint64
		if total > used {
			available = total - used
		}
		percent := 0.0
		if total > 0 {
			percent = float64(used) / float64(total) * 100
		}
		sample.Disks = append(sample.Disks, proto.DiskSample{
			Device:     mountpoint,
			Mountpoint: mountpoint,
			TotalBytes: total,
			UsedBytes:  used,
			AvailBytes: available,
			Pct:        percent,
		})
	}
	for sensor, celsius := range stats.Temperatures {
		sample.Temps = append(sample.Temps, proto.TempSample{Sensor: sensor, Celsius: celsius})
	}

	if stats.Battery[0] > 0 || stats.Battery[1] > 0 {
		status := "unknown"
		switch stats.Battery[1] {
		case 1:
			status = "charging"
		case 2:
			status = "discharging"
		case 3:
			status = "full"
		}
		sample.Battery = &proto.BatterySample{
			Present: true,
			Pct:     float64(stats.Battery[0]),
			Status:  status,
		}
	}

	for _, container := range data.Containers {
		if container == nil {
			continue
		}
		state := "running"
		switch container.Status {
		case "exited", "stopped", "dead":
			state = "exited"
		case "paused":
			state = "paused"
		case "restarting":
			state = "restarting"
		}
		id := container.ID
		if id == "" {
			id = container.Name
		}
		sample.Containers = append(sample.Containers, proto.ContainerSample{
			ID:       id,
			Name:     container.Name,
			Image:    container.Image,
			Runtime:  "docker",
			State:    state,
			Health:   containerHealthFromCode(container.Health),
			CPUPct:   container.CPU,
			MemBytes: uint64(container.MemMB * mebibyte),
			NetTxBPS: float64(container.Bandwidth[0]),
			NetRxBPS: float64(container.Bandwidth[1]),
		})
	}
	return sample
}
