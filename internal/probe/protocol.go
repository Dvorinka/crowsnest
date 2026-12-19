package probe

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	ConnectPath  = "/api/v1/probes/connect"
	Concurrency  = 4
	MessageLimit = 256 << 10
)

var label = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func ValidLabel(value string) bool { return label.MatchString(value) }

type Message struct {
	Type   string         `json:"type"`
	ID     string         `json:"id,omitempty"`
	Region string         `json:"region,omitempty"`
	Job    *Job           `json:"job,omitempty"`
	Result *check.Outcome `json:"result,omitempty"`
}

type Job struct {
	Type     string          `json:"type"`
	Target   string          `json:"target"`
	Interval int             `json:"intervalSeconds"`
	Timeout  int             `json:"timeoutSeconds"`
	Retries  int             `json:"retries"`
	Config   json.RawMessage `json:"config"`
}

func (j Job) Monitor() store.Monitor {
	return store.Monitor{
		Type: j.Type, Target: j.Target, IntervalSeconds: j.Interval,
		TimeoutSeconds: j.Timeout, Retries: j.Retries, Config: j.Config,
	}
}

func (j Job) Deadline() time.Duration {
	return time.Duration((1+j.Retries)*j.Timeout+j.Retries*(j.Retries+1)/2+10) * time.Second
}
