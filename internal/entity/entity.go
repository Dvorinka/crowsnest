// Package entity resolves, links, and tracks operational entities and change
// events inside a project boundary, with a bounded LRU cache to debounce hot
// upserts on the ingest path.
package entity

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	defaultMaxEntries = 4096
	defaultDebounce   = time.Minute
)

var validKinds = map[string]bool{
	"service": true, "host": true, "container": true, "domain": true,
	"monitor": true, "environment": true, "release": true, "database": true, "queue": true, "rpc": true, "http": true,
}

var validLinkKinds = map[string]bool{
	"runs_on": true, "calls": true, "serves": true,
	"checks": true, "belongs_to": true, "deployed_as": true,
}

var validChangeKinds = map[string]bool{
	"deploy": true, "config": true, "dns": true,
	"tls": true, "flag": true, "incident": true, "note": true,
}

type Entity struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"-"`
	Kind        string          `json:"kind"`
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Attrs       json.RawMessage `json:"attrs"`
	FirstSeenAt time.Time       `json:"firstSeenAt"`
	LastSeenAt  time.Time       `json:"lastSeenAt"`
}

type Link struct {
	ProjectID  string    `json:"-"`
	FromID     string    `json:"fromId"`
	ToID       string    `json:"toId"`
	FromName   string    `json:"fromName,omitempty"`
	FromKind   string    `json:"fromKind,omitempty"`
	ToName     string    `json:"toName,omitempty"`
	ToKind     string    `json:"toKind,omitempty"`
	Kind       string    `json:"kind"`
	Source     string    `json:"source"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

type ChangeEvent struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"-"`
	EntityID    *string         `json:"entityId"`
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Version     string          `json:"version"`
	Environment string          `json:"environment"`
	Meta        json.RawMessage `json:"meta"`
	OccurredAt  time.Time       `json:"occurredAt"`
	CreatedAt   time.Time       `json:"createdAt"`
}

func ValidKind(kind string) bool       { return validKinds[kind] }
func ValidLinkKind(kind string) bool   { return validLinkKinds[kind] }
func ValidChangeKind(kind string) bool { return validChangeKinds[kind] }

type cacheEntry struct {
	key    string
	id     string
	seenAt time.Time
}

type Service struct {
	db         *pgxpool.Pool
	maxEntries int
	debounce   time.Duration

	mu    sync.Mutex
	order *list.List
	cache map[string]*list.Element
}

func New(db *pgxpool.Pool) *Service {
	return &Service{
		db:         db,
		maxEntries: defaultMaxEntries,
		debounce:   defaultDebounce,
		order:      list.New(),
		cache:      make(map[string]*list.Element),
	}
}

func projectFrom(ctx context.Context) (string, error) {
	projectID, ok := store.ProjectFromContext(ctx)
	if !ok {
		return "", store.ErrInvalid
	}
	return projectID, nil
}

func (s *Service) cacheGet(key string, now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	el, ok := s.cache[key]
	if !ok {
		return "", false
	}
	entry := el.Value.(*cacheEntry)
	if now.Sub(entry.seenAt) >= s.debounce {
		return "", false
	}
	s.order.MoveToFront(el)
	return entry.id, true
}

func (s *Service) cacheSet(key, entityID string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if el, ok := s.cache[key]; ok {
		entry := el.Value.(*cacheEntry)
		entry.id = entityID
		entry.seenAt = now
		s.order.MoveToFront(el)
		return
	}
	el := s.order.PushFront(&cacheEntry{key: key, id: entityID, seenAt: now})
	s.cache[key] = el
	for s.order.Len() > s.maxEntries {
		back := s.order.Back()
		if back == nil {
			break
		}
		s.order.Remove(back)
		delete(s.cache, back.Value.(*cacheEntry).key)
	}
}

func normalizeAttrs(attrs json.RawMessage) json.RawMessage {
	if len(attrs) == 0 {
		return json.RawMessage(`{}`)
	}
	return attrs
}

// UpsertEntity resolves or refreshes an entity inside the context's project.
// Repeated calls within the debounce window return the cached ID.
func (s *Service) UpsertEntity(ctx context.Context, preferredID, kind, key, name string, attrs json.RawMessage) (Entity, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return Entity{}, err
	}
	kind = strings.TrimSpace(kind)
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	if name == "" {
		name = key
	}
	if !validKinds[kind] || key == "" || utf8.RuneCountInString(key) > 256 || utf8.RuneCountInString(name) > 256 {
		return Entity{}, store.ErrInvalid
	}
	cacheKey := projectID + "\x00" + kind + "\x00" + key
	now := time.Now()
	if attrs == nil {
		if cachedID, ok := s.cacheGet(cacheKey, now); ok {
			return Entity{ID: cachedID, ProjectID: projectID, Kind: kind, Key: key, Name: name, Attrs: json.RawMessage(`{}`)}, nil
		}
	}
	entityID := strings.TrimSpace(preferredID)
	if entityID == "" {
		entityID = id.New("ent")
	}
	rawAttrs := normalizeAttrs(attrs)
	var e Entity
	err = s.db.QueryRow(ctx, `
		INSERT INTO entities (id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, now(), now())
		ON CONFLICT (project_id, kind, key) DO UPDATE SET
			name = EXCLUDED.name,
			attrs = CASE WHEN $7 THEN EXCLUDED.attrs ELSE entities.attrs END,
			last_seen_at = now()
		RETURNING id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at`,
		entityID, projectID, kind, key, name, string(rawAttrs), len(attrs) > 0,
	).Scan(&e.ID, &e.ProjectID, &e.Kind, &e.Key, &e.Name, &e.Attrs, &e.FirstSeenAt, &e.LastSeenAt)
	if err != nil {
		return Entity{}, err
	}
	s.cacheSet(cacheKey, e.ID, now)
	return e, nil
}

// LinkEntities creates or refreshes a directed link between two entities that
// both belong to the context's project.
func (s *Service) LinkEntities(ctx context.Context, fromID, toID, kind, source string) error {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return err
	}
	if !validLinkKinds[kind] || fromID == "" || toID == "" || fromID == toID {
		return store.ErrInvalid
	}
	linkKey := projectID + "\x00link\x00" + fromID + "\x00" + toID + "\x00" + kind
	now := time.Now()
	if _, ok := s.cacheGet(linkKey, now); ok {
		return nil
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO entity_links (project_id, from_id, to_id, kind, source, last_seen_at)
		SELECT $1, f.id, t.id, $4, $5, now()
		FROM entities f JOIN entities t ON t.project_id = f.project_id
		WHERE f.project_id = $1 AND f.id = $2 AND t.id = $3
		ON CONFLICT (from_id, to_id, kind) DO UPDATE SET
			source = EXCLUDED.source, last_seen_at = now()
		WHERE entity_links.project_id = EXCLUDED.project_id`,
		projectID, fromID, toID, kind, strings.TrimSpace(source))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	s.cacheSet(linkKey, "1", now)
	return nil
}

func (s *Service) ListEntities(ctx context.Context, kind string) ([]Entity, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return nil, err
	}
	kind = strings.TrimSpace(kind)
	if kind != "" && !validKinds[kind] {
		return nil, store.ErrInvalid
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at
		FROM entities
		WHERE project_id = $1 AND ($2 = '' OR kind = $2)
		ORDER BY kind, name, id`, projectID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entity{}
	for rows.Next() {
		var e Entity
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.Kind, &e.Key, &e.Name, &e.Attrs, &e.FirstSeenAt, &e.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) GetEntity(ctx context.Context, entityID string) (Entity, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return Entity{}, err
	}
	var e Entity
	err = s.db.QueryRow(ctx, `
		SELECT id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at
		FROM entities WHERE id = $1 AND project_id = $2`, entityID, projectID).
		Scan(&e.ID, &e.ProjectID, &e.Kind, &e.Key, &e.Name, &e.Attrs, &e.FirstSeenAt, &e.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entity{}, store.ErrNotFound
	}
	return e, err
}

func (s *Service) ListLinksForEntity(ctx context.Context, entityID string) ([]Link, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT l.project_id, l.from_id, l.to_id, f.name, f.kind, t.name, t.kind, l.kind, l.source, l.last_seen_at
		FROM entity_links l
		JOIN entities f ON f.id = l.from_id AND f.project_id = l.project_id
		JOIN entities t ON t.id = l.to_id AND t.project_id = l.project_id
		WHERE l.project_id = $1 AND (l.from_id = $2 OR l.to_id = $2)
		ORDER BY l.kind, f.name, t.name`, projectID, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Link{}
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.ProjectID, &l.FromID, &l.ToID, &l.FromName, &l.FromKind, &l.ToName, &l.ToKind, &l.Kind, &l.Source, &l.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type ChangeInput struct {
	EntityID    *string
	Kind        string
	Title       string
	Version     string
	Environment string
	Meta        json.RawMessage
	OccurredAt  *time.Time
}

func (s *Service) RecordChangeEvent(ctx context.Context, in ChangeInput) (ChangeEvent, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return ChangeEvent{}, err
	}
	in.Kind = strings.TrimSpace(in.Kind)
	in.Title = strings.TrimSpace(in.Title)
	in.Version = strings.TrimSpace(in.Version)
	in.Environment = strings.TrimSpace(in.Environment)
	if !validChangeKinds[in.Kind] || in.Title == "" || utf8.RuneCountInString(in.Title) > 200 ||
		utf8.RuneCountInString(in.Version) > 120 || utf8.RuneCountInString(in.Environment) > 64 {
		return ChangeEvent{}, store.ErrInvalid
	}
	var entityID *string
	if in.EntityID != nil && strings.TrimSpace(*in.EntityID) != "" {
		eid := strings.TrimSpace(*in.EntityID)
		if _, err := s.GetEntity(ctx, eid); err != nil {
			return ChangeEvent{}, err
		}
		entityID = &eid
	}
	occurredAt := time.Now().UTC()
	if in.OccurredAt != nil && !in.OccurredAt.IsZero() {
		occurredAt = in.OccurredAt.UTC()
	}
	meta := normalizeAttrs(in.Meta)
	ce := ChangeEvent{
		ID: id.New("chg"), ProjectID: projectID, EntityID: entityID,
		Kind: in.Kind, Title: in.Title, Version: in.Version,
		Environment: in.Environment, Meta: meta, OccurredAt: occurredAt,
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO change_events (id, project_id, entity_id, kind, title, version, environment, meta, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
		RETURNING created_at`,
		ce.ID, ce.ProjectID, ce.EntityID, ce.Kind, ce.Title, ce.Version, ce.Environment, string(ce.Meta), ce.OccurredAt,
	).Scan(&ce.CreatedAt)
	return ce, err
}

func (s *Service) ListChangeEvents(ctx context.Context, environment, entityID string, limit int) ([]ChangeEvent, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, entity_id, kind, title, version, environment, meta, occurred_at, created_at
		FROM change_events
		WHERE project_id = $1
		  AND ($2 = '' OR environment = $2)
		  AND ($3 = '' OR entity_id = $3)
		ORDER BY occurred_at DESC, created_at DESC
		LIMIT $4`, projectID, strings.TrimSpace(environment), strings.TrimSpace(entityID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChangeEvent{}
	for rows.Next() {
		var ce ChangeEvent
		if err := rows.Scan(&ce.ID, &ce.ProjectID, &ce.EntityID, &ce.Kind, &ce.Title, &ce.Version, &ce.Environment, &ce.Meta, &ce.OccurredAt, &ce.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ce)
	}
	return out, rows.Err()
}

// ChangeEventsAfter returns project change events strictly after the
// (created_at, id) cursor in creation order. It backs the change-events SSE
// stream; callers must advance the cursor with each returned event's
// CreatedAt and ID.
func (s *Service) ChangeEventsAfter(ctx context.Context, after time.Time, afterID, environment string, limit int) ([]ChangeEvent, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, entity_id, kind, title, version, environment, meta, occurred_at, created_at
		FROM change_events
		WHERE project_id = $1
		  AND ($3 = '' OR environment = $3)
		  AND (created_at > $2 OR (created_at = $2 AND id > $4))
		ORDER BY created_at, id
		LIMIT $5`, projectID, after.UTC(), strings.TrimSpace(environment), afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChangeEvent{}
	for rows.Next() {
		var ce ChangeEvent
		if err := rows.Scan(&ce.ID, &ce.ProjectID, &ce.EntityID, &ce.Kind, &ce.Title, &ce.Version, &ce.Environment, &ce.Meta, &ce.OccurredAt, &ce.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ce)
	}
	return out, rows.Err()
}

// SyncDomain keeps the domain entity row current without blocking callers on error.
func (s *Service) SyncDomain(ctx context.Context, domain store.Domain) (Entity, error) {
	attrs, _ := json.Marshal(map[string]any{"domainId": domain.ID})
	return s.UpsertEntity(ctx, "ent_dom_"+domain.ID, "domain", domain.Name, domain.Name, attrs)
}

// SyncDomainService ensures a service entity exists and links domain -> serves -> service.
func (s *Service) SyncDomainService(ctx context.Context, domain store.Domain, serviceKey, serviceName string) (Entity, error) {
	domEnt, err := s.SyncDomain(ctx, domain)
	if err != nil {
		return Entity{}, err
	}
	svcEnt, err := s.UpsertEntity(ctx, "", "service", serviceKey, serviceName, nil)
	if err != nil {
		return Entity{}, err
	}
	if err := s.LinkEntities(ctx, domEnt.ID, svcEnt.ID, "serves", "domain"); err != nil {
		return Entity{}, err
	}
	return svcEnt, nil
}

// SyncMonitor keeps the monitor entity and optional `checks` link to its domain current.
// When a service entity shares the monitor's domain key, a `serves` link is also maintained.
func (s *Service) SyncMonitor(ctx context.Context, m store.Monitor) (Entity, error) {
	attrs, _ := json.Marshal(map[string]any{"monitorId": m.ID, "type": m.Type, "target": m.Target})
	monEnt, err := s.UpsertEntity(ctx, "ent_mon_"+m.ID, "monitor", m.ID, m.Name, attrs)
	if err != nil {
		return Entity{}, err
	}
	if m.DomainID != nil && *m.DomainID != "" {
		domEntID := "ent_dom_" + *m.DomainID
		if domEnt, err := s.GetEntity(ctx, domEntID); err == nil {
			_ = s.LinkEntities(ctx, monEnt.ID, domEntID, "checks", "monitor")
			if services, err := s.ListEntities(ctx, "service"); err == nil {
				for _, svc := range services {
					if svc.Key == domEnt.Key {
						_ = s.LinkEntities(ctx, domEntID, svc.ID, "serves", "monitor")
					}
				}
			}
		}
	}
	return monEnt, nil
}

// DependencyEntityLimit caps distinct dependency entities per project. Further
// targets fold into a type-specific "other" node.
const DependencyEntityLimit = 500

// ResolveDependencyEntity upserts a dependency entity while enforcing the
// per-project cap across database, queue, rpc and http kinds. Overflow targets
// are folded into one "other" entity per dependency kind.
func (s *Service) ResolveDependencyEntity(ctx context.Context, kind, key, name string) (Entity, error) {
	projectID, err := projectFrom(ctx)
	if err != nil {
		return Entity{}, err
	}
	if !validKinds[kind] || (kind != "database" && kind != "queue" && kind != "rpc" && kind != "http") {
		return Entity{}, store.ErrInvalid
	}
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	if key == "" {
		return Entity{}, store.ErrInvalid
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entities WHERE project_id = $1 AND kind = $2 AND key = $3)`, projectID, kind, key).Scan(&exists); err != nil {
		return Entity{}, err
	}
	if !exists && !strings.HasPrefix(key, "other:") {
		var count int
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM entities WHERE project_id = $1 AND kind IN ('database', 'queue', 'rpc', 'http') AND key NOT LIKE 'other:%'`, projectID).Scan(&count); err != nil {
			return Entity{}, err
		}
		if count >= DependencyEntityLimit {
			key = "other:" + kind
			name = "other"
		}
	}
	return s.UpsertEntity(ctx, "", kind, key, name, nil)
}
