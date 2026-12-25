// Ported from henrygd/beszel agent/connection_manager.go (MIT, henrygd).
// Package agent implements the unified crowsnest host agent: collectors,
// DogStatsD listener, local Prometheus scrape forwarding, CBOR WebSocket
// transport with ring-buffer replay, and regional check execution.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/collect"
	agentlogs "github.com/Dvorinka/crowsnest/internal/agent/logs"
	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/agent/statsd"
	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const defaultBufferCap = 180

type Config struct {
	Server        string
	Token         string
	Name          string
	Region        string
	Version       string
	Interval      time.Duration
	ChecksOnly    bool
	AllowPrivate  bool
	DNSResolver   string
	DockerSocket  string
	StatsDAddr    string
	ScrapeTargets []string
	LogFiles      []string
	LogStatePath  string
	LogDocker     bool
	LogJournald   bool
	BufferCap     int
}

type RingBuffer struct {
	mu    sync.Mutex
	cap   int
	items []proto.Frame
}

func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = defaultBufferCap
	}
	return &RingBuffer{cap: capacity}
}

func (b *RingBuffer) Push(f proto.Frame) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) >= b.cap {
		copy(b.items, b.items[1:])
		b.items[len(b.items)-1] = f
		return
	}
	b.items = append(b.items, f)
}

func (b *RingBuffer) Drain() []proto.Frame {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) == 0 {
		return nil
	}
	out := b.items
	b.items = nil
	return out
}

func (b *RingBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.items)
}

func wsURL(server string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || u.Host == "" {
		return "", errors.New("CROWSNEST_SERVER must be a valid http(s) URL")
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", errors.New("CROWSNEST_SERVER must use http or https")
	}
	u.Path = strings.TrimRight(u.Path, "/") + proto.ConnectPath
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func Run(ctx context.Context, cfg Config, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return errors.New("CROWSNEST_AGENT_TOKEN is required")
	}
	endpoint, err := wsURL(cfg.Server)
	if err != nil {
		return err
	}
	if cfg.Interval <= 0 {
		cfg.Interval = proto.DefaultIntervalSec * time.Second
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}

	var col *collect.Collector
	if !cfg.ChecksOnly {
		col = collect.New(cfg.Version, cfg.DockerSocket)
		// Warm up CPU/disk/network deltas so the first reported sample is meaningful.
		col.Sample(ctx)
	}

	var sd *statsd.Server
	if !cfg.ChecksOnly && strings.TrimSpace(cfg.StatsDAddr) != "" {
		sd = statsd.New(strings.TrimSpace(cfg.StatsDAddr), cfg.Name)
		go func() {
			if err := sd.Run(ctx); err != nil {
				log.Error("statsd listener failed", "addr", cfg.StatsDAddr, "error", err)
			}
		}()
	}

	var logTail *agentlogs.Tailer
	if !cfg.ChecksOnly {
		t := agentlogs.New(agentlogs.Config{
			FileGlobs: cfg.LogFiles, StatePath: cfg.LogStatePath,
			DockerSocket: cfg.DockerSocket, DockerLogs: cfg.LogDocker,
			Journald: cfg.LogJournald, HostName: cfg.Name,
		})
		if t.Enabled() {
			logTail = t
		}
	}

	buf := NewRingBuffer(cfg.BufferCap)
	backoff := time.Second
	for {
		started := time.Now()
		err := session(ctx, endpoint, cfg, col, sd, logTail, buf, log)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Warn("agent disconnected", "error", err, "buffered", buf.Len())
		}
		// A stable connection resets backoff so a later blip reconnects fast.
		if time.Since(started) >= 30*time.Second {
			backoff = time.Second
		}
		// Jittered exponential backoff capped at 30s. Keep collecting host
		// metrics while offline so a reconnect replays the gap with original
		// timestamps instead of losing it.
		jitter := time.Duration(rand.Int64N(int64(backoff / 2)))
		delay := backoff + jitter
		var sample func() (proto.Frame, bool)
		if col != nil {
			sample = func() (proto.Frame, bool) {
				s := col.Sample(ctx)
				return proto.Frame{Type: "metrics", Metrics: &s}, true
			}
		}
		waitWithSampling(ctx, cfg.Interval, delay, sample, buf.Push)
		if ctx.Err() != nil {
			return nil
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

// waitWithSampling waits out a reconnect delay while still collecting frames
// on the sampling interval. The timer is authoritative for reconnect timing;
// sampling never delays a reconnect that is already due.
func waitWithSampling(ctx context.Context, interval, delay time.Duration, sample func() (proto.Frame, bool), push func(proto.Frame)) {
	if interval <= 0 {
		interval = proto.DefaultIntervalSec * time.Second
	}
	if delay <= 0 {
		delay = time.Millisecond
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	if sample == nil || push == nil {
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		return
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case <-tick.C:
			if f, ok := sample(); ok {
				push(f)
			}
		}
	}
}

// replayBuffer drains buffered frames in order. If a send fails, the failed
// frame and every remaining frame stay buffered for the next session.
func replayBuffer(buf *RingBuffer, send func(proto.Frame) error) error {
	pending := buf.Drain()
	for i, f := range pending {
		if err := send(f); err != nil {
			for _, rest := range pending[i:] {
				buf.Push(rest)
			}
			return err
		}
	}
	return nil
}

func session(ctx context.Context, endpoint string, cfg Config, col *collect.Collector, sd *statsd.Server, logTail *agentlogs.Tailer, buf *RingBuffer, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	header := http.Header{"Authorization": []string{"Bearer " + cfg.Token}}
	conn, _, err := dialer.DialContext(ctx, endpoint, header)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	conn.SetReadLimit(proto.MaxFrameBytes)
	writeMu := sync.Mutex{}
	sendFrame := func(f proto.Frame) error {
		raw, err := proto.Encode(f)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.BinaryMessage, raw)
	}

	hello := proto.Frame{
		Type:        "hello",
		Name:        cfg.Name,
		Region:      cfg.Region,
		Version:     cfg.Version,
		ChecksOnly:  cfg.ChecksOnly,
		IntervalSec: int(cfg.Interval.Seconds()),
	}
	if err := sendFrame(hello); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	welcome, err := proto.Decode(raw)
	if err != nil || welcome.Type != "welcome" {
		return errors.New("server rejected agent handshake")
	}

	// Replay any buffered frames accumulated while disconnected.
	if err := replayBuffer(buf, sendFrame); err != nil {
		return err
	}
	log.Info("agent connected", "host", welcome.Name, "checksOnly", cfg.ChecksOnly, "region", cfg.Region)

	errCh := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)

	// Reader handles server heartbeats and regional check dispatches.
	go func() {
		for {
			_ = conn.SetReadDeadline(time.Now().Add(max(45*time.Second, cfg.Interval*3)))
			_, data, err := conn.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			f, err := proto.Decode(data)
			if err != nil {
				errCh <- err
				return
			}
			switch f.Type {
			case "heartbeat":
			case "check":
				if f.Job == nil {
					continue
				}
				go func(id string, job proto.CheckJob) {
					m := store.Monitor{
						Type: job.Type, Target: job.Target, IntervalSeconds: job.Interval,
						TimeoutSeconds: job.Timeout, Retries: job.Retries, Config: json.RawMessage(job.Config),
					}
					runCtx, cancel := context.WithTimeout(ctx, time.Duration((1+job.Retries)*job.Timeout+5)*time.Second)
					defer cancel()
					deps := check.Deps{
						HTTPClient: safenet.HTTPClient(cfg.AllowPrivate, time.Duration(job.Timeout)*time.Second),
						Dialer:     &safenet.Dialer{AllowPrivate: cfg.AllowPrivate, Timeout: time.Duration(job.Timeout) * time.Second},
						Resolver:   cfg.DNSResolver,
					}
					outcome := check.Run(runCtx, m, deps)
					_ = sendFrame(proto.Frame{Type: "check_result", ID: id, Result: &outcome})
				}(f.ID, *f.Job)
			}
		}
	}()

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errCh:
			return err
		case <-hb.C:
			if err := sendFrame(proto.Frame{Type: "heartbeat"}); err != nil {
				return err
			}
		case <-ticker.C:
			if col != nil {
				sample := col.Sample(ctx)
				frame := proto.Frame{Type: "metrics", Metrics: &sample}
				if err := sendFrame(frame); err != nil {
					buf.Push(frame)
					return err
				}
			}
			var forwarded []proto.MetricSample
			if sd != nil {
				forwarded = append(forwarded, sd.Drain(time.Now())...)
			}
			if !cfg.ChecksOnly && len(cfg.ScrapeTargets) > 0 {
				forwarded = append(forwarded, ScrapeLocalTargets(ctx, cfg.ScrapeTargets, cfg.Name, cfg.AllowPrivate)...)
			}
			if len(forwarded) > 0 {
				frame := proto.Frame{Type: "remote_write", Samples: forwarded}
				if err := sendFrame(frame); err != nil {
					buf.Push(frame)
					return err
				}
			}
			if logTail != nil {
				if entries := logTail.Poll(ctx); len(entries) > 0 {
					frame := proto.Frame{Type: "logs", Logs: entries}
					if err := sendFrame(frame); err != nil {
						buf.Push(frame)
						return err
					}
				}
			}
		}
	}
}
