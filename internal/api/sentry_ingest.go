package api

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/entity"
	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/gzipx"
	"github.com/Dvorinka/crowsnest/internal/ingest/sentry"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

var (
	sentrySpoolMu       sync.Mutex
	sentrySpools        = map[string]*apperrors.SentrySpool{}
	sentrySpoolMaxBytes = int64(256 << 20)
)

func openSentrySpoolDir(dataDir string) (*apperrors.SentrySpool, error) {
	dir := filepath.Join(dataDir, "error-spool")
	if dataDir == "" {
		dir = filepath.Join(os.TempDir(), "crowsnest-error-spool")
	}
	sentrySpoolMu.Lock()
	defer sentrySpoolMu.Unlock()
	if sp, ok := sentrySpools[dir]; ok {
		return sp, nil
	}
	sp, err := apperrors.OpenSentrySpool(dir, sentrySpoolMaxBytes, apperrors.ScrubConfig{})
	if err != nil {
		return nil, err
	}
	sentrySpools[dir] = sp
	return sp, nil
}

func (h *handlers) errorSpool() (*apperrors.SentrySpool, error) {
	return openSentrySpoolDir(h.dataDir)
}

// RunSentryDrainer drains the local error spool into Postgres (and ClickHouse
// telemetry when configured) until ctx ends. Drain failures leave records
// spooled for the next tick.
func RunSentryDrainer(ctx context.Context, dataDir string, blobs blobstore.Store, st *store.Store, ents *entity.Service, ms *metrics.Store, tel telemetry.TelemetryStore, telWriter *telemetry.SpoolWriter, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	drainer := &apperrors.Drainer{Store: st, Entities: ents, Metrics: ms, Telemetry: tel, TelemetryWriter: telWriter, DataDir: dataDir, Blobs: blobs, Log: log}
	sp, err := openSentrySpoolDir(dataDir)
	if err != nil {
		log.Error("open sentry error spool", "error", err)
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	flush := func() {
		if _, err := drainer.DrainAll(ctx, sp); err != nil {
			log.Warn("sentry drain failed", "error", err)
		}
	}
	flush()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = drainer.DrainAll(flushCtx, sp)
			cancel()
			return
		case <-ticker.C:
			flush()
		}
	}
}

func resetSentrySpoolsForTest() {
	sentrySpoolMu.Lock()
	defer sentrySpoolMu.Unlock()
	sentrySpools = map[string]*apperrors.SentrySpool{}
}

func sentryCORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, X-Sentry-Auth, sentry-trace, baggage, traceparent, tracestate")
		c.Header("Access-Control-Max-Age", "86400")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func registerSentry(r *gin.Engine, h *handlers) {
	group := r.Group("/api/:id", sentryCORS())
	for _, path := range []string{"/envelope/", "/envelope"} {
		group.POST(path, h.sentryEnvelope)
		group.OPTIONS(path, func(c *gin.Context) { c.AbortWithStatus(http.StatusNoContent) })
	}
	for _, path := range []string{"/store/", "/store"} {
		group.POST(path, h.sentryStore)
		group.OPTIONS(path, func(c *gin.Context) { c.AbortWithStatus(http.StatusNoContent) })
	}
	for _, path := range []string{"/security/", "/security"} {
		group.POST(path, h.sentrySecurity)
		group.OPTIONS(path, func(c *gin.Context) { c.AbortWithStatus(http.StatusNoContent) })
	}
}

var (
	errSentryTooLarge  = errors.New("sentry payload too large")
	errSentryEncoding  = errors.New("unsupported content encoding")
	errSentryMalformed = errors.New("malformed sentry payload")
)

func readSentryBody(c *gin.Context) ([]byte, error) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, sentry.MaxCompressedBody)
	raw, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, errSentryTooLarge
		}
		return nil, err
	}
	encoding := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Encoding")))
	switch encoding {
	case "", "identity":
		if len(raw) > sentry.MaxDecompressedBody {
			return nil, errSentryTooLarge
		}
		return raw, nil
	case "gzip", "x-gzip":
		zr, err := gzipx.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, errSentryMalformed
		}
		defer func() { _ = zr.Close() }()
		return readLimitedSentry(zr)
	case "deflate":
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, errSentryMalformed
		}
		defer zr.Close()
		return readLimitedSentry(zr)
	default:
		return nil, errSentryEncoding
	}
}

func readLimitedSentry(r io.Reader) ([]byte, error) {
	out, err := io.ReadAll(io.LimitReader(r, sentry.MaxDecompressedBody+1))
	if err != nil {
		return nil, err
	}
	if len(out) > sentry.MaxDecompressedBody {
		return nil, errSentryTooLarge
	}
	return out, nil
}

func failSentryBody(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errSentryTooLarge):
		fail(c, http.StatusRequestEntityTooLarge, "too_large", "The Sentry payload exceeds the receiver limit.")
	case errors.Is(err, errSentryEncoding):
		fail(c, http.StatusBadRequest, "unsupported_encoding", "Use identity, gzip or deflate content encoding.")
	default:
		fail(c, http.StatusBadRequest, "invalid_payload", "The Sentry payload is malformed.")
	}
}

// resolveSentryKey authenticates X-Sentry-Auth, sentry_key or the envelope DSN
// against the numeric DSN project id in the route. A key bound to another
// project can never write here.
func (h *handlers) resolveSentryKey(c *gin.Context, envelopeDSN string) (store.ErrorKey, bool) {
	routeID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || routeID <= 0 {
		fail(c, http.StatusNotFound, "not_found", "Unknown Sentry project.")
		return store.ErrorKey{}, false
	}
	key := sentry.KeyFromSentryAuth(c.GetHeader("X-Sentry-Auth"))
	if key == "" {
		key = strings.TrimSpace(c.Query("sentry_key"))
	}
	if envelopeDSN != "" {
		dsnKey, dsnID, err := sentry.ParseDSN(envelopeDSN)
		if err != nil || dsnID != strconv.FormatInt(routeID, 10) {
			fail(c, http.StatusUnauthorized, "unauthorized", "The envelope DSN does not match this project key.")
			return store.ErrorKey{}, false
		}
		if key == "" {
			key = dsnKey
		} else if dsnKey != key {
			fail(c, http.StatusUnauthorized, "unauthorized", "The envelope DSN key does not match the request key.")
			return store.ErrorKey{}, false
		}
	}
	if key == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send a Sentry DSN public key.")
		return store.ErrorKey{}, false
	}
	resolved, err := h.store.LookupErrorKey(c.Request.Context(), routeID, key)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusUnauthorized, "unauthorized", "Invalid Sentry DSN key.")
		return store.ErrorKey{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not verify the Sentry DSN key.")
		return store.ErrorKey{}, false
	}
	return resolved, true
}

// sentryScope prepares the resolved tenant context and records whether the
// issues module accepts errors. A disabled module returns accepted=false with
// HTTP 202 so the SDK stops retrying while the drop is counted.
func (h *handlers) sentryScope(c *gin.Context, key store.ErrorKey, items int) (scopedCtx context.Context, scopedStore *store.Store, ok bool) {
	scopedCtx = store.WithProject(store.WithWorkspace(c.Request.Context(), key.WorkspaceID), key.ProjectID)
	scopedStore = h.store.ForProject(key.ProjectID).ForWorkspace(key.WorkspaceID)
	enabled, err := h.moduleEnabled(scopedCtx, "issues")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the issues module.")
		return scopedCtx, scopedStore, false
	}
	if !enabled {
		_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", 0, int64(items), "module_disabled")
		c.JSON(http.StatusAccepted, gin.H{"id": sentry.NewEventID()})
		return scopedCtx, scopedStore, false
	}
	return scopedCtx, scopedStore, true
}

func (h *handlers) sentryRateLimit(c *gin.Context, key store.ErrorKey, scopedCtx context.Context, scopedStore *store.Store, items int) bool {
	if ok, retry := h.ingest.allow("sentry:"+key.ID, items, key.RateLimitPerMin, time.Now()); !ok {
		_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", 0, int64(items), "rate_limited")
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "This DSN exceeded its error rate limit. Retry after the Retry-After seconds.")
		return false
	}
	return true
}

func (h *handlers) sentryEnvelope(c *gin.Context) {
	raw, err := readSentryBody(c)
	if err != nil {
		failSentryBody(c, err)
		return
	}
	env, err := sentry.ParseEnvelope(raw)
	if err != nil || len(env.Items) == 0 {
		fail(c, http.StatusBadRequest, "invalid_envelope", "The Sentry envelope is malformed.")
		return
	}
	key, ok := h.resolveSentryKey(c, env.Header.DSN)
	if !ok {
		return
	}
	scopedCtx, scopedStore, ok := h.sentryScope(c, key, len(env.Items))
	if !ok {
		return
	}
	if !h.sentryRateLimit(c, key, scopedCtx, scopedStore, len(env.Items)) {
		return
	}
	sp, err := h.errorSpool()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not open the error spool.")
		return
	}
	eventID := sentry.EnvelopeEventID(env)
	now := time.Now().UTC()
	accepted, dropped := 0, 0
	dropReason := ""
	for _, item := range env.Items {
		kind := strings.ToLower(strings.TrimSpace(item.Header.Type))
		if sentry.ClassifyItem(kind) != sentry.ItemAccepted {
			dropped++
			dropReason = "unsupported_item:" + kind
			continue
		}
		payload := item.Payload
		if kind == "attachment" {
			if len(payload) > store.MaxErrorAttachmentBytes {
				_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", int64(accepted), int64(dropped+len(env.Items)-accepted-dropped), "attachment_too_large")
				fail(c, http.StatusRequestEntityTooLarge, "too_large", "Sentry attachments are limited to 10 MiB.")
				return
			}
			binary, err := json.Marshal(map[string]any{
				"filename": item.Header.Filename, "contentType": item.Header.ContentType,
				"attachmentType": item.Header.AttachmentType, "size": len(payload),
				"base64": base64.StdEncoding.EncodeToString(payload),
			})
			if err != nil {
				fail(c, http.StatusBadRequest, "invalid_envelope", "The attachment item is malformed.")
				return
			}
			payload = binary
		} else if !json.Valid(payload) {
			fail(c, http.StatusBadRequest, "invalid_envelope", "A Sentry envelope item is not valid JSON.")
			return
		}
		rec := apperrors.SentryRecord{
			ProjectID: key.ProjectID, WorkspaceID: key.WorkspaceID, KeyID: key.ID,
			Source: "sentry", Kind: kind, EventID: eventID, ReceivedAt: now, Payload: payload,
		}
		if err := sp.Append(rec); err != nil {
			if errors.Is(err, spool.ErrFull) {
				_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", int64(accepted), int64(dropped+len(env.Items)-accepted-dropped), "spool_full")
				c.Header("Retry-After", "5")
				fail(c, http.StatusTooManyRequests, "spool_full", "The error spool is full. Retry after the Retry-After seconds.")
				return
			}
			h.log.Error("sentry spool append failed", "error", err)
			_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", 0, int64(len(env.Items)), "spool_error")
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not persist the error event. Retry shortly.")
			return
		}
		accepted++
	}
	_ = scopedStore.TouchErrorKey(scopedCtx, key.ID)
	_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", int64(accepted), int64(dropped), dropReason)
	c.JSON(http.StatusOK, gin.H{"id": eventID})
}

func (h *handlers) sentryStore(c *gin.Context) {
	raw, err := readSentryBody(c)
	if err != nil {
		failSentryBody(c, err)
		return
	}
	if !json.Valid(raw) {
		fail(c, http.StatusBadRequest, "invalid_event", "The event body is not valid JSON.")
		return
	}
	var event map[string]any
	if err := json.Unmarshal(raw, &event); err != nil {
		fail(c, http.StatusBadRequest, "invalid_event", "The event body must be a JSON object.")
		return
	}
	key, ok := h.resolveSentryKey(c, "")
	if !ok {
		return
	}
	scopedCtx, scopedStore, ok := h.sentryScope(c, key, 1)
	if !ok {
		return
	}
	if !h.sentryRateLimit(c, key, scopedCtx, scopedStore, 1) {
		return
	}
	eventID := sentry.NormalizeEventID(stringFieldFromMap(event, "event_id"))
	if eventID == "" {
		eventID = sentry.NewEventID()
	}
	sp, err := h.errorSpool()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not open the error spool.")
		return
	}
	rec := apperrors.SentryRecord{ProjectID: key.ProjectID, WorkspaceID: key.WorkspaceID, KeyID: key.ID, Source: "sentry", Kind: "event", EventID: eventID, ReceivedAt: time.Now().UTC(), Payload: raw}
	if err := sp.Append(rec); err != nil {
		if errors.Is(err, spool.ErrFull) {
			_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", 0, 1, "spool_full")
			c.Header("Retry-After", "5")
			fail(c, http.StatusTooManyRequests, "spool_full", "The error spool is full. Retry after the Retry-After seconds.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not persist the error event. Retry shortly.")
		return
	}
	_ = scopedStore.TouchErrorKey(scopedCtx, key.ID)
	_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", 1, 0, "")
	c.JSON(http.StatusOK, gin.H{"id": eventID})
}

func stringFieldFromMap(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func (h *handlers) sentrySecurity(c *gin.Context) {
	raw, err := readSentryBody(c)
	if err != nil {
		failSentryBody(c, err)
		return
	}
	reports, err := parseCSPReports(raw)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_report", "The security report body is malformed.")
		return
	}
	key, ok := h.resolveSentryKey(c, "")
	if !ok {
		return
	}
	scopedCtx, scopedStore, ok := h.sentryScope(c, key, len(reports))
	if !ok {
		return
	}
	if !h.sentryRateLimit(c, key, scopedCtx, scopedStore, len(reports)) {
		return
	}
	sp, err := h.errorSpool()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not open the error spool.")
		return
	}
	now := time.Now().UTC()
	firstID := ""
	for _, report := range reports {
		eventID := sentry.NewEventID()
		if firstID == "" {
			firstID = eventID
		}
		event := cspEvent(eventID, report, now)
		payload, err := json.Marshal(event)
		if err != nil {
			continue
		}
		rec := apperrors.SentryRecord{ProjectID: key.ProjectID, WorkspaceID: key.WorkspaceID, KeyID: key.ID, Source: "sentry", Kind: "event", EventID: eventID, ReceivedAt: now, Payload: payload}
		if err := sp.Append(rec); err != nil {
			if errors.Is(err, spool.ErrFull) {
				c.Header("Retry-After", "5")
				fail(c, http.StatusTooManyRequests, "spool_full", "The error spool is full. Retry after the Retry-After seconds.")
				return
			}
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not persist the report. Retry shortly.")
			return
		}
	}
	_ = scopedStore.TouchErrorKey(scopedCtx, key.ID)
	_ = scopedStore.RecordIngestSourceStats(scopedCtx, "sentry", int64(len(reports)), 0, "")
	c.JSON(http.StatusOK, gin.H{"id": firstID})
}

func parseCSPReports(raw []byte) ([]map[string]any, error) {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	var reports []map[string]any
	var add func(any)
	add = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if inner, ok := x["csp-report"]; ok {
				add(inner)
				return
			}
			reports = append(reports, x)
		case []any:
			for _, item := range x {
				add(item)
			}
		}
	}
	add(payload)
	if len(reports) == 0 {
		return nil, errors.New("no csp-report in payload")
	}
	return reports, nil
}

func cspEvent(eventID string, report map[string]any, at time.Time) map[string]any {
	blocked := stringFieldFromMap(report, "blocked-uri")
	document := stringFieldFromMap(report, "document-uri")
	directive := stringFieldFromMap(report, "effective-directive")
	if directive == "" {
		directive = stringFieldFromMap(report, "violated-directive")
	}
	msg := "CSP violation"
	if blocked != "" {
		msg += ": " + blocked
	}
	if directive != "" {
		msg += " (" + directive + ")"
	}
	return map[string]any{
		"event_id": eventID, "timestamp": at.Format(time.RFC3339), "level": "warning", "platform": "other",
		"message": msg, "culprit": document,
		"tags":    map[string]any{"report": "csp", "directive": directive, "blocked-uri": blocked},
		"request": map[string]any{"url": document}, "extra": map[string]any{"csp": report},
		"logger": "csp",
	}
}

// ensure fmt is used (keep imports clean for future error logs).
var _ = fmt.Sprintf
