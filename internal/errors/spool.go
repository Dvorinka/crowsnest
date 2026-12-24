package errors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Dvorinka/crowsnest/internal/spool"
)

const errorSpoolStream = "errors"

// SentryRecord is one accepted Sentry envelope item persisted durably before
// the receiver acknowledges the request.
type SentryRecord struct {
	ProjectID   string          `json:"projectId"`
	WorkspaceID string          `json:"workspaceId"`
	KeyID       string          `json:"keyId,omitempty"`
	Source      string          `json:"source"`
	Kind        string          `json:"kind"`
	EventID     string          `json:"eventId,omitempty"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	Payload     json.RawMessage `json:"payload"`
}

// SentrySpool is the fsynced disk queue between the Sentry receiver and the
// error drain worker. Payloads are scrubbed before Append writes them.
type SentrySpool struct {
	sp  *spool.Spool
	cfg ScrubConfig
}

func OpenSentrySpool(dir string, maxBytes int64, cfg ScrubConfig) (*SentrySpool, error) {
	if maxBytes <= 0 {
		maxBytes = 256 << 20
	}
	sp, err := spool.Open(dir, maxBytes)
	if err != nil {
		return nil, err
	}
	return &SentrySpool{sp: sp, cfg: cfg}, nil
}

// Append scrubs JSON payloads, then fsyncs the record before returning. A
// non-nil error means the receiver must not acknowledge the event.
func (s *SentrySpool) Append(rec SentryRecord) error {
	if rec.ProjectID == "" || rec.Kind == "" || len(rec.Payload) == 0 {
		return errors.New("sentry record needs project, kind and payload")
	}
	if rec.ReceivedAt.IsZero() {
		rec.ReceivedAt = time.Now().UTC()
	}
	if rec.Source == "" {
		rec.Source = "sentry"
	}
	scrubbed, err := ScrubJSON(rec.Payload, s.cfg)
	if err != nil {
		return fmt.Errorf("scrub %s payload: %w", rec.Kind, err)
	}
	rec.Payload = scrubbed
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.sp.Append(errorSpoolStream, raw)
	return err
}

// Drain delivers pending records in order. A handler error leaves the record
// and everything after it unconsumed for the next flush.
func (s *SentrySpool) Drain(ctx context.Context, fn func(SentryRecord) error) (int, error) {
	return s.sp.Drain(ctx, func(rec spool.Record) error {
		if rec.Stream != errorSpoolStream {
			return nil
		}
		var out SentryRecord
		if err := json.Unmarshal(rec.Payload, &out); err != nil {
			return nil // corrupt record: skip rather than wedge the queue
		}
		return fn(out)
	})
}

func (s *SentrySpool) Stats() spool.Stats { return s.sp.Stats() }

// Close closes the underlying spool.
func (s *SentrySpool) Close() error { return s.sp.Close() }
