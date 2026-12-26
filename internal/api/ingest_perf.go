package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type ingestStatKey struct {
	projectID   string
	workspaceID string
	source      string
}

type ingestStatDelta struct {
	accepted int64
	dropped  int64
	reason   string
}

type ingestTouchKey struct {
	projectID   string
	workspaceID string
	keyID       string
}

type moduleCacheEntry struct {
	enabled bool
	found   bool
	exp     time.Time
}

// ingestPerf coalesces hot-path Postgres stat/touch writes and caches project
// module flags for 2s (explicitly invalidated on PATCH /project-modules/:module).
type ingestPerf struct {
	st *store.Store

	mu      sync.Mutex
	timerMu sync.Mutex
	timer   *time.Timer

	flushMu sync.Mutex
	stats   map[ingestStatKey]*ingestStatDelta
	touches map[ingestTouchKey]struct{}

	modMu    sync.RWMutex
	modCache map[string]moduleCacheEntry

	stopped bool
}

func newIngestPerf(st *store.Store) *ingestPerf {
	return &ingestPerf{
		st:       st,
		stats:    make(map[ingestStatKey]*ingestStatDelta),
		touches:  make(map[ingestTouchKey]struct{}),
		modCache: make(map[string]moduleCacheEntry),
	}
}

const ingestPerfFlushDelay = 500 * time.Millisecond

// start schedules a coalesced flush. It uses a one-shot timer instead of a
// permanent ticker goroutine, so idle test engines and shut-down servers leave
// no background goroutines behind; Stop cancels any pending timer and flushes.
func (p *ingestPerf) start() {
	p.scheduleFlush()
}

func (p *ingestPerf) scheduleFlush() {
	if p == nil || p.st == nil {
		return
	}
	p.timerMu.Lock()
	defer p.timerMu.Unlock()
	if p.stopped || p.timer != nil {
		return
	}
	p.timer = time.AfterFunc(ingestPerfFlushDelay, func() {
		p.timerMu.Lock()
		p.timer = nil
		stopped := p.stopped
		p.timerMu.Unlock()
		if stopped {
			return
		}
		p.flush(context.Background())
		if p.hasPending() {
			p.scheduleFlush()
		}
	})
}

func (p *ingestPerf) hasPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.stats) > 0 || len(p.touches) > 0
}

// Stop cancels the pending coalesced flush and flushes any pending stats and
// key touches. It is idempotent and safe when the flusher was never started.
func (p *ingestPerf) Stop() {
	if p == nil {
		return
	}
	p.timerMu.Lock()
	p.stopped = true
	timer := p.timer
	p.timer = nil
	p.timerMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if p.st != nil {
		p.flush(context.Background())
	}
}

func (p *ingestPerf) record(projectID, workspaceID, source string, accepted, dropped int64, reason string) {
	if p == nil || p.st == nil || (accepted == 0 && dropped == 0 && reason == "") {
		return
	}
	p.start()
	k := ingestStatKey{projectID: projectID, workspaceID: workspaceID, source: source}
	p.mu.Lock()
	d := p.stats[k]
	if d == nil {
		d = &ingestStatDelta{}
		p.stats[k] = d
	}
	d.accepted += accepted
	d.dropped += dropped
	if reason != "" {
		d.reason = reason
	}
	p.mu.Unlock()
}

func (p *ingestPerf) touchKey(projectID, workspaceID, keyID string) {
	if p == nil || p.st == nil || keyID == "" {
		return
	}
	p.start()
	p.mu.Lock()
	p.touches[ingestTouchKey{projectID: projectID, workspaceID: workspaceID, keyID: keyID}] = struct{}{}
	p.mu.Unlock()
}

func (p *ingestPerf) flush(ctx context.Context) {
	if p == nil || p.st == nil {
		return
	}
	// Serialize flushes so explicit callers (sources/metrics reads) always wait
	// for any in-flight background flush to commit before returning.
	p.flushMu.Lock()
	defer p.flushMu.Unlock()

	p.mu.Lock()
	if len(p.stats) == 0 && len(p.touches) == 0 {
		p.mu.Unlock()
		return
	}
	stats := p.stats
	touches := p.touches
	p.stats = make(map[ingestStatKey]*ingestStatDelta)
	p.touches = make(map[ingestTouchKey]struct{})
	p.mu.Unlock()

	for k, d := range stats {
		sctx := store.WithProject(store.WithWorkspace(ctx, k.workspaceID), k.projectID)
		_ = p.st.ForProject(k.projectID).RecordIngestSourceStats(sctx, k.source, d.accepted, d.dropped, d.reason)
	}
	for k := range touches {
		sctx := store.WithProject(store.WithWorkspace(ctx, k.workspaceID), k.projectID)
		_ = p.st.ForProject(k.projectID).TouchIngestKey(sctx, k.keyID)
	}
}

func (p *ingestPerf) moduleEnabled(ctx context.Context, projectID, module string) (enabled bool, found bool, err error) {
	if p == nil || p.st == nil {
		return false, false, store.ErrNotFound
	}
	cacheKey := projectID + ":" + module
	now := time.Now()
	p.modMu.RLock()
	ent, ok := p.modCache[cacheKey]
	p.modMu.RUnlock()
	if ok && now.Before(ent.exp) {
		return ent.enabled, ent.found, nil
	}
	m, err := p.st.ForProject(projectID).ProjectModuleByModule(ctx, module)
	if errors.Is(err, store.ErrNotFound) {
		p.modMu.Lock()
		p.modCache[cacheKey] = moduleCacheEntry{enabled: false, found: false, exp: now.Add(2 * time.Second)}
		p.modMu.Unlock()
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	p.modMu.Lock()
	p.modCache[cacheKey] = moduleCacheEntry{enabled: m.Enabled, found: true, exp: now.Add(2 * time.Second)}
	p.modMu.Unlock()
	return m.Enabled, true, nil
}

func (p *ingestPerf) invalidateModule(projectID, module string) {
	if p == nil {
		return
	}
	p.modMu.Lock()
	delete(p.modCache, projectID+":"+module)
	p.modMu.Unlock()
}

func (h *handlers) recordIngestStats(ctx context.Context, source string, accepted, dropped int64, reason string) {
	projID, _ := store.ProjectFromContext(ctx)
	wsID, _ := store.WorkspaceFromContext(ctx)
	if h.ingestPerf != nil {
		h.ingestPerf.record(projID, wsID, source, accepted, dropped, reason)
		return
	}
	if h.store != nil {
		_ = h.store.ForProject(projID).RecordIngestSourceStats(ctx, source, accepted, dropped, reason)
	}
}

func (h *handlers) touchIngestKey(ctx context.Context, keyID string) {
	if keyID == "" {
		return
	}
	projID, _ := store.ProjectFromContext(ctx)
	wsID, _ := store.WorkspaceFromContext(ctx)
	if h.ingestPerf != nil {
		h.ingestPerf.touchKey(projID, wsID, keyID)
		return
	}
	if h.store != nil {
		_ = h.store.ForProject(projID).TouchIngestKey(ctx, keyID)
	}
}

func (h *handlers) flushIngestStats(ctx context.Context) {
	if h.ingestPerf != nil {
		h.ingestPerf.flush(ctx)
	}
}

func (h *handlers) cachedModuleEnabled(ctx context.Context, projectID, module string) (bool, bool, error) {
	if h.ingestPerf != nil {
		return h.ingestPerf.moduleEnabled(ctx, projectID, module)
	}
	m, err := h.store.ForProject(projectID).ProjectModuleByModule(ctx, module)
	if errors.Is(err, store.ErrNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return m.Enabled, true, nil
}
