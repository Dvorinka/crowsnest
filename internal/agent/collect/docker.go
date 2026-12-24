// Package collect gathers host, container and hardware metrics for crowsnest
// agents.
package collect

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

const maxDockerBodyBytes = 4 << 20

// DockerCollector polls a local container runtime over a Unix socket.
type DockerCollector struct {
	socket  string
	runtime string
	client  *http.Client

	mu   sync.Mutex
	prev map[string]dockerCounters
}

type dockerCounters struct {
	at        time.Time
	netRx     uint64
	netTx     uint64
	blockRead uint64
	blockWr   uint64
}

func locateContainerSocket(explicit string) (socketPath, runtimeName string) {
	explicit = strings.TrimSpace(explicit)
	if explicit == "" {
		if env := strings.TrimSpace(os.Getenv("DOCKER_HOST")); strings.HasPrefix(env, "unix://") {
			explicit = strings.TrimPrefix(env, "unix://")
		}
	}
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", ""
		}
		runtimeName = "docker"
		if strings.Contains(strings.ToLower(explicit), "podman") {
			runtimeName = "podman"
		}
		return explicit, runtimeName
	}
	for _, candidate := range []struct{ path, runtime string }{
		{"/var/run/docker.sock", "docker"},
		{"/run/podman/podman.sock", "podman"},
	} {
		if _, err := os.Stat(candidate.path); err == nil {
			return candidate.path, candidate.runtime
		}
	}
	return "", ""
}

// NewDockerCollector returns nil when no container runtime socket is present.
func NewDockerCollector(explicitSocket string) *DockerCollector {
	socket, runtimeName := locateContainerSocket(explicitSocket)
	if socket == "" {
		return nil
	}
	return newDockerCollectorWithSocket(socket, runtimeName)
}

func newDockerCollectorWithSocket(socket, runtimeName string) *DockerCollector {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	return &DockerCollector{
		socket:  socket,
		runtime: runtimeName,
		client:  &http.Client{Transport: transport, Timeout: 3 * time.Second},
		prev:    map[string]dockerCounters{},
	}
}

type runtimeContainer struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Labels map[string]string `json:"Labels"`
}

type runtimeStats struct {
	CPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		CPUs   uint64 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		CPUs   uint64 `json:"online_cpus"`
	} `json:"precpu_stats"`
	Memory struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlockIO struct {
		Entries []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
}

type runtimeInspect struct {
	Restarts int `json:"RestartCount"`
	State    struct {
		Health struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
}

func (d *DockerCollector) fetch(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return http.ErrNoLocation
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDockerBodyBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

// Collect returns one sample per visible container. Transport or decoding
// failures degrade to partial or empty container data without failing host
// collection.
func (d *DockerCollector) Collect(ctx context.Context) []proto.ContainerSample {
	if d == nil || d.client == nil {
		return nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var containers []runtimeContainer
	if err := d.fetch(listCtx, "/containers/json?all=1", &containers); err != nil || len(containers) == 0 {
		return nil
	}

	collectedAt := time.Now()
	samples := make([]proto.ContainerSample, len(containers))
	workers := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for index, container := range containers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			workers <- struct{}{}
			defer func() { <-workers }()
			samples[index] = d.sampleContainer(ctx, container, collectedAt)
		}()
	}
	wg.Wait()
	return samples
}

func (d *DockerCollector) sampleContainer(ctx context.Context, container runtimeContainer, collectedAt time.Time) proto.ContainerSample {
	name := container.ID
	if len(container.Names) > 0 {
		name = strings.TrimPrefix(container.Names[0], "/")
	}
	id := container.ID
	if len(id) > 12 {
		id = id[:12]
	}
	labels := map[string]string{}
	for _, key := range []string{"crowsnest.service", "com.docker.compose.service", "app.kubernetes.io/name"} {
		if value := strings.TrimSpace(container.Labels[key]); value != "" {
			labels[key] = value
		}
	}
	sample := proto.ContainerSample{
		ID:      id,
		Name:    name,
		Image:   container.Image,
		Runtime: d.runtime,
		State:   strings.ToLower(container.State),
		Labels:  labels,
	}

	escaped := url.PathEscape(container.ID)
	var inspect runtimeInspect
	if d.fetch(ctx, "/containers/"+escaped+"/json", &inspect) == nil {
		sample.Restarts = inspect.Restarts
		sample.Health = strings.ToLower(inspect.State.Health.Status)
	}
	if sample.State != "running" {
		return sample
	}
	var stats runtimeStats
	if d.fetch(ctx, "/containers/"+escaped+"/stats?stream=false", &stats) != nil {
		return sample
	}

	cpuDelta := float64(subtractClamped(stats.CPU.Usage.Total, stats.PreCPU.Usage.Total))
	systemDelta := float64(subtractClamped(stats.CPU.System, stats.PreCPU.System))
	cpus := float64(stats.CPU.CPUs)
	if cpus == 0 {
		cpus = 1
	}
	if systemDelta > 0 && cpuDelta > 0 {
		sample.CPUPct = round2(cpuDelta / systemDelta * cpus * 100.0)
	}
	memoryUsed := stats.Memory.Usage
	if cached := stats.Memory.Stats["inactive_file"]; cached > 0 && memoryUsed > cached {
		memoryUsed -= cached
	}
	sample.MemBytes = memoryUsed
	sample.MemLimit = stats.Memory.Limit

	var netRx, netTx uint64
	for _, network := range stats.Networks {
		netRx += network.RxBytes
		netTx += network.TxBytes
	}
	var blockRead, blockWrite uint64
	for _, entry := range stats.BlockIO.Entries {
		switch strings.ToLower(entry.Op) {
		case "read":
			blockRead += entry.Value
		case "write":
			blockWrite += entry.Value
		}
	}
	d.mu.Lock()
	if previous, ok := d.prev[id]; ok {
		if seconds := collectedAt.Sub(previous.at).Seconds(); seconds > 0 {
			sample.NetRxBPS = round2(float64(subtractClamped(netRx, previous.netRx)) / seconds)
			sample.NetTxBPS = round2(float64(subtractClamped(netTx, previous.netTx)) / seconds)
			sample.BlockRdBPS = round2(float64(subtractClamped(blockRead, previous.blockRead)) / seconds)
			sample.BlockWrBPS = round2(float64(subtractClamped(blockWrite, previous.blockWr)) / seconds)
		}
	}
	d.prev[id] = dockerCounters{at: collectedAt, netRx: netRx, netTx: netTx, blockRead: blockRead, blockWr: blockWrite}
	d.mu.Unlock()
	return sample
}
