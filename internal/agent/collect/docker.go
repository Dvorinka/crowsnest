// Ported from henrygd/beszel agent/docker.go (MIT, henrygd).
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

type DockerCollector struct {
	socket  string
	runtime string
	client  *http.Client

	mu   sync.Mutex
	prev map[string]dockerPrevStats
}

type dockerPrevStats struct {
	at        time.Time
	netRx     uint64
	netTx     uint64
	blockRead uint64
	blockWr   uint64
}

func detectDockerSocket(explicit string) (socketPath, runtimeName string) {
	explicit = strings.TrimSpace(explicit)
	if explicit == "" {
		if env := strings.TrimSpace(os.Getenv("DOCKER_HOST")); strings.HasPrefix(env, "unix://") {
			explicit = strings.TrimPrefix(env, "unix://")
		}
	}
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			rt := "docker"
			if strings.Contains(strings.ToLower(explicit), "podman") {
				rt = "podman"
			}
			return explicit, rt
		}
		return "", ""
	}
	candidates := []struct{ path, runtime string }{
		{"/var/run/docker.sock", "docker"},
		{"/run/podman/podman.sock", "podman"},
	}
	for _, c := range candidates {
		if _, err := os.Stat(c.path); err == nil {
			return c.path, c.runtime
		}
	}
	return "", ""
}

func NewDockerCollector(explicitSocket string) *DockerCollector {
	sock, rt := detectDockerSocket(explicitSocket)
	if sock == "" {
		return nil
	}
	return newDockerCollectorWithSocket(sock, rt)
}

func newDockerCollectorWithSocket(sock, rt string) *DockerCollector {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
		DisableKeepAlives: false,
	}
	return &DockerCollector{
		socket:  sock,
		runtime: rt,
		client:  &http.Client{Transport: tr, Timeout: 3 * time.Second},
		prev:    map[string]dockerPrevStats{},
	}
}

type dockerListEntry struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Labels map[string]string `json:"Labels"`
}

type dockerStatsPayload struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint64 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint64 `json:"online_cpus"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
	BlkioStats struct {
		IoServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
}

type dockerInspectPayload struct {
	RestartCount int `json:"RestartCount"`
	State        struct {
		Health struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
}

func (d *DockerCollector) getJSON(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return http.ErrNoLocation
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDockerBodyBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func (d *DockerCollector) Collect(ctx context.Context) []proto.ContainerSample {
	if d == nil || d.client == nil {
		return nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var list []dockerListEntry
	if err := d.getJSON(listCtx, "/containers/json?all=1", &list); err != nil {
		return nil
	}
	if len(list) == 0 {
		return nil
	}
	now := time.Now()
	out := make([]proto.ContainerSample, len(list))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, c := range list {
		wg.Add(1)
		go func(idx int, entry dockerListEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			name := entry.ID
			if len(entry.Names) > 0 {
				name = strings.TrimPrefix(entry.Names[0], "/")
			}
			cid := entry.ID
			if len(cid) > 12 {
				cid = cid[:12]
			}
			labels := map[string]string{}
			for _, k := range []string{"crowsnest.service", "com.docker.compose.service", "app.kubernetes.io/name"} {
				if v := strings.TrimSpace(entry.Labels[k]); v != "" {
					labels[k] = v
				}
			}
			sample := proto.ContainerSample{
				ID:      cid,
				Name:    name,
				Image:   entry.Image,
				Runtime: d.runtime,
				State:   strings.ToLower(entry.State),
				Labels:  labels,
			}
			var insp dockerInspectPayload
			if d.getJSON(ctx, "/containers/"+url.PathEscape(entry.ID)+"/json", &insp) == nil {
				sample.Restarts = insp.RestartCount
				sample.Health = strings.ToLower(insp.State.Health.Status)
			}
			if sample.State == "running" {
				var st dockerStatsPayload
				if d.getJSON(ctx, "/containers/"+url.PathEscape(entry.ID)+"/stats?stream=false", &st) == nil {
					cpuDelta := float64(deltaU64(st.CPUStats.CPUUsage.TotalUsage, st.PreCPUStats.CPUUsage.TotalUsage))
					sysDelta := float64(deltaU64(st.CPUStats.SystemCPUUsage, st.PreCPUStats.SystemCPUUsage))
					cpus := float64(st.CPUStats.OnlineCPUs)
					if cpus == 0 {
						cpus = 1
					}
					if sysDelta > 0 && cpuDelta > 0 {
						sample.CPUPct = round2((cpuDelta / sysDelta) * cpus * 100.0)
					}
					memUsed := st.MemoryStats.Usage
					if cache := st.MemoryStats.Stats["inactive_file"]; cache > 0 && memUsed > cache {
						memUsed -= cache
					}
					sample.MemBytes = memUsed
					sample.MemLimit = st.MemoryStats.Limit

					var netRx, netTx uint64
					for _, nw := range st.Networks {
						netRx += nw.RxBytes
						netTx += nw.TxBytes
					}
					var blkR, blkW uint64
					for _, b := range st.BlkioStats.IoServiceBytesRecursive {
						switch strings.ToLower(b.Op) {
						case "read":
							blkR += b.Value
						case "write":
							blkW += b.Value
						}
					}
					d.mu.Lock()
					if prev, ok := d.prev[cid]; ok {
						dt := now.Sub(prev.at).Seconds()
						if dt > 0 {
							sample.NetRxBPS = round2(float64(deltaU64(netRx, prev.netRx)) / dt)
							sample.NetTxBPS = round2(float64(deltaU64(netTx, prev.netTx)) / dt)
							sample.BlockRdBPS = round2(float64(deltaU64(blkR, prev.blockRead)) / dt)
							sample.BlockWrBPS = round2(float64(deltaU64(blkW, prev.blockWr)) / dt)
						}
					}
					d.prev[cid] = dockerPrevStats{at: now, netRx: netRx, netTx: netTx, blockRead: blkR, blockWr: blkW}
					d.mu.Unlock()
				}
			}
			out[idx] = sample
		}(i, c)
	}
	wg.Wait()
	return out
}
