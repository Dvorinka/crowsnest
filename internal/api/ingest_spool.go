package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// SpoolEnvelope is the durable frame written to internal/spool before an
// ingest endpoint acknowledges a batch.
type SpoolEnvelope struct {
	ProjectID   string         `json:"projectId"`
	WorkspaceID string         `json:"workspaceId"`
	Source      string         `json:"source"`
	KeyID       string         `json:"keyId"`
	DedupeScope string         `json:"dedupeScope"`
	Events      []events.Event `json:"events"`
}

// EventSpooler appends validated event batches to the local disk spool and
// drains them into Postgres in order.
type EventSpooler struct {
	spool  *spool.Spool
	store  *store.Store
	log    *slog.Logger
	notify chan struct{}
	mu     sync.Mutex
}

func NewEventSpooler(sp *spool.Spool, st *store.Store, log *slog.Logger) *EventSpooler {
	if log == nil {
		log = slog.Default()
	}
	return &EventSpooler{
		spool:  sp,
		store:  st,
		log:    log,
		notify: make(chan struct{}, 1),
	}
}

func (e *EventSpooler) Enqueue(env SpoolEnvelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := e.spool.Append("events", raw); err != nil {
		return err
	}
	select {
	case e.notify <- struct{}{}:
	default:
	}
	return nil
}

func (e *EventSpooler) Run(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = e.Flush(flushCtx)
			cancel()
			return
		case <-e.notify:
			_ = e.Flush(ctx)
		case <-ticker.C:
			_ = e.Flush(ctx)
		}
	}
}

// Flush synchronously drains pending spool records into Postgres. If Postgres
// returns an error, draining stops without advancing the committed offset.
func (e *EventSpooler) Flush(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.spool.Drain(ctx, func(rec spool.Record) error {
		if rec.Stream != "events" {
			return nil
		}
		var env SpoolEnvelope
		if err := json.Unmarshal(rec.Payload, &env); err != nil {
			e.log.Error("corrupt spool envelope skipped", "error", err)
			return nil
		}
		if env.ProjectID == "" || len(env.Events) == 0 {
			return nil
		}
		writeCtx := store.WithProject(store.WithWorkspace(ctx, env.WorkspaceID), env.ProjectID)
		_, err := e.store.ForProject(env.ProjectID).InsertEvents(writeCtx, env.Source, env.KeyID, env.DedupeScope, env.Events)
		if err != nil {
			e.log.Error("spool drain insert failed", "error", err, "project", env.ProjectID, "source", env.Source)
			return err
		}
		return nil
	})
	if err != nil && !errors.Is(err, spool.ErrClosed) && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (e *EventSpooler) Stats() spool.Stats {
	return e.spool.Stats()
}

// Spool returns the underlying disk spool so callers can avoid double-counting
// when tests share a single spool between EventSpooler and SpoolWriter.
func (e *EventSpooler) Spool() *spool.Spool {
	if e == nil {
		return nil
	}
	return e.spool
}
