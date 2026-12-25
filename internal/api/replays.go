package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/blobstore"
	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func init() {
	// Replays are accepted by keys created for the replay protocol as well as
	// ordinary events keys; keep the existing key API validation aware of it.
	validIngestProtocols["replays"] = true
}

const (
	replayMaxChunkBytes = 20 << 20
	replayMaxPathIDLen  = 128
)

var (
	errReplayChunkTooLarge = errors.New("replay chunk exceeds the 20 MB limit")
	errReplayInvalidID     = errors.New("invalid replay path id")
)

type replayPayload struct {
	Events []json.RawMessage
	Meta   map[string]any
	Top    map[string]any
	Key    string
}

// parseReplayPayload accepts the shapes replay SDKs post: an array of rrweb
// events, {events:[...], metadata:{...}}, or {batch:[...]}.
func parseReplayPayload(raw []byte) (replayPayload, error) {
	var out replayPayload
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return out, events.ErrEmpty
	}
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &out.Events); err != nil {
			return out, events.ErrFormat
		}
	} else {
		var root map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &root); err != nil {
			return out, events.ErrFormat
		}
		out.Top = map[string]any{}
		for k, v := range root {
			if k == "events" || k == "batch" || k == "metadata" {
				continue
			}
			var val any
			if json.Unmarshal(v, &val) == nil {
				out.Top[k] = val
			}
		}
		if mraw, ok := root["metadata"]; ok && len(bytes.TrimSpace(mraw)) > 0 {
			_ = json.Unmarshal(mraw, &out.Meta)
		}
		for _, k := range []string{"api_key", "token", "key", "writeKey"} {
			if s := replayAnyString(out.Top[k]); s != "" {
				out.Key = s
				break
			}
			if s := replayAnyString(out.Meta[k]); s != "" {
				out.Key = s
				break
			}
		}
		for _, listKey := range []string{"events", "batch"} {
			lraw, ok := root[listKey]
			if !ok {
				continue
			}
			if err := json.Unmarshal(lraw, &out.Events); err != nil {
				var nested struct {
					Events []json.RawMessage `json:"events"`
				}
				if err2 := json.Unmarshal(lraw, &nested); err2 == nil && len(nested.Events) > 0 {
					out.Events = nested.Events
				} else {
					return out, events.ErrFormat
				}
			}
			if len(out.Events) > 0 {
				break
			}
		}
		if len(out.Events) == 0 {
			_, hasType := root["type"]
			_, hasTimestamp := root["timestamp"]
			if hasType || hasTimestamp {
				out.Events = []json.RawMessage{append([]byte(nil), trimmed...)}
			}
		}
	}
	filtered := make([]json.RawMessage, 0, len(out.Events))
	for _, item := range out.Events {
		item = bytes.TrimSpace(item)
		if len(item) == 0 || bytes.Equal(item, []byte("null")) {
			continue
		}
		filtered = append(filtered, item)
	}
	out.Events = filtered
	if len(out.Events) == 0 {
		return out, events.ErrEmpty
	}
	return out, nil
}

func replayAnyString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}

func replayLookup(meta, top map[string]any, q url.Values, keys ...string) string {
	for _, k := range keys {
		if s := replayAnyString(meta[k]); s != "" {
			return s
		}
	}
	for _, k := range keys {
		if s := replayAnyString(top[k]); s != "" {
			return s
		}
	}
	for _, k := range keys {
		if s := strings.TrimSpace(q.Get(k)); s != "" {
			return s
		}
	}
	return ""
}

// safeReplayPathID keeps only [A-Za-z0-9_.-] up to 128 characters and rejects
// empty, ".", and ".." results so IDs can never escape their parent directory.
func safeReplayPathID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		if b.Len() >= replayMaxPathIDLen {
			break
		}
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" || out == "." || out == ".." {
		return ""
	}
	return out
}

func replayRoot(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return filepath.Join(os.TempDir(), "crowsnest-replays")
	}
	return filepath.Join(dataDir, "replays")
}

func replaySessionDir(dataDir, projectID, sessionID string) (string, error) {
	proj := safeReplayPathID(projectID)
	sess := safeReplayPathID(sessionID)
	if proj == "" || sess == "" {
		return "", errReplayInvalidID
	}
	base := filepath.Join(replayRoot(dataDir), proj)
	dir := filepath.Join(base, sess)
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", errReplayInvalidID
	}
	return dir, nil
}

func replayChunkPath(dataDir, projectID, sessionID, chunkID string) (string, error) {
	dir, err := replaySessionDir(dataDir, projectID, sessionID)
	if err != nil {
		return "", err
	}
	chunk := safeReplayPathID(chunkID)
	if chunk == "" {
		return "", errReplayInvalidID
	}
	name := chunk + ".json.gz"
	if filepath.Base(name) != name || strings.ContainsAny(chunk, `/\`) {
		return "", errReplayInvalidID
	}
	return filepath.Join(dir, name), nil
}

func replayBlobPrefix(projectID, sessionID string) (string, error) {
	proj := safeReplayPathID(projectID)
	sess := safeReplayPathID(sessionID)
	if proj == "" || sess == "" {
		return "", errReplayInvalidID
	}
	return "replays/" + proj + "/" + sess + "/", nil
}

func replayBlobKey(projectID, sessionID, chunkID string) (string, error) {
	prefix, err := replayBlobPrefix(projectID, sessionID)
	if err != nil {
		return "", err
	}
	chunk := safeReplayPathID(chunkID)
	if chunk == "" {
		return "", errReplayInvalidID
	}
	return prefix + chunk + ".json.gz", nil
}

func encodeReplayChunk(rawEvents []json.RawMessage) ([]byte, error) {
	encoded, err := json.Marshal(rawEvents)
	if err != nil {
		return nil, err
	}
	if len(encoded) > replayMaxChunkBytes {
		return nil, errReplayChunkTooLarge
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(encoded); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > replayMaxChunkBytes {
		return nil, errReplayChunkTooLarge
	}
	return buf.Bytes(), nil
}

func decodeReplayChunk(data []byte) ([]json.RawMessage, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	raw, rerr := io.ReadAll(io.LimitReader(zr, replayMaxChunkBytes+1))
	cerr := zr.Close()
	if rerr != nil {
		return nil, rerr
	}
	if cerr != nil {
		return nil, cerr
	}
	if len(raw) > replayMaxChunkBytes {
		return nil, errReplayChunkTooLarge
	}
	var eventsList []json.RawMessage
	if err := json.Unmarshal(raw, &eventsList); err != nil {
		var wrapped struct {
			Events []json.RawMessage `json:"events"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 != nil {
			return nil, err
		}
		eventsList = wrapped.Events
	}
	return eventsList, nil
}

func writeReplayChunkStore(ctx context.Context, blobs blobstore.Store, projectID, sessionID, chunkID string, rawEvents []json.RawMessage) (string, error) {
	key, err := replayBlobKey(projectID, sessionID, chunkID)
	if err != nil {
		return "", err
	}
	data, err := encodeReplayChunk(rawEvents)
	if err != nil {
		return "", err
	}
	if err := blobs.Put(ctx, key, data); err != nil {
		return "", err
	}
	return key, nil
}

func writeReplayChunk(dataDir, projectID, sessionID, chunkID string, rawEvents []json.RawMessage) (string, error) {
	path, err := replayChunkPath(dataDir, projectID, sessionID, chunkID)
	if err != nil {
		return "", err
	}
	if _, err := writeReplayChunkStore(context.Background(), blobstore.Local(dataDir), projectID, sessionID, chunkID, rawEvents); err != nil {
		return "", err
	}
	return path, nil
}

func countReplayChunksStore(ctx context.Context, blobs blobstore.Store, projectID, sessionID string) int {
	prefix, err := replayBlobPrefix(projectID, sessionID)
	if err != nil {
		return 0
	}
	keys, err := blobs.List(ctx, prefix)
	if err != nil {
		return 0
	}
	n := 0
	for _, key := range keys {
		base := key
		if idx := strings.LastIndex(key, "/"); idx >= 0 {
			base = key[idx+1:]
		}
		if strings.HasSuffix(base, ".json.gz") && !strings.HasPrefix(base, ".") {
			n++
		}
	}
	return n
}

func countReplayChunks(dataDir, projectID, sessionID string) int {
	return countReplayChunksStore(context.Background(), blobstore.Local(dataDir), projectID, sessionID)
}

func readReplayChunkEventsStore(ctx context.Context, blobs blobstore.Store, projectID, sessionID string) ([]json.RawMessage, error) {
	prefix, err := replayBlobPrefix(projectID, sessionID)
	if err != nil {
		if errors.Is(err, errReplayInvalidID) {
			return nil, nil
		}
		return nil, err
	}
	keys, err := blobs.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		base := key
		if idx := strings.LastIndex(key, "/"); idx >= 0 {
			base = key[idx+1:]
		}
		if strings.HasSuffix(base, ".json.gz") && !strings.HasPrefix(base, ".") {
			names = append(names, key)
		}
	}
	sort.Strings(names)
	var out []json.RawMessage
	for _, key := range names {
		data, err := blobs.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		eventsList, err := decodeReplayChunk(data)
		if err != nil {
			return nil, err
		}
		out = append(out, eventsList...)
	}
	return out, nil
}

func readReplayChunkEvents(dataDir, projectID, sessionID string) ([]json.RawMessage, error) {
	return readReplayChunkEventsStore(context.Background(), blobstore.Local(dataDir), projectID, sessionID)
}

func removeReplaySessionBlobsStore(ctx context.Context, blobs blobstore.Store, projectID, sessionID string) error {
	prefix, err := replayBlobPrefix(projectID, sessionID)
	if err != nil {
		if errors.Is(err, errReplayInvalidID) {
			return nil
		}
		return err
	}
	if err := blobs.DeletePrefix(ctx, prefix); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
		return err
	}
	return nil
}

func removeReplaySessionBlobs(dataDir, projectID, sessionID string) error {
	return removeReplaySessionBlobsStore(context.Background(), blobstore.Local(dataDir), projectID, sessionID)
}

func (h *handlers) blobStore() blobstore.Store {
	if h.blobs != nil {
		return h.blobs
	}
	return blobstore.Local(h.dataDir)
}

func (h *handlers) writeReplayChunk(ctx context.Context, projectID, sessionID, chunkID string, rawEvents []json.RawMessage) (string, error) {
	return writeReplayChunkStore(ctx, h.blobStore(), projectID, sessionID, chunkID, rawEvents)
}

func (h *handlers) countReplayChunks(ctx context.Context, projectID, sessionID string) int {
	return countReplayChunksStore(ctx, h.blobStore(), projectID, sessionID)
}

func (h *handlers) readReplayChunkEvents(ctx context.Context, projectID, sessionID string) ([]json.RawMessage, error) {
	return readReplayChunkEventsStore(ctx, h.blobStore(), projectID, sessionID)
}

func (h *handlers) removeReplaySessionBlobs(ctx context.Context, projectID, sessionID string) error {
	return removeReplaySessionBlobsStore(ctx, h.blobStore(), projectID, sessionID)
}

type replayClick struct {
	index int
	at    int64
}

type replayAnalysis struct {
	StartedAt        time.Time
	EndedAt          time.Time
	DurationMs       int64
	PageCount        int
	ClickCount       int
	ErrorCount       int
	RageClickCount   int
	ErrorMarkers     []int
	RageClickMarkers []int
}

func replayTimestamp(v any) int64 {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int64:
		return normalizeReplayMS(x)
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return 0
		}
		n = f
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			n = f
		} else if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UnixMilli()
		} else {
			return 0
		}
	default:
		return 0
	}
	if n <= 0 || n != n {
		return 0
	}
	return normalizeReplayMS(int64(n))
}

func normalizeReplayMS(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	// rrweb uses epoch milliseconds; tolerate second-granularity senders.
	if ms >= 100_000_000 && ms < 100_000_000_000 {
		return ms * 1000
	}
	if ms < 100_000_000 {
		return 0
	}
	return ms
}

func replayNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func replayContainsException(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(strings.ToLower(x), "exception")
	case map[string]any:
		for k, val := range x {
			if strings.Contains(strings.ToLower(k), "exception") {
				return true
			}
			if replayContainsException(val) {
				return true
			}
		}
	case []any:
		for _, item := range x {
			if replayContainsException(item) {
				return true
			}
		}
	}
	return false
}

func replayErrorEvent(kind int, data map[string]any) bool {
	if kind == 5 {
		if tag, ok := data["tag"].(string); ok {
			lower := strings.ToLower(strings.TrimSpace(tag))
			if lower == "$exception" || strings.Contains(lower, "$exception") || strings.Contains(lower, "exception") {
				return true
			}
		}
		if replayContainsException(data["payload"]) {
			return true
		}
		return false
	}
	if kind == 6 {
		if _, ok := data["exception"]; ok {
			return true
		}
		return replayContainsException(data)
	}
	return false
}

func analyzeReplayEvents(rawEvents []json.RawMessage, fallback time.Time) replayAnalysis {
	out := replayAnalysis{ErrorMarkers: []int{}, RageClickMarkers: []int{}}
	if fallback.IsZero() {
		fallback = time.Now().UTC()
	}
	var minTS, maxTS int64
	metaHref, metaAny := 0, 0
	clicks := make([]replayClick, 0)
	for idx, raw := range rawEvents {
		var event map[string]any
		if err := json.Unmarshal(raw, &event); err != nil || event == nil {
			continue
		}
		ts := replayTimestamp(event["timestamp"])
		if ts == 0 {
			ts = replayTimestamp(event["time"])
		}
		if ts > 0 {
			if minTS == 0 || ts < minTS {
				minTS = ts
			}
			if ts > maxTS {
				maxTS = ts
			}
		}
		data, _ := event["data"].(map[string]any)
		kind := 0
		if n, ok := replayNumber(event["type"]); ok {
			kind = int(n)
		}
		switch kind {
		case 4:
			href, _ := data["href"].(string)
			if strings.TrimSpace(href) != "" {
				metaHref++
			} else {
				metaAny++
			}
		case 3:
			if src, ok := replayNumber(data["source"]); ok && int(src) == 2 {
				if mt, ok := replayNumber(data["type"]); ok && int(mt) == 2 {
					out.ClickCount++
					if ts > 0 {
						clicks = append(clicks, replayClick{index: idx, at: ts})
					}
				}
			}
		}
		if replayErrorEvent(kind, data) {
			out.ErrorCount++
			out.ErrorMarkers = append(out.ErrorMarkers, idx)
		}
		for _, container := range []map[string]any{event, data} {
			if container == nil {
				continue
			}
			list, ok := container["clicks"].([]any)
			if !ok {
				continue
			}
			out.ClickCount += len(list)
			for _, item := range list {
				var cts int64
				switch x := item.(type) {
				case map[string]any:
					cts = replayTimestamp(x["timestamp"])
					if cts == 0 {
						cts = replayTimestamp(x["ts"])
					}
					if cts == 0 {
						cts = replayTimestamp(x["time"])
					}
				default:
					cts = replayTimestamp(item)
				}
				if cts > 0 {
					clicks = append(clicks, replayClick{index: idx, at: cts})
				}
			}
		}
	}
	if minTS > 0 {
		out.StartedAt = time.UnixMilli(minTS).UTC()
		out.EndedAt = time.UnixMilli(maxTS).UTC()
	} else {
		out.StartedAt = fallback.UTC()
		out.EndedAt = out.StartedAt
	}
	if out.EndedAt.Before(out.StartedAt) {
		out.EndedAt = out.StartedAt
	}
	out.DurationMs = out.EndedAt.Sub(out.StartedAt).Milliseconds()
	if metaHref > 0 {
		out.PageCount = metaHref
	} else {
		out.PageCount = metaAny
	}
	// Rage click: clusters of at least 3 clicks where consecutive clicks are
	// within one second. Markers point at the first event of each cluster.
	clusterStart := 0
	flush := func(end int) {
		if end-clusterStart >= 3 {
			out.RageClickCount++
			out.RageClickMarkers = append(out.RageClickMarkers, clicks[clusterStart].index)
		}
	}
	for i := 1; i < len(clicks); i++ {
		if clicks[i].at-clicks[i-1].at <= 1000 {
			continue
		}
		flush(i)
		clusterStart = i
	}
	if len(clicks) > 0 {
		flush(len(clicks))
	}
	return out
}

func distinctFromReplayEvents(rawEvents []json.RawMessage) string {
	for _, raw := range rawEvents {
		var event map[string]any
		if err := json.Unmarshal(raw, &event); err != nil {
			continue
		}
		for _, k := range []string{"distinct_id", "distinctId", "$distinct_id"} {
			if s := replayAnyString(event[k]); s != "" {
				return s
			}
		}
		if props, ok := event["properties"].(map[string]any); ok {
			for _, k := range []string{"distinct_id", "distinctId", "$distinct_id"} {
				if s := replayAnyString(props[k]); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func replayEventProperty(rawEvents []json.RawMessage, keys ...string) string {
	for _, raw := range rawEvents {
		var event map[string]any
		if err := json.Unmarshal(raw, &event); err != nil {
			continue
		}
		for _, k := range keys {
			if s := replayAnyString(event[k]); s != "" {
				return s
			}
		}
		if props, ok := event["properties"].(map[string]any); ok {
			for _, k := range keys {
				if s := replayAnyString(props[k]); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func replayHash(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (h *handlers) ingestReplay(c *gin.Context) {
	body := http.MaxBytesReader(c.Writer, c.Request.Body, events.MaxBody)
	raw, err := events.Decode(body, c.ContentType(), c.GetHeader("Content-Encoding"), c.Request.URL.Query())
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) || errors.Is(err, events.ErrTooLarge) {
			fail(c, http.StatusRequestEntityTooLarge, "too_large", events.ErrTooLarge.Error())
		} else {
			fail(c, http.StatusBadRequest, "invalid_body", err.Error())
		}
		return
	}
	payload, err := parseReplayPayload(raw)
	if err != nil {
		if errors.Is(err, events.ErrEmpty) {
			fail(c, http.StatusBadRequest, "invalid_events", "The replay payload has no events.")
		} else {
			fail(c, http.StatusBadRequest, "invalid_events", "Send replay events as a JSON array, {events:[...]}, or {batch:[...]}.")
		}
		return
	}
	q := c.Request.URL.Query()
	token := firstNonEmpty(tokenFromHeaders(c), q.Get("key"), q.Get("token"), q.Get("api_key"), payload.Key)
	if token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send an ingest key (cni_) or API key (cn_) with events:write.")
		return
	}
	resolved, ok := h.ingestKey(c, token, "replays")
	if !ok {
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), resolved.WorkspaceID), resolved.ProjectID)
	if enabled, found, merr := h.cachedModuleEnabled(ingestCtx, resolved.ProjectID, "sessions"); merr != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check module enablement.")
		return
	} else if !found || !enabled {
		h.recordIngestStats(ingestCtx, "replays", 0, int64(len(payload.Events)), "sessions module disabled")
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": "sessions module disabled"})
		return
	}
	now := time.Now().UTC()
	analysis := analyzeReplayEvents(payload.Events, now)
	if ok, retry := h.ingest.allow(resolved.ID, max(1, len(payload.Events)), resolved.RateLimitPerMin, now); !ok {
		h.recordIngestStats(ingestCtx, "replays", 0, int64(len(payload.Events)), "rate_limited")
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "This key exceeded its per-minute event rate limit. Retry after the Retry-After seconds.")
		return
	}

	distinctID := replayLookup(payload.Meta, payload.Top, q, "distinct_id", "distinctId", "$distinct_id")
	if distinctID == "" {
		distinctID = distinctFromReplayEvents(payload.Events)
	}
	sessionRaw := replayLookup(payload.Meta, payload.Top, q, "session_id", "sessionId", "sid", "$session_id")
	sessionID := safeReplayPathID(sessionRaw)
	if sessionRaw != "" && sessionID == "" {
		fail(c, http.StatusBadRequest, "invalid_session_id", "Use a session id of letters, digits, dot, dash and underscore up to 128 characters.")
		return
	}
	if sessionID == "" {
		base := distinctID
		if base == "" {
			base = "anon"
		}
		window := analysis.StartedAt.Unix() / 1800
		sessionID = "auto-" + replayHash([]byte(resolved.ProjectID), []byte{0}, []byte(base), []byte(strconv.FormatInt(window, 10)))[:16]
	}
	if distinctID == "" {
		distinctID = sessionID
	}
	personID := telemetry.PersonID(resolved.ProjectID, distinctID)

	browser := replayLookup(payload.Meta, payload.Top, q, "browser", "$browser")
	device := replayLookup(payload.Meta, payload.Top, q, "device", "$device")
	country := replayLookup(payload.Meta, payload.Top, q, "country", "$country", "$geoip_country_name")
	if browser == "" {
		browser = replayEventProperty(payload.Events, "browser", "$browser")
	}
	if device == "" {
		device = replayEventProperty(payload.Events, "device", "$device")
	}
	if country == "" {
		country = replayEventProperty(payload.Events, "country", "$country", "$geoip_country_name")
	}

	chunkRaw := replayLookup(payload.Meta, payload.Top, q, "chunk_id", "chunkId", "$chunk_id")
	chunkID := safeReplayPathID(chunkRaw)
	if chunkRaw != "" && chunkID == "" {
		fail(c, http.StatusBadRequest, "invalid_chunk_id", "Use a chunk id of letters, digits, dot, dash and underscore up to 128 characters.")
		return
	}
	if chunkID == "" {
		hash := sha256.New()
		hash.Write([]byte(sessionID))
		for _, ev := range payload.Events {
			hash.Write([]byte{0})
			hash.Write(ev)
		}
		chunkID = "c-" + hex.EncodeToString(hash.Sum(nil))[:16]
	}

	const unavailableReason = "ClickHouse telemetry plane not configured"
	dropped := func() {
		h.recordIngestStats(ingestCtx, "replays", 0, 1, unavailableReason)
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": unavailableReason})
	}
	tel := h.telemetry
	if tel == nil || !tel.Enabled() || !tel.Available(c.Request.Context()) {
		dropped()
		return
	}
	if _, err := h.writeReplayChunk(c.Request.Context(), resolved.ProjectID, sessionID, chunkID, payload.Events); err != nil {
		if errors.Is(err, errReplayChunkTooLarge) {
			h.recordIngestStats(ingestCtx, "replays", 0, int64(len(payload.Events)), "chunk_too_large")
			fail(c, http.StatusRequestEntityTooLarge, "too_large", errReplayChunkTooLarge.Error())
			return
		}
		h.log.Error("store replay chunk", "err", err, "project", resolved.ProjectID)
		h.recordIngestStats(ingestCtx, "replays", 0, int64(len(payload.Events)), "store_unavailable")
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the replay chunk. Retry shortly.")
		return
	}
	summary := telemetry.ReplaySessionSummary{
		ProjectID: resolved.ProjectID,
		SessionID: sessionID, DistinctID: distinctID, PersonID: personID,
		StartedAt: analysis.StartedAt, EndedAt: analysis.EndedAt, DurationMs: analysis.DurationMs,
		PageCount: analysis.PageCount, ClickCount: analysis.ClickCount,
		ErrorCount: analysis.ErrorCount, RageClickCount: analysis.RageClickCount,
		Browser: browser, Device: device, Country: country,
		ChunkCount: max(1, h.countReplayChunks(c.Request.Context(), resolved.ProjectID, sessionID)),
	}
	if err := tel.UpsertReplaySession(ingestCtx, summary); err != nil {
		if errors.Is(err, telemetry.ErrDisabled) || errors.Is(err, telemetry.ErrUnavailable) {
			dropped()
			return
		}
		h.log.Error("index replay session", "err", err, "project", resolved.ProjectID)
		h.recordIngestStats(ingestCtx, "replays", 0, int64(len(payload.Events)), "store_unavailable")
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not index the replay session. Retry with the same ids.")
		return
	}
	if resolved.IsIngestKey {
		h.touchIngestKey(ingestCtx, resolved.ID)
	}
	h.recordIngestStats(ingestCtx, "replays", 1, 0, "")
	c.JSON(http.StatusOK, gin.H{"status": 1, "accepted": 1, "dropped": 0, "sessionId": sessionID, "chunkId": chunkID})
}

func (h *handlers) listReplaySessions(c *gin.Context) {
	_, start, end, ok := parseAnalyticsRange(c, "24h")
	if !ok {
		return
	}
	errorsOnly := false
	if raw := strings.TrimSpace(c.Query("errorsOnly")); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "invalid_errors_only", "Use errorsOnly=true or errorsOnly=false.")
			return
		}
		errorsOnly = v
	}
	limit, ok := parseAnalyticsLimit(c, 50)
	if !ok {
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	sessions, err := tel.ListReplaySessions(c.Request.Context(), projectOf(c), start, end, errorsOnly, limit)
	if err != nil {
		h.analyticsError(c, err)
		return
	}
	if sessions == nil {
		sessions = []telemetry.ReplaySessionSummary{}
	}
	c.JSON(http.StatusOK, gin.H{"sessions": sessions})
}

func (h *handlers) getReplaySession(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" || utf8.RuneCountInString(id) > 200 || strings.ContainsRune(id, 0) {
		fail(c, http.StatusBadRequest, "invalid_id", "Use a session id up to 200 characters.")
		return
	}
	tel, ok := h.analyticsTelemetry(c)
	if !ok {
		return
	}
	projectID := projectOf(c)
	session, err := tel.GetReplaySession(c.Request.Context(), projectID, id)
	if err != nil {
		if errors.Is(err, telemetry.ErrPersonNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That replay session does not exist.")
			return
		}
		h.analyticsError(c, err)
		return
	}
	eventsList, err := h.readReplayChunkEvents(c.Request.Context(), projectID, session.SessionID)
	if err != nil {
		h.log.Error("read replay chunks", "err", err, "project", projectID, "session", session.SessionID)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the stored replay chunks.")
		return
	}
	if eventsList == nil {
		eventsList = []json.RawMessage{}
	}
	analysis := analyzeReplayEvents(eventsList, session.StartedAt)
	errorMarkers := analysis.ErrorMarkers
	if errorMarkers == nil {
		errorMarkers = []int{}
	}
	rageMarkers := analysis.RageClickMarkers
	if rageMarkers == nil {
		rageMarkers = []int{}
	}
	c.JSON(http.StatusOK, gin.H{
		"session":          session,
		"events":           eventsList,
		"errorMarkers":     errorMarkers,
		"rageClickMarkers": rageMarkers,
	})
}
