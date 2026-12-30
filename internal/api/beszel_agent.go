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

// beszelPollInterval is the GetData polling cadence. Tests shorten it.
var beszelPollInterval = 60 * time.Second

// beszelHubSigner holds the Ed25519 SSH identity that signs agent token
// challenges. With a data directory the key pair persists across restarts so
// existing agents keep the public key configured as KEY.
type beszelHubSigner struct {
	mu      sync.Mutex
	signer  ssh.Signer
	dataDir string
}

func newBeszelHubSigner(dataDir string) *beszelHubSigner {
	return &beszelHubSigner{dataDir: dataDir}
}

func (s *beszelHubSigner) Signer() (ssh.Signer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer != nil {
		return s.signer, nil
	}
	if s.dataDir == "" {
		_, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate beszel hub ed25519 key: %w", err)
		}
		signer, err := ssh.NewSignerFromKey(privateKey)
		if err != nil {
			return nil, fmt.Errorf("create beszel hub ssh signer: %w", err)
		}
		s.signer = signer
		return signer, nil
	}

	keyPath := filepath.Join(s.dataDir, "id_ed25519")
	raw, err := os.ReadFile(keyPath)
	switch {
	case err == nil:
		signer, parseErr := ssh.ParsePrivateKey(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("parse beszel hub key %s: %w", keyPath, parseErr)
		}
		s.signer = signer
		return signer, nil
	case !os.IsNotExist(err):
		return nil, fmt.Errorf("read beszel hub key %s: %w", keyPath, err)
	}

	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create beszel key directory: %w", err)
	}
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate beszel hub ed25519 key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(privateKey, "")
	if err != nil {
		return nil, fmt.Errorf("marshal beszel hub private key: %w", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, fmt.Errorf("write beszel hub key: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("create beszel hub ssh signer: %w", err)
	}
	_ = os.WriteFile(filepath.Join(s.dataDir, "id_ed25519.pub"), ssh.MarshalAuthorizedKey(signer.PublicKey()), 0o644)
	s.signer = signer
	return signer, nil
}

// PublicKey returns the authorized_keys form of the challenge public key.
func (s *beszelHubSigner) PublicKey() (string, error) {
	signer, err := s.Signer()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

var beszelSemverRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// connectBeszelAgent completes the Beszel v0.21.2 outbound agent handshake on
// /api/beszel/agent-connect, validates the token and fingerprint, then polls
// samples through the project-scoped host path.
func (h *handlers) connectBeszelAgent(c *gin.Context) {
	token := strings.TrimSpace(c.GetHeader("X-Token"))
	agentVersion := strings.TrimSpace(c.GetHeader("X-Beszel"))
	if token == "" || agentVersion == "" || len(token) > 64 {
		c.Writer.WriteHeader(http.StatusBadRequest)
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
	ctx := store.WithWorkspace(store.WithProject(reqCtx, host.ProjectID), project.WorkspaceID)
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
		CheckOrigin:      func(*http.Request) bool { return true },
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

	signature, err := signer.Sign(rand.Reader, []byte(token))
	if err != nil {
		h.log.Warn("beszel fingerprint sign failed", "error", err)
		return
	}
	requestID := uint32(1)
	challenge, err := agentproto.EncodeBeszelHubRequest(agentproto.BeszelActionCheckFingerprint, agentproto.BeszelFingerprintRequest{
		Signature:   signature.Blob,
		NeedSysInfo: false,
	}, &requestID)
	if err != nil {
		h.log.Warn("beszel fingerprint request encode failed", "error", err)
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, challenge); err != nil {
		h.log.Warn("beszel fingerprint request write failed", "error", err)
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		h.log.Warn("beszel fingerprint response read failed", "error", err)
		return
	}
	answer, err := agentproto.DecodeBeszelAgentResponse(raw)
	if err != nil {
		h.log.Warn("beszel fingerprint response decode failed", "error", err)
		return
	}
	if answer.Error != "" {
		h.log.Warn("beszel agent returned error", "error", answer.Error)
		return
	}
	if answer.Fingerprint == nil || answer.Fingerprint.Fingerprint == "" {
		h.log.Warn("beszel agent sent no fingerprint")
		return
	}

	stored, err := st.HostBeszelFingerprint(ctx, host.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("beszel fingerprint lookup failed", "error", err)
		return
	}
	if stored == "" {
		if err := st.SetHostBeszelFingerprint(ctx, host.ID, answer.Fingerprint.Fingerprint); err != nil {
			h.log.Warn("beszel fingerprint store failed", "error", err)
			return
		}
	} else if stored != answer.Fingerprint.Fingerprint {
		h.log.Warn("beszel fingerprint mismatch", "host", host.ID)
		return
	}

	if answer.Fingerprint.Hostname != "" || answer.Fingerprint.Name != "" {
		facts := store.HostFacts{
			Hostname:     answer.Fingerprint.Hostname,
			AgentVersion: agentVersion,
		}
		if err := st.StoreHostMetrics(ctx, host.ID, facts, nil); err != nil {
			h.log.Warn("beszel host facts store failed", "host", host.ID, "error", err)
		}
	}
	h.log.Info("beszel agent connected", "host", host.Name, "id", host.ID, "version", agentVersion)

	interval := beszelPollInterval
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var nextRequestID uint32 = 2
	writable := func() bool {
		valid, err := st.BeszelHostTokenValid(ctx, host.ID, token)
		if err != nil || !valid {
			return false
		}
		enabled, err := hostModuleEnabled(ctx, st)
		return err == nil && enabled
	}
	poll := func() bool {
		if !writable() {
			return false
		}
		id := nextRequestID
		nextRequestID++
		request, err := agentproto.EncodeBeszelHubRequest(agentproto.BeszelActionGetData, agentproto.BeszelDataRequestOptions{
			CacheTimeMs:    60000,
			IncludeDetails: true,
		}, &id)
		if err != nil {
			h.log.Warn("beszel getdata request encode failed", "error", err)
			return false
		}
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := conn.WriteMessage(websocket.BinaryMessage, request); err != nil {
			h.log.Warn("beszel getdata request write failed", "error", err)
			return false
		}
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			h.log.Warn("beszel getdata response read failed", "error", err)
			return false
		}
		response, err := agentproto.DecodeBeszelAgentResponse(raw)
		if err != nil {
			h.log.Warn("beszel getdata response decode failed", "error", err)
			return false
		}
		if response.Error != "" {
			h.log.Warn("beszel agent getdata error", "error", response.Error)
			return true
		}
		if response.SystemData == nil && len(response.Data) > 0 {
			var combined agentproto.BeszelCombinedData
			if err := cbor.Unmarshal(response.Data, &combined); err == nil {
				response.SystemData = &combined
			}
		}
		if response.SystemData == nil {
			h.log.Warn("beszel agent sent no system data")
			return true
		}

		sample := agentproto.BeszelCombinedDataToHostSample(response.SystemData, time.Now())
		encoded, err := json.Marshal(sample)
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
		if err := st.StoreHostMetrics(ctx, host.ID, facts, encoded); err != nil {
			h.log.Warn("beszel metrics store failed", "host", host.ID, "error", err)
		}
		storeHostContainers(ctx, st, h.entities, host, &sample)
		if len(sample.Containers) > 0 {
			h.maybeEnsureContainersBoard(ctx, st, host.ProjectID)
		}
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

	if !poll() {
		return
	}
	for range ticker.C {
		if !poll() {
			return
		}
	}
}
