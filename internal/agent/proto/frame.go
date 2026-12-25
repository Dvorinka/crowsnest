// Ported from henrygd/beszel internal/entities/system (MIT, henrygd).
// Package proto defines the CBOR wire frames shared by crowsnest agent and server.
package proto

import (
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"

	"github.com/Dvorinka/crowsnest/internal/check"
)

const (
	ConnectPath = "/api/v1/agent/connect"
	// BeszelConnectPath is the pinned henrygd/beszel v0.21.2 agent WebSocket
	// connect path. Source: internal/hub/api.go:204 (apiNoAuth.GET("/agent-connect"))
	// under the "/api/beszel" route group, and agent/client.go getOptions()
	// which sets hubURL.Path = path.Join(hubURL.Path, "api/beszel/agent-connect").
	BeszelConnectPath  = "/api/beszel/agent-connect"
	MaxFrameBytes      = 4 << 20 // 4 MiB
	DefaultIntervalSec = 10
)

var (
	encMode cbor.EncMode
	decMode cbor.DecMode
)

func init() {
	var err error
	encMode, err = cbor.EncOptions{Sort: cbor.SortCanonical}.EncMode()
	if err != nil {
		panic(err)
	}
	decMode, err = cbor.DecOptions{
		MaxMapPairs:      1024,
		MaxArrayElements: 4096,
		MaxNestedLevels:  16,
	}.DecMode()
	if err != nil {
		panic(err)
	}
}

type Frame struct {
	Type        string         `cbor:"t" json:"type"`
	ID          string         `cbor:"id,omitempty" json:"id,omitempty"`
	Name        string         `cbor:"n,omitempty" json:"name,omitempty"`
	Region      string         `cbor:"r,omitempty" json:"region,omitempty"`
	Version     string         `cbor:"v,omitempty" json:"version,omitempty"`
	ChecksOnly  bool           `cbor:"co,omitempty" json:"checksOnly,omitempty"`
	IntervalSec int            `cbor:"is,omitempty" json:"intervalSec,omitempty"`
	Metrics     *HostSample    `cbor:"m,omitempty" json:"metrics,omitempty"`
	Samples     []MetricSample `cbor:"s,omitempty" json:"samples,omitempty"`
	Logs        []LogEntry     `cbor:"lg,omitempty" json:"logs,omitempty"`
	Job         *CheckJob      `cbor:"j,omitempty" json:"job,omitempty"`
	Result      *check.Outcome `cbor:"cr,omitempty" json:"result,omitempty"`
	Error       string         `cbor:"e,omitempty" json:"error,omitempty"`
}

type CheckJob struct {
	Type     string `cbor:"t" json:"type"`
	Target   string `cbor:"tg" json:"target"`
	Interval int    `cbor:"i" json:"intervalSeconds"`
	Timeout  int    `cbor:"to" json:"timeoutSeconds"`
	Retries  int    `cbor:"rt" json:"retries"`
	Config   []byte `cbor:"c,omitempty" json:"config,omitempty"`
}

type MetricLabel struct {
	Name  string `cbor:"n" json:"name"`
	Value string `cbor:"v" json:"value"`
}

type MetricSample struct {
	Labels      []MetricLabel `cbor:"l" json:"labels"`
	TimestampMS int64         `cbor:"ts" json:"timestampMs"`
	Value       float64       `cbor:"v" json:"value"`
}

type LogEntry struct {
	TimestampNS int64             `cbor:"ts" json:"timestampNs"`
	Service     string            `cbor:"sv" json:"service"`
	Severity    string            `cbor:"lv" json:"severity"`
	Body        string            `cbor:"b" json:"body"`
	Source      string            `cbor:"so,omitempty" json:"source,omitempty"`
	Container   string            `cbor:"ct,omitempty" json:"container,omitempty"`
	Path        string            `cbor:"p,omitempty" json:"path,omitempty"`
	Attributes  map[string]string `cbor:"a,omitempty" json:"attributes,omitempty"`
}

type HostSample struct {
	TimestampMS    int64             `cbor:"ts" json:"timestampMs"`
	Hostname       string            `cbor:"hn" json:"hostname"`
	OS             string            `cbor:"os" json:"os"`
	Arch           string            `cbor:"ar" json:"arch"`
	Kernel         string            `cbor:"k" json:"kernel"`
	Cores          int               `cbor:"co" json:"cores"`
	MemoryBytes    uint64            `cbor:"mb" json:"memoryBytes"`
	UptimeSeconds  uint64            `cbor:"up" json:"uptimeSeconds"`
	AgentVersion   string            `cbor:"av" json:"agentVersion"`
	CPUPct         float64           `cbor:"cp" json:"cpuPct"`
	CPUPerCore     []float64         `cbor:"cc,omitempty" json:"cpuPerCore,omitempty"`
	CPUStealPct    float64           `cbor:"cs" json:"cpuStealPct"`
	CPUIOWaitPct   float64           `cbor:"ci" json:"cpuIOWaitPct"`
	Load1          float64           `cbor:"l1" json:"load1"`
	Load5          float64           `cbor:"l5" json:"load5"`
	Load15         float64           `cbor:"l15" json:"load15"`
	MemTotalBytes  uint64            `cbor:"mt" json:"memTotalBytes"`
	MemUsedBytes   uint64            `cbor:"mu" json:"memUsedBytes"`
	MemAvailBytes  uint64            `cbor:"ma" json:"memAvailBytes"`
	MemPct         float64           `cbor:"mp" json:"memPct"`
	SwapTotalBytes uint64            `cbor:"st" json:"swapTotalBytes"`
	SwapUsedBytes  uint64            `cbor:"su" json:"swapUsedBytes"`
	SwapPct        float64           `cbor:"sp" json:"swapPct"`
	DiskPct        float64           `cbor:"dp" json:"diskPct"`
	NetRxBPS       float64           `cbor:"nr" json:"netRxBPS"`
	NetTxBPS       float64           `cbor:"nt" json:"netTxBPS"`
	DiskReadBPS    float64           `cbor:"dr" json:"diskReadBPS"`
	DiskWriteBPS   float64           `cbor:"dw" json:"diskWriteBPS"`
	Disks          []DiskSample      `cbor:"d,omitempty" json:"disks,omitempty"`
	Net            []NetSample       `cbor:"ntw,omitempty" json:"net,omitempty"`
	Temps          []TempSample      `cbor:"tmp,omitempty" json:"temps,omitempty"`
	GPUs           []GPUSample       `cbor:"gpu,omitempty" json:"gpus,omitempty"`
	SMART          []SMARTSample     `cbor:"sm,omitempty" json:"smart,omitempty"`
	Battery        *BatterySample    `cbor:"bat,omitempty" json:"battery,omitempty"`
	Containers     []ContainerSample `cbor:"ctr,omitempty" json:"containers,omitempty"`
}

type DiskSample struct {
	Device     string  `cbor:"d" json:"device"`
	Mountpoint string  `cbor:"m" json:"mountpoint"`
	FSType     string  `cbor:"fs" json:"fsType"`
	TotalBytes uint64  `cbor:"t" json:"totalBytes"`
	UsedBytes  uint64  `cbor:"u" json:"usedBytes"`
	AvailBytes uint64  `cbor:"a" json:"availBytes"`
	Pct        float64 `cbor:"p" json:"pct"`
	ReadBPS    float64 `cbor:"rb" json:"readBPS"`
	WriteBPS   float64 `cbor:"wb" json:"writeBPS"`
	ReadIOPS   float64 `cbor:"ri" json:"readIOPS"`
	WriteIOPS  float64 `cbor:"wi" json:"writeIOPS"`
	LatencyMS  float64 `cbor:"la" json:"latencyMS"`
}

type NetSample struct {
	Iface string  `cbor:"i" json:"iface"`
	RxBPS float64 `cbor:"r" json:"rxBPS"`
	TxBPS float64 `cbor:"t" json:"txBPS"`
}

type TempSample struct {
	Sensor  string  `cbor:"s" json:"sensor"`
	Celsius float64 `cbor:"c" json:"celsius"`
}

type GPUSample struct {
	Vendor        string  `cbor:"vn" json:"vendor"`
	Name          string  `cbor:"n" json:"name"`
	Index         int     `cbor:"i" json:"index"`
	UtilPct       float64 `cbor:"u" json:"utilPct"`
	MemUsedBytes  uint64  `cbor:"mu" json:"memUsedBytes"`
	MemTotalBytes uint64  `cbor:"mt" json:"memTotalBytes"`
	TempC         float64 `cbor:"tc" json:"tempC"`
	PowerW        float64 `cbor:"pw" json:"powerW"`
}

type SMARTSample struct {
	Device       string  `cbor:"d" json:"device"`
	Model        string  `cbor:"m" json:"model"`
	Healthy      bool    `cbor:"h" json:"healthy"`
	TempC        float64 `cbor:"tc" json:"tempC"`
	PowerOnHours uint64  `cbor:"ph" json:"powerOnHours"`
	WearPct      float64 `cbor:"w" json:"wearPct"`
}

type BatterySample struct {
	Present bool    `cbor:"pr" json:"present"`
	Pct     float64 `cbor:"p" json:"pct"`
	Status  string  `cbor:"s" json:"status"`
	PowerW  float64 `cbor:"pw" json:"powerW"`
}

type ContainerSample struct {
	ID         string            `cbor:"id" json:"id"`
	Name       string            `cbor:"n" json:"name"`
	Image      string            `cbor:"im" json:"image"`
	Runtime    string            `cbor:"rt" json:"runtime"`
	State      string            `cbor:"st" json:"state"`
	Health     string            `cbor:"hl" json:"health"`
	Restarts   int               `cbor:"re" json:"restarts"`
	CPUPct     float64           `cbor:"cp" json:"cpuPct"`
	MemBytes   uint64            `cbor:"mu" json:"memBytes"`
	MemLimit   uint64            `cbor:"ml" json:"memLimit"`
	NetRxBPS   float64           `cbor:"nr" json:"netRxBPS"`
	NetTxBPS   float64           `cbor:"nt" json:"netTxBPS"`
	BlockRdBPS float64           `cbor:"br" json:"blockRdBPS"`
	BlockWrBPS float64           `cbor:"bw" json:"blockWrBPS"`
	Labels     map[string]string `cbor:"lb,omitempty" json:"labels,omitempty"`
}

func Encode(f Frame) ([]byte, error) {
	b, err := encMode.Marshal(f)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFrameBytes {
		return nil, fmt.Errorf("agent frame exceeds %d bytes", MaxFrameBytes)
	}
	return b, nil
}

func Decode(raw []byte) (Frame, error) {
	if len(raw) == 0 {
		return Frame{}, errors.New("empty agent frame")
	}
	if len(raw) > MaxFrameBytes {
		return Frame{}, fmt.Errorf("agent frame exceeds %d bytes", MaxFrameBytes)
	}
	var f Frame
	if err := decMode.Unmarshal(raw, &f); err != nil {
		return Frame{}, err
	}
	return f, nil
}
