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
	flushMu sync.Mutex
	stats   map[ingestStatKey]*ingestStatDelta
	touches map[ingestTouchKey]struct{}

	modMu    sync.RWMutex
	modCache map[string]moduleCacheEntry

	startOnce sync.Once
	stop      chan struct{}
}

func newIngestPerf(st *store.Store) *ingestPerf {
	return &ingestPerf{
		st:       st,
		stats:    make(map[ingestStatKey]*ingestStatDelta),
		touches:  make(map[ingestTouchKey]struct{}),
		modCache: make(map[string]moduleCacheEntry),
		stop:     make(chan struct{}),
	}
}

func (p *ingestPerf) start() {
	if p == nil || p.st == nil {
		return
	}
	p.startOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-p.stop:
					p.flush(context.Background())
					return
				case <-ticker.C:
					p.flush(context.Background())
				}
			}
		}()
	})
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
