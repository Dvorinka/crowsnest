package collect

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestDockerCollectorUnixSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"Id":     "abcdef1234567890",
				"Names":  []string{"/api-web"},
				"Image":  "ghcr.io/example/api:1.2",
				"State":  "running",
				"Labels": map[string]string{"crowsnest.service": "api", "secret.label": "ignored"},
			},
			{
				"Id":    "deadbeef12345678",
				"Names": []string{"/worker-old"},
				"Image": "ghcr.io/example/worker:1.0",
				"State": "exited",
			},
		})
	})
	mux.HandleFunc("/containers/abcdef1234567890/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"RestartCount": 2,
			"State":        map[string]any{"Health": map[string]any{"Status": "healthy"}},
		})
	})
	mux.HandleFunc("/containers/deadbeef12345678/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"RestartCount": 0})
	})
	mux.HandleFunc("/containers/abcdef1234567890/stats", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": 250}, "system_cpu_usage": 1000, "online_cpus": 2},
			"precpu_stats": map[string]any{"cpu_usage": map[string]any{"total_usage": 150}, "system_cpu_usage": 600, "online_cpus": 2},
			"memory_stats": map[string]any{"usage": 120 << 20, "limit": 512 << 20, "stats": map[string]any{"inactive_file": 20 << 20}},
			"networks":     map[string]any{"eth0": map[string]any{"rx_bytes": 1024, "tx_bytes": 2048}},
			"blkio_stats":  map[string]any{"io_service_bytes_recursive": []map[string]any{{"op": "read", "value": 4096}, {"op": "write", "value": 8192}}},
		})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	dc := newDockerCollectorWithSocket(sock, "docker")
	got := dc.Collect(context.Background())
	if len(got) != 2 {
		t.Fatalf("got %d containers, want 2", len(got))
	}
	c := got[0]
	if c.Name != "api-web" || c.Restarts != 2 || c.Health != "healthy" || c.CPUPct != 50 {
		t.Fatalf("unexpected container sample: %+v", c)
	}
	if c.MemBytes != 100<<20 || c.Labels["crowsnest.service"] != "api" || c.Labels["secret.label"] != "" {
		t.Fatalf("unexpected container mem/labels: %+v", c)
	}
	if got[1].State != "exited" {
		t.Fatalf("unexpected exited container: %+v", got[1])
	}
}

func TestSystemCollectorSmoke(t *testing.T) {
	col := New("test", "")
	col.SkipSMART = true
	s := col.Sample(context.Background())
	if s.Cores <= 0 || s.MemTotalBytes == 0 || s.OS == "" || s.Arch == "" {
		t.Fatalf("incomplete host sample: cores=%d mem=%d os=%s arch=%s", s.Cores, s.MemTotalBytes, s.OS, s.Arch)
	}
}
