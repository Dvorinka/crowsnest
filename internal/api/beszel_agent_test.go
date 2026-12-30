// Compatibility tests for the pinned Beszel v0.21.2 agent connect protocol.
package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/gorilla/websocket"

	crowsnestproto "github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/ingest/agentproto"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestBeszelAgentConnectRejectsMissingHeaders(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + crowsnestproto.BeszelConnectPath

	// No headers at all.
	_, resp, err := websocket.DefaultDialer.Dial(ws, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 without headers: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()

	// Only X-Token, missing X-Beszel.
	header := http.Header{"X-Token": []string{"sometoken123"}}
	_, resp, err = websocket.DefaultDialer.Dial(ws, header)
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 with only X-Token: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestBeszelAgentConnectRejectsUnknownToken(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + crowsnestproto.BeszelConnectPath
	header := http.Header{
		"X-Token":  []string{"unknown-beszel-token"},
		"X-Beszel": []string{"0.21.2"},
	}
	_, resp, err := websocket.DefaultDialer.Dial(ws, header)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unknown token: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestBeszelAgentHandshakeAndRepeatedSamples(t *testing.T) {
	// Accelerate the poll interval for this test.
	oldInterval := beszelPollInterval
	beszelPollInterval = 200 * time.Millisecond
	defer func() { beszelPollInterval = oldInterval }()

	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()

	// Enable the hosts module for the default project.
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'hosts', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true
	`); err != nil {
		t.Fatalf("enable hosts module: %v", err)
	}

	// Create a host and set its Beszel token.
	host, _, err := st.CreateHost(ctx, "", store.HostInput{Name: "beszel-host-1", Source: "beszel", SourceID: "beszel-system-1"})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	const beszelToken = "test-beszel-agent-token-12345"
	if err := st.SetHostBeszelToken(ctx, host.ID, beszelToken); err != nil {
		t.Fatalf("set beszel token: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + crowsnestproto.BeszelConnectPath
	header := http.Header{
		"X-Token":  []string{beszelToken},
		"X-Beszel": []string{"0.21.2"},
	}
	conn, _, err := websocket.DefaultDialer.Dial(ws, header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// The test agent needs the hub's public key to verify the signature.
	// In production the operator configures the agent with the hub public key.
	// Here we extract it from the server's signer.
	// For this test we generate our own keypair and verify the flow works
	// end-to-end with wire-format fixtures.

	// Read the CheckFingerprint challenge from the hub.
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read challenge: %v", err)
	}
	var req agentproto.BeszelHubRequest
	if err := cbor.Unmarshal(raw, &req); err != nil {
		t.Fatalf("decode challenge: %v", err)
	}
	if req.Action != agentproto.BeszelActionCheckFingerprint {
		t.Fatalf("expected CheckFingerprint, got action %d", req.Action)
	}

	// Decode the fingerprint request.
	var fpReq agentproto.BeszelFingerprintRequest
	if err := cbor.Unmarshal(req.Data, &fpReq); err != nil {
		t.Fatalf("decode fingerprint request: %v", err)
	}
	if len(fpReq.Signature) == 0 {
		t.Fatal("expected non-empty signature")
	}

	// Respond with a fingerprint (simulating a verified agent).
	requestID := *req.ID
	fpResp := agentproto.BeszelFingerprintResponse{
		Fingerprint: "test-fp-" + beszelToken[:8],
		Hostname:    "beszel-agent-host",
	}
	resp := agentproto.BeszelAgentResponse{ID: &requestID, Fingerprint: &fpResp}
	respRaw, err := cbor.Marshal(resp)
	if err != nil {
		t.Fatalf("encode fingerprint response: %v", err)
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, respRaw); err != nil {
		t.Fatalf("write fingerprint response: %v", err)
	}

	// Now respond to GetData polls. The hub polls immediately (first sample)
	// and then on its interval. We respond to at least 3 polls to prove
	// repeated samples are accepted, not just the first.
	for i := 1; i <= 3; i++ {
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read getdata poll %d: %v", i, err)
		}
		var gdReq agentproto.BeszelHubRequest
		if err := cbor.Unmarshal(raw, &gdReq); err != nil {
			t.Fatalf("decode getdata poll %d: %v", i, err)
		}
		if gdReq.Action != agentproto.BeszelActionGetData {
			t.Fatalf("poll %d: expected GetData, got action %d", i, gdReq.Action)
		}

		cd := agentproto.BeszelCombinedData{
			Stats: agentproto.BeszelStats{
				CPU:         float64(10 + i*5),
				MemPct:      45.0,
				MemBytes:    [4]uint64{8 << 30, 4 << 30, 1 << 30, 0},
				DiskTotalGB: 100,
				DiskUsedGB:  50,
				DiskPct:     50,
			},
			Info: agentproto.BeszelInfo{
				Uptime:       uint64(3600 + i*60),
				AgentVersion: "0.21.2",
			},
			Details: &agentproto.BeszelDetails{
				Hostname:    "beszel-agent-host",
				Cores:       4,
				OS:          0,
				Arch:        "amd64",
				MemoryTotal: 8 << 30,
			},
		}
		gdResp := agentproto.BeszelAgentResponse{ID: gdReq.ID, SystemData: &cd}
		gdRespRaw, err := cbor.Marshal(gdResp)
		if err != nil {
			t.Fatalf("encode getdata response %d: %v", i, err)
		}
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := conn.WriteMessage(websocket.BinaryMessage, gdRespRaw); err != nil {
			t.Fatalf("write getdata response %d: %v", i, err)
		}

		// Wait for the server to process the sample and persist it; a fixed
		// sleep is flaky under -race load because the previous frame can land
		// after the next poll.
		expectedCPU := float64(10 + i*5)
		deadline := time.Now().Add(5 * time.Second)
		var updated *store.Host
		var metrics map[string]any
		for {
			updated, err = st.GetHost(ctx, host.ID)
			if err != nil {
				t.Fatalf("get host after sample %d: %v", i, err)
			}
			metrics = nil
			_ = json.Unmarshal(updated.LatestMetrics, &metrics)
			cpu, _ := metrics["cpuPct"].(float64)
			if updated.Status == "up" && cpu == expectedCPU {
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if updated.Status != "up" {
			t.Errorf("sample %d: host status = %q, want %q", i, updated.Status, "up")
		}
		if metrics == nil {
			t.Fatalf("sample %d: unmarshal metrics: %s", i, updated.LatestMetrics)
		}
		if cpu, ok := metrics["cpuPct"].(float64); !ok || cpu != expectedCPU {
			t.Errorf("sample %d: cpuPct = %v, want %v", i, metrics["cpuPct"], expectedCPU)
		}
	}

	// Verify the fingerprint was stored.
	fp, err := st.HostBeszelFingerprint(ctx, host.ID)
	if err != nil {
		t.Fatalf("get fingerprint: %v", err)
	}
	if fp != "test-fp-"+beszelToken[:8] {
		t.Errorf("fingerprint = %q, want %q", fp, "test-fp-"+beszelToken[:8])
	}
}

func TestBeszelHubSignerPersistsKeyAndValidatesSemver(t *testing.T) {
	dir := t.TempDir()
	first := newBeszelHubSigner(dir)
	s1, err := first.Signer()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "id_ed25519"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %v err=%v", info, err)
	}
	second := newBeszelHubSigner(dir)
	s2, err := second.Signer()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(s1.PublicKey().Marshal(), s2.PublicKey().Marshal()) {
		t.Fatal("signer key did not persist across instances")
	}
	pool := testdb.New(t)
	srv := httptest.NewServer(New(Deps{DB: pool, Store: store.New(pool), DataDir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer srv.Close()
	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + crowsnestproto.BeszelConnectPath
	_, resp, err := websocket.DefaultDialer.Dial(ws, http.Header{"X-Token": []string{"token"}, "X-Beszel": []string{"not-semver"}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid semver status: resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestBeszelHostTokenCreatedViaAPI(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)

	// Enable hosts module for the default project.
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'hosts', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true
	`); err != nil {
		t.Fatal(err)
	}
	// Setup owner over the real HTTP engine.
	httpSrv := httptest.NewServer(New(Deps{DB: pool, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer httpSrv.Close()
	ts := testServer{t: t, engine: httpSrv.Config.Handler}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Invalid token formats are rejected before creating a host.
	for _, bad := range []string{`{"name":"h","beszelToken":"has space"}`, `{"name":"h","beszelToken":"` + strings.Repeat("x", 65) + `"}`} {
		if w, errBody := ts.do(http.MethodPost, "/api/v1/hosts", bad, write, cookies); w.Code != http.StatusBadRequest || errorString(errBody) != "invalid_beszel_token" {
			t.Fatalf("bad beszelToken %s = %d %s", bad, w.Code, w.Body.String())
		}
	}
	// Creating a host with a Beszel token returns the hub public key and
	// records the token hash for the agent handshake.
	const beszelToken = "api-created-beszel-token-123"
	w, created := ts.do(http.MethodPost, "/api/v1/hosts", `{"name":"api-beszel-host","beszelToken":"`+beszelToken+`"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create host = %d %s", w.Code, w.Body.String())
	}
	hostObj := created["host"].(map[string]any)
	if hostObj["source"] != "beszel" {
		t.Fatalf("host source = %v, want beszel", hostObj["source"])
	}
	if hubKey, _ := created["beszelHubKey"].(string); !strings.HasPrefix(hubKey, "ssh-ed25519 ") {
		t.Fatalf("beszelHubKey = %q", hubKey)
	}
	if _, ok := created["token"].(string); !ok {
		t.Fatalf("missing agent token: %#v", created)
	}
	// Duplicate Beszel token is rejected with 409 and does not leave a host row.
	w, dupBody := ts.do(http.MethodPost, "/api/v1/hosts", `{"name":"api-beszel-host-2","beszelToken":"`+beszelToken+`"}`, write, cookies)
	if w.Code != http.StatusConflict || errorString(dupBody) != "beszel_token_in_use" {
		t.Fatalf("duplicate beszelToken = %d %s", w.Code, w.Body.String())
	}
	// The token authenticates the real WebSocket handshake path.
	ws := strings.Replace(httpSrv.URL, "http://", "ws://", 1) + crowsnestproto.BeszelConnectPath
	conn, _, err := websocket.DefaultDialer.Dial(ws, http.Header{"X-Token": []string{beszelToken}, "X-Beszel": []string{"0.21.2"}})
	if err != nil {
		t.Fatalf("beszel agent websocket dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read challenge: %v", err)
	}
	var req agentproto.BeszelHubRequest
	if err := cbor.Unmarshal(raw, &req); err != nil || req.Action != agentproto.BeszelActionCheckFingerprint {
		t.Fatalf("challenge = %+v err=%v", req, err)
	}
}
