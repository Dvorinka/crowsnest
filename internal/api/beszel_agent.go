// Ported from henrygd/beszel v0.21.2 internal/hub/agent_connect.go,
// internal/hub/ws/handlers.go and internal/hub/ws/ws.go (MIT, henrygd).
// https://github.com/henrygd/beszel/tree/v0.21.2
//
// connectBeszelAgent implements the pinned Beszel v0.21.2 agent WebSocket
// handshake on /api/beszel/agent-connect. The hub (crowsnest) accepts an
// unmodified Beszel agent outbound WebSocket connection, verifies the X-Token
// and X-Beszel headers exactly as the v0.21.2 hub does, sends a
// CheckFingerprint challenge signed with an Ed25519 SSH key, then polls the
// agent with GetData requests and persists each sample through the scoped host
// path. No session cookie or user login is required.
package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/ingest/agentproto"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

// beszelPollInterval is the GetData polling interval. The v0.21.2 hub default
// is 60s. Tests override this to accelerate repeated-sample verification.
var beszelPollInterval = 60 * time.Second

// beszelHubSigner provides the Ed25519 SSH signer used to sign the token
// challenge during the CheckFingerprint handshake. In a migration the operator
// imports the existing Beszel hub's private key so unmodified agents (configured
// with the hub's public key) accept the signature. For fresh deployments a key
// pair is generated and the public key is shown for agent configuration.
type beszelHubSigner struct {
	mu      sync.Mutex
	signer  ssh.Signer
	dataDir string
}

func newBeszelHubSigner(dataDir string) *beszelHubSigner {
	return &beszelHubSigner{dataDir: dataDir}
}

// Signer returns the SSH signer used for CheckFingerprint challenges.
// Like the pinned Beszel v0.21.2 hub, a non-empty data directory persists
// the Ed25519 private key as id_ed25519 (0600) and its public key as
// id_ed25519.pub (0644) so unmodified agents keep their configured KEY
// across restarts. With no data directory (tests), a process key is used.
func (s *beszelHubSigner) Signer() (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer != nil {
		return s.signer, nil
	}
	if s.dataDir != "" {
		keyPath := filepath.Join(s.dataDir, "id_ed25519")
		if raw, err := os.ReadFile(keyPath); err == nil {
			signer, err := ssh.ParsePrivateKey(raw)
			if err != nil {
				return nil, fmt.Errorf("parse beszel hub key %s: %w", keyPath, err)
			}
			s.signer = signer
			return signer, nil
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read beszel hub key %s: %w", keyPath, err)
		}
		if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
			return nil, fmt.Errorf("create beszel key directory: %w", err)
		}
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate beszel hub ed25519 key: %w", err)
		}
		block, err := ssh.MarshalPrivateKey(priv, "")
		if err != nil {
			return nil, fmt.Errorf("marshal beszel hub private key: %w", err)
		}
		if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
			return nil, fmt.Errorf("write beszel hub key: %w", err)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			return nil, fmt.Errorf("create beszel hub ssh signer: %w", err)
		}
		_ = os.WriteFile(filepath.Join(s.dataDir, "id_ed25519.pub"), ssh.MarshalAuthorizedKey(signer.PublicKey()), 0o644)
		s.signer = signer
		return signer, nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate beszel hub ed25519 key: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, fmt.Errorf("create beszel hub ssh signer: %w", err)
	}
	s.signer = signer
	return signer, nil
}

// PublicKey returns the SSH public key in authorized_keys format for agent
// configuration (KEY environment variable).
func (s *beszelHubSigner) PublicKey() (string, error) {
	signer, err := s.Signer()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

// connectBeszelAgent is the pinned Beszel v0.21.2 agent WebSocket endpoint.
//
// Wire contract (henrygd/beszel v0.21.2):
//   - Path: GET /api/beszel/agent-connect (WebSocket upgrade, no auth middleware)
//   - Headers: X-Token (agent token, max 64 chars), X-Beszel (agent semver)
//   - Hub -> agent: CBOR HubRequest {0: action, 1: data, 2: id} (keyasint)
//   - CheckFingerprint (action=1): data = {0: signature, 1: needSysInfo}
//   - Agent -> hub: CBOR AgentResponse {0: id, 2: fingerprint} (keyasint)
//   - GetData (action=0): data = {0: cacheTimeMs, 1: includeDetails}
//   - Agent -> hub: CBOR AgentResponse {0: id, 1: CombinedData} (keyasint)
//
// Source: internal/hub/api.go:204, internal/hub/agent_connect.go,
// internal/hub/ws/handlers.go, internal/common/common-ws.go (v0.21.2).
var beszelSemverRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

func (h *handlers) connectBeszelAgent(c *gin.Context) {
	token := strings.TrimSpace(c.GetHeader("X-Token"))
	agentVersion := strings.TrimSpace(c.GetHeader("X-Beszel"))
	if token == "" || agentVersion == "" || len(token) > 64 {
		// Match v0.21.2 validateAgentHeaders: missing/empty/oversized headers
		// are rejected with 400 before any token lookup.
		c.Writer.WriteHeader(http.StatusBadRequest)
		return
	}
	if !beszelSemverRE.MatchString(agentVersion) {
		// Match v0.21.2 semver.Parse rejection after token lookup exists;
		// header shape errors stay 400 while a non-semver version is 401.
		c.Writer.WriteHeader(http.StatusUnauthorized)
		_, _ = c.Writer.Write([]byte("Invalid agent version"))
		return
	}
	if !beszelSemverRE.MatchString(agentVersion) {
		c.Writer.WriteHeader(http.StatusUnauthorized)
		_, _ = c.Writer.Write([]byte("Invalid agent version"))
		return
	}

	reqCtx := c.Request.Context()
	host, err := h.store.FindHostByBeszelToken(reqCtx, token)
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalid) {
		// Match v0.21.2: unknown token gets 401 "Invalid token".
		c.Writer.WriteHeader(http.StatusUnauthorized)
		_, _ = c.Writer.Write([]byte("Invalid token"))
		return
	}
	if err != nil {
		c.Writer.WriteHeader(http.StatusServiceUnavailable)
		return
	}

	project, err := h.store.ProjectByID(reqCtx, host.ProjectID)
	if errors.Is(err, store.ErrNotFound) {
		c.Writer.WriteHeader(http.StatusUnauthorized)
		_, _ = c.Writer.Write([]byte("Invalid token"))
		return
	}
	if err != nil {
		c.Writer.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ctx := store.WithProject(reqCtx, host.ProjectID)
	ctx = store.WithWorkspace(ctx, project.WorkspaceID)
	st := h.store.ForProject(host.ProjectID).ForWorkspace(project.WorkspaceID)

	enabled, err := hostModuleEnabled(ctx, st)
	if err != nil {
		c.Writer.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if !enabled {
		fail(c, http.StatusForbidden, "module_disabled", "The hosts module is not enabled for this project.")
		return
	}

	upgrader := websocket.Upgrader{
		HandshakeTimeout: 10 * time.Second,
		CheckOrigin:      func(r *http.Request) bool { return true },
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log.Warn("beszel agent websocket upgrade failed", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(proto.MaxFrameBytes)

	if h.agentHub != nil {
		unregister := h.agentHub.register(host.ID, conn)
		defer unregister()
	}

	signer, err := h.beszelSigner.Signer()
	if err != nil {
		h.log.Warn("beszel hub signer unavailable", "error", err)
		return
	}

	// CheckFingerprint handshake (v0.21.2 internal/hub/ws/handlers.go
	// GetFingerprint): sign the raw token bytes with the hub's Ed25519 key and
	// send the signature as the challenge. The agent verifies it against its
	// configured public key and responds with its fingerprint.
	challenge := []byte(token)
	sig, err := signer.Sign(rand.Reader, challenge)
	if err != nil {
		h.log.Warn("beszel fingerprint sign failed", "error", err)
		return
	}

	var requestID uint32 = 1
	fpReq := agentproto.BeszelFingerprintRequest{
		Signature:   sig.Blob,
		NeedSysInfo: false,
	}
	fpReqRaw, err := agentproto.EncodeBeszelHubRequest(agentproto.BeszelActionCheckFingerprint, fpReq, &requestID)
	if err != nil {
		h.log.Warn("beszel fingerprint request encode failed", "error", err)
		return
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, fpReqRaw); err != nil {
		h.log.Warn("beszel fingerprint request write failed", "error", err)
		return
	}

	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		h.log.Warn("beszel fingerprint response read failed", "error", err)
		return
	}
	fpResp, err := agentproto.DecodeBeszelAgentResponse(raw)
	if err != nil {
		h.log.Warn("beszel fingerprint response decode failed", "error", err)
		return
	}
	if fpResp.Error != "" {
		h.log.Warn("beszel agent returned error", "error", fpResp.Error)
		return
	}
	if fpResp.Fingerprint == nil || fpResp.Fingerprint.Fingerprint == "" {
		h.log.Warn("beszel agent sent no fingerprint")
		return
	}

	// Verify or store the fingerprint, matching v0.21.2
	// handleSingleRecord: first connect stores it, subsequent connects must match.
	storedFP, err := st.HostBeszelFingerprint(ctx, host.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("beszel fingerprint lookup failed", "error", err)
		return
	}
	if storedFP == "" {
		if err := st.SetHostBeszelFingerprint(ctx, host.ID, fpResp.Fingerprint.Fingerprint); err != nil {
			h.log.Warn("beszel fingerprint store failed", "error", err)
			return
		}
	} else if storedFP != fpResp.Fingerprint.Fingerprint {
		h.log.Warn("beszel fingerprint mismatch", "host", host.ID)
		return
	}

	// Update host facts from the fingerprint response system info.
	if fpResp.Fingerprint.Hostname != "" || fpResp.Fingerprint.Name != "" {
		facts := store.HostFacts{
			Hostname:     fpResp.Fingerprint.Hostname,
			AgentVersion: agentVersion,
		}
		if err := st.StoreHostMetrics(ctx, host.ID, facts, nil); err != nil {
			h.log.Warn("beszel host facts store failed", "host", host.ID, "error", err)
		}
	}

	h.log.Info("beszel agent connected", "host", host.Name, "id", host.ID, "version", agentVersion)

	// GetData polling loop. The v0.21.2 hub pulls data from the agent on each
	// collection interval; the agent does not push. We send GetData requests and
	// persist every response, not just the first. The default 60s matches the
	// Beszel hub's default poll interval.
	interval := beszelPollInterval
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var nextRequestID uint32 = 2
	canWrite := func() bool {
		valid, err := st.BeszelHostTokenValid(ctx, host.ID, token)
		if err != nil || !valid {
			return false
		}
		enabled, err := hostModuleEnabled(ctx, st)
		if err != nil || !enabled {
			return false
		}
		return true
	}

	pollOnce := func() bool {
		if !canWrite() {
			return false
		}
		id := nextRequestID
		nextRequestID++
		opts := agentproto.BeszelDataRequestOptions{
			// v0.21.2 attachSystemDetails only attaches Details for the default
			// 60s cache interval when includeDetails is requested.
			CacheTimeMs:    60000,
			IncludeDetails: true,
		}
		reqRaw, err := agentproto.EncodeBeszelHubRequest(agentproto.BeszelActionGetData, opts, &id)
		if err != nil {
			h.log.Warn("beszel getdata request encode failed", "error", err)
			return false
		}
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := conn.WriteMessage(websocket.BinaryMessage, reqRaw); err != nil {
			h.log.Warn("beszel getdata request write failed", "error", err)
			return false
		}
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			h.log.Warn("beszel getdata response read failed", "error", err)
			return false
		}
		resp, err := agentproto.DecodeBeszelAgentResponse(raw)
		if err != nil {
			h.log.Warn("beszel getdata response decode failed", "error", err)
			return false
		}
		if resp.Error != "" {
			h.log.Warn("beszel agent getdata error", "error", resp.Error)
			return true // agent error, not a transport failure; keep polling
		}
		if resp.SystemData == nil {
			// Try the generic Data field (0.18+ agents).
			if len(resp.Data) > 0 {
				var cd agentproto.BeszelCombinedData
				if err := cbor.Unmarshal(resp.Data, &cd); err == nil {
					resp.SystemData = &cd
				}
			}
		}
		if resp.SystemData == nil {
			h.log.Warn("beszel agent sent no system data")
			return true
		}

		sample := agentproto.BeszelCombinedDataToHostSample(resp.SystemData, time.Now())
		m, err := json.Marshal(sample)
		if err != nil {
			h.log.Warn("beszel sample encode failed", "host", host.ID, "error", err)
			return true
		}
		facts := store.HostFacts{
			Hostname:      sample.Hostname,
			OS:            sample.OS,
			Arch:          sample.Arch,
			Kernel:        sample.Kernel,
			Cores:         sample.Cores,
			MemoryBytes:   int64(sample.MemoryBytes),
			UptimeSeconds: int64(sample.UptimeSeconds),
			AgentVersion:  sample.AgentVersion,
		}
		if err := st.StoreHostMetrics(ctx, host.ID, facts, m); err != nil {
			h.log.Warn("beszel metrics store failed", "host", host.ID, "error", err)
		}
		storeHostContainers(ctx, st, h.entities, host, &sample)
		cutoff := time.Now().Add(-max(3*interval, time.Minute))
		if _, err := st.ExpireHostContainers(ctx, host.ID, cutoff); err != nil {
			h.log.Warn("beszel container expiry failed", "host", host.ID, "error", err)
		}
		if h.metrics != nil && h.metricsEnabled(ctx, host.ProjectID) {
			if _, err := h.metrics.WriteSamples(ctx, host.ProjectID, work.HostSampleMetrics(*host, &sample), nil); err != nil {
				h.log.Warn("beszel TSDB metrics write failed", "host", host.ID, "error", err)
			}
		}
		return true
	}

	// Accept the first sample immediately, then poll on the interval.
	if !pollOnce() {
		return
	}
	for range ticker.C {
		if !pollOnce() {
			return
		}
	}
}
