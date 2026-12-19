// Package work contains the job handlers behind crowsnest's scheduler.
package work

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type Deps struct {
	Log          *slog.Logger
	Store        *store.Store
	Queue        *jobs.Queue
	DataDir      string
	DNSResolver  string
	AllowPrivate bool
	PublicURL    string
	SecretKey    string
	SMTPURL      string
	MMDBASN      string
	MMDBCity     string
}

func Handlers(d Deps) map[string]jobs.HandlerFunc {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return map[string]jobs.HandlerFunc{
		"domain.refresh":     d.domainRefresh,
		"subdomain.discover": d.subdomainDiscover,
		"monitor.check":      d.monitorCheck,
		"notify.drain":       d.notifyDrain,
		"retention.sweep":    d.retentionSweep,
	}
}

func payloadOf(j jobs.Job, out any) error {
	if err := json.Unmarshal(j.Payload, out); err != nil {
		return fmt.Errorf("decode %s payload: %w", j.Kind, err)
	}
	return nil
}

func (d Deps) httpClient(timeout time.Duration) *http.Client {
	return safenet.HTTPClient(d.AllowPrivate, timeout)
}
