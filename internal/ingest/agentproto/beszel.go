// Ported from henrygd/beszel internal/hub (MIT, henrygd).
// Package agentproto translates legacy Beszel agent WebSocket frames (CBOR or
// JSON) into crowsnest's normalized HostSample model during migrations.
package agentproto

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

type BeszelSystemStats struct {
	CPU         float64            `cbor:"cpu" json:"cpu"`
	Mem         float64            `cbor:"m" json:"m"`
	MemUsed     float64            `cbor:"mu" json:"mu"`
	MemPct      float64            `cbor:"mp" json:"mp"`
	MemBuff     float64            `cbor:"mb" json:"mb"`
	Swap        float64            `cbor:"s" json:"s"`
	SwapUsed    float64            `cbor:"su" json:"su"`
	DiskTotal   float64            `cbor:"d" json:"d"`
	DiskUsed    float64            `cbor:"du" json:"du"`
	DiskPct     float64            `cbor:"dp" json:"dp"`
	DiskRead    float64            `cbor:"dr" json:"dr"`
	DiskWrite   float64            `cbor:"dw" json:"dw"`
	NetworkSent float64            `cbor:"ns" json:"ns"`
	NetworkRecv float64            `cbor:"nr" json:"nr"`
	LoadAvg     []float64          `cbor:"la" json:"la"`
	Temps       map[string]float64 `cbor:"t" json:"t"`
	CPUWait     float64            `cbor:"cw" json:"cw"`
}

type BeszelContainer struct {
	Name   string  `cbor:"name" json:"name"`
	Image  string  `cbor:"image" json:"image"`
	Status string  `cbor:"status" json:"status"`
	CPU    float64 `cbor:"cpu" json:"cpu"`
	Memory float64 `cbor:"memory" json:"memory"`
	Net    float64 `cbor:"net" json:"net"`
}

type BeszelFrame struct {
	Hostname   string            `cbor:"hostname" json:"hostname"`
	Cores      int               `cbor:"cores" json:"cores"`
	Uptime     uint64            `cbor:"uptime" json:"uptime"`
	Kernel     string            `cbor:"kernel" json:"kernel"`
	OS         string            `cbor:"os" json:"os"`
	Arch       string            `cbor:"arch" json:"arch"`
	AgentVer   string            `cbor:"v" json:"v"`
	Stats      BeszelSystemStats `cbor:"stats" json:"stats"`
	Containers []BeszelContainer `cbor:"containers" json:"containers"`
}

const gib = float64(1 << 30)
const mib = float64(1 << 20)

// DecodeBeszel parses a CBOR or JSON Beszel agent payload into a HostSample.
func DecodeBeszel(raw []byte, now time.Time) (proto.HostSample, error) {
	if len(raw) == 0 {
		return proto.HostSample{}, errors.New("empty beszel frame")
	}
	var bf BeszelFrame
	trimmed := raw
	if trimmed[0] == '{' {
		if err := json.Unmarshal(raw, &bf); err != nil {
			return proto.HostSample{}, err
		}
	} else {
		if err := cbor.Unmarshal(raw, &bf); err != nil {
			return proto.HostSample{}, err
		}
	}
	return ToHostSample(bf, now), nil
}

func ToHostSample(bf BeszelFrame, now time.Time) proto.HostSample {
	st := bf.Stats
	s := proto.HostSample{
		TimestampMS:    now.UnixMilli(),
		Hostname:       bf.Hostname,
		OS:             bf.OS,
		Arch:           bf.Arch,
		Kernel:         bf.Kernel,
		Cores:          bf.Cores,
		UptimeSeconds:  bf.Uptime,
		AgentVersion:   bf.AgentVer,
		CPUPct:         st.CPU,
		CPUIOWaitPct:   st.CPUWait,
		MemTotalBytes:  uint64(st.Mem * gib),
		MemUsedBytes:   uint64(st.MemUsed * gib),
		MemoryBytes:    uint64(st.Mem * gib),
		MemPct:         st.MemPct,
		SwapTotalBytes: uint64(st.Swap * gib),
		SwapUsedBytes:  uint64(st.SwapUsed * gib),
		DiskPct:        st.DiskPct,
		DiskReadBPS:    st.DiskRead * mib,
		DiskWriteBPS:   st.DiskWrite * mib,
		NetRxBPS:       st.NetworkRecv * mib,
		NetTxBPS:       st.NetworkSent * mib,
	}
	if s.MemTotalBytes > s.MemUsedBytes {
		s.MemAvailBytes = s.MemTotalBytes - s.MemUsedBytes
	}
	if st.Swap > 0 {
		s.SwapPct = st.SwapUsed / st.Swap * 100
	}
	if len(st.LoadAvg) > 0 {
		s.Load1 = st.LoadAvg[0]
	}
	if len(st.LoadAvg) > 1 {
		s.Load5 = st.LoadAvg[1]
	}
	if len(st.LoadAvg) > 2 {
		s.Load15 = st.LoadAvg[2]
	}
	if st.DiskTotal > 0 {
		tot := uint64(st.DiskTotal * gib)
		used := uint64(st.DiskUsed * gib)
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
			ReadBPS:    st.DiskRead * mib,
			WriteBPS:   st.DiskWrite * mib,
		})
	}
	for name, temp := range st.Temps {
		s.Temps = append(s.Temps, proto.TempSample{Sensor: name, Celsius: temp})
	}
	for i, c := range bf.Containers {
		state := "running"
		if c.Status == "exited" || c.Status == "stopped" {
			state = "exited"
		}
		s.Containers = append(s.Containers, proto.ContainerSample{
			ID:       c.Name + "-" + strconv.Itoa(i),
			Name:     c.Name,
			Image:    c.Image,
			Runtime:  "docker",
			State:    state,
			CPUPct:   c.CPU,
			MemBytes: uint64(c.Memory * mib),
			NetRxBPS: c.Net * mib,
		})
	}
	return s
}
