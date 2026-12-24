package work

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestFileDiscoveryAllowlistRelabelAndEscape(t *testing.T) {
	root := t.TempDir()
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "secret.json")
	if err := os.WriteFile(outside, []byte(`[{"targets":["10.9.9.9:9100"]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "services.json")
	if err := os.WriteFile(inside, []byte(`[{"targets":["10.0.0.5:9100"],"labels":{"env":"prod","__metrics_path__":"/custom"}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	disc := store.ScrapeDiscovery{
		Name:            "nodes",
		Kind:            "file",
		Job:             "node",
		IntervalSeconds: 30,
		TimeoutSeconds:  10,
		Labels:          map[string]string{"team": "core"},
		Relabel:         json.RawMessage(`[{"action":"replace","sourceLabels":["__address__"],"targetLabel":"cluster","regex":".*","replacement":"prod"}]`),
	}
	cfg, _ := json.Marshal(map[string]any{"paths": []string{inside}, "scheme": "http"})
	disc.Config = cfg
	d := Deps{FileSDAllowedRoots: []string{root}}
	targets, err := ResolveDiscovery(context.Background(), d, disc)
	if err != nil {
		t.Fatalf("resolve allowed file: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %+v, want 1", targets)
	}
	got := targets[0]
	if got.URL != "http://10.0.0.5:9100/custom" || got.Job != "node" || got.Labels["env"] != "prod" || got.Labels["team"] != "core" || got.Labels["cluster"] != "prod" {
		t.Fatalf("resolved target = %+v", got)
	}
	if strings.Contains(strings.Join(mapKeys(got.Labels), ","), "__") {
		t.Fatalf("internal labels leaked: %v", got.Labels)
	}

	// A path outside the allow-list is rejected before it is read, even though it exists.
	cfgOutside, _ := json.Marshal(map[string]any{"paths": []string{outside}})
	disc.Config = cfgOutside
	if _, err := ResolveDiscovery(context.Background(), d, disc); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("outside path error = %v, want not allowed", err)
	}
	if _, err := ResolveDiscovery(context.Background(), Deps{}, disc); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("no allow-list error = %v, want disabled", err)
	}

	// A symlink inside the allowed tree must not escape it.
	link := filepath.Join(root, "escape.json")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	cfgLink, _ := json.Marshal(map[string]any{"paths": []string{link}})
	disc.Config = cfgLink
	if _, err := ResolveDiscovery(context.Background(), d, disc); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("symlink escape error = %v, want not allowed", err)
	}
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestDNSDiscoveryChecksAnswersThroughSafenet(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	server := &dns.Server{
		PacketConn: pc,
		Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
			m := new(dns.Msg)
			m.SetReply(r)
			for _, q := range r.Question {
				if q.Qtype == dns.TypeA {
					m.Answer = append(m.Answer, &dns.A{
						Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 30},
						A:   net.ParseIP("127.0.0.1"),
					})
				}
			}
			_ = w.WriteMsg(m)
		}),
	}
	go func() { _ = server.ActivateAndServe() }()
	t.Cleanup(func() { _ = server.Shutdown() })

	disc := store.ScrapeDiscovery{
		Name: "dns", Kind: "dns", Job: "dns-job", IntervalSeconds: 30, TimeoutSeconds: 10,
		Config: json.RawMessage(`{"names":["svc.example.test"],"recordType":"A","port":9100,"scheme":"https"}`),
	}
	_, err = ResolveDiscovery(context.Background(), Deps{DNSResolver: addr}, disc)
	if err == nil || !strings.Contains(err.Error(), "safenet") {
		t.Fatalf("private DNS answer error = %v, want safenet block", err)
	}
	targets, err := ResolveDiscovery(context.Background(), Deps{DNSResolver: addr, AllowPrivate: true}, disc)
	if err != nil {
		t.Fatalf("allowed private DNS discovery: %v", err)
	}
	if len(targets) != 1 || targets[0].URL != "https://127.0.0.1:9100/metrics" {
		t.Fatalf("DNS targets = %+v", targets)
	}
}

func TestDockerDiscoveryAllowlist(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "docker.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix socket unavailable: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"Names":["/web"],"Image":"nginx:1","State":"running","Labels":{"prometheus.io/scrape":"true","prometheus.io/port":"8080","prometheus.io/path":"/custom"},"NetworkSettings":{"Networks":{"bridge":{"IPAddress":"10.1.2.3"}}}}]`))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })

	disc := store.ScrapeDiscovery{
		Name: "docker", Kind: "docker", Job: "containers", IntervalSeconds: 30, TimeoutSeconds: 10,
		Config: json.RawMessage(`{"socket":"` + socket + `"}`),
	}
	if _, err := ResolveDiscovery(context.Background(), Deps{}, disc); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("docker without allow-list error = %v", err)
	}
	otherDir := t.TempDir()
	if _, err := ResolveDiscovery(context.Background(), Deps{DockerSDAllowedSockets: []string{otherDir}}, disc); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("docker socket outside allow-list error = %v", err)
	}
	targets, err := ResolveDiscovery(context.Background(), Deps{DockerSDAllowedSockets: []string{dir}}, disc)
	if err != nil {
		t.Fatalf("allowed docker discovery: %v", err)
	}
	if len(targets) != 1 || targets[0].URL != "http://10.1.2.3:8080/custom" || targets[0].Labels["container_name"] != "web" || targets[0].Labels["container_image"] != "nginx:1" {
		t.Fatalf("docker targets = %+v", targets)
	}
}

func TestDiscoveryRefreshAddsUpdatesAndRemovesTargets(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	root := t.TempDir()
	sdFile := filepath.Join(root, "services.json")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(sdFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`[{"targets":["10.0.0.1:9100"],"labels":{"env":"prod"}}]`)
	cfg, _ := json.Marshal(map[string]any{"paths": []string{sdFile}})
	disc, err := st.CreateScrapeDiscovery(ctx, store.ScrapeDiscovery{
		Name: "nodes", Kind: "file", Job: "node", Config: cfg, Labels: map[string]string{"team": "core"},
		IntervalSeconds: 30, TimeoutSeconds: 10, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	d := Deps{Store: st, FileSDAllowedRoots: []string{root}}
	now := time.Now().UTC()
	if n, err := RefreshScrapeDiscovery(ctx, d, disc, now); err != nil || n != 1 {
		t.Fatalf("first refresh n=%d err=%v", n, err)
	}
	list := func() []store.ScrapeTarget {
		t.Helper()
		items, err := st.ListScrapeTargets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	targets := list()
	if len(targets) != 1 || targets[0].URL != "http://10.0.0.1:9100/metrics" || targets[0].Labels["env"] != "prod" || targets[0].Labels["team"] != "core" {
		t.Fatalf("first targets = %+v", targets)
	}
	// Existing target ID is preserved when refreshed unchanged.
	firstID := targets[0].ID
	if _, err := RefreshScrapeDiscovery(ctx, d, disc, now.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if again := list(); len(again) != 1 || again[0].ID != firstID {
		t.Fatalf("refresh changed IDs or count: %+v", again)
	}

	// The old target disappears and the new one appears.
	write(`[{"targets":["10.0.0.2:9100"],"labels":{"env":"stage"}}]`)
	if n, err := RefreshScrapeDiscovery(ctx, d, disc, now.Add(time.Minute)); err != nil || n != 1 {
		t.Fatalf("second refresh n=%d err=%v", n, err)
	}
	targets = list()
	if len(targets) != 1 || targets[0].URL != "http://10.0.0.2:9100/metrics" || targets[0].Labels["env"] != "stage" {
		t.Fatalf("updated targets = %+v", targets)
	}

	// An empty discovery result removes every generated target live.
	write(`[]`)
	if n, err := RefreshScrapeDiscovery(ctx, d, disc, now.Add(2*time.Minute)); err != nil || n != 0 {
		t.Fatalf("empty refresh n=%d err=%v", n, err)
	}
	if remaining := list(); len(remaining) != 0 {
		t.Fatalf("targets after empty refresh = %+v, want none", remaining)
	}

	// A disallowed path is refused and recorded without deleting/creating targets.
	outside := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(outside, []byte(`[{"targets":["10.9.9.9:9100"]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	badCfg, _ := json.Marshal(map[string]any{"paths": []string{outside}})
	disc.Config = badCfg
	if _, err := RefreshScrapeDiscovery(ctx, d, disc, now.Add(3*time.Minute)); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("disallowed refresh err = %v", err)
	}
	updated, err := st.ScrapeDiscoveryByID(ctx, disc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updated.LastError, "not allowed") {
		t.Fatalf("last error = %q", updated.LastError)
	}
}

func TestSlowScrapeDoesNotDelayOtherTargets(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'metrics'`); err != nil {
		t.Fatal(err)
	}
	d := Deps{Store: st, Metrics: ms, AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	slowEntered := make(chan struct{})
	releaseSlow := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-slowEntered:
		default:
			close(slowEntered)
		}
		<-releaseSlow
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("slow_metric 1\n"))
	}))
	defer slow.Close()
	fastCalled := make(chan struct{})
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-fastCalled:
		default:
			close(fastCalled)
		}
		_, _ = w.Write([]byte("fast_metric 1\n"))
	}))
	defer fast.Close()

	slowTarget, err := st.CreateScrapeTarget(ctx, store.ScrapeTarget{Name: "slow", Job: "slow", URL: slow.URL, IntervalSeconds: 30, TimeoutSeconds: 5, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	fastTarget, err := st.CreateScrapeTarget(ctx, store.ScrapeTarget{Name: "fast", Job: "fast", URL: fast.URL, IntervalSeconds: 30, TimeoutSeconds: 5, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE scrape_targets SET id = 'aaa_slow' WHERE id = $1`, slowTarget.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE scrape_targets SET id = 'bbb_fast' WHERE id = $1`, fastTarget.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		runDueScrapes(ctx, d, time.Now().UTC())
		close(done)
	}()
	select {
	case <-slowEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("slow target was not scraped")
	}
	// The fast target runs in its own worker while the slow target is blocked.
	select {
	case <-fastCalled:
	case <-time.After(1500 * time.Millisecond):
		close(releaseSlow)
		t.Fatal("slow target blocked the fast target")
	}
	close(releaseSlow)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("scrapes did not finish")
	}
	for _, id := range []string{"aaa_slow", "bbb_fast"} {
		var status string
		if err := pool.QueryRow(ctx, `SELECT last_status FROM scrape_targets WHERE id = $1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "up" {
			t.Fatalf("target %s last_status = %q, want up", id, status)
		}
	}
}
