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

// RingBuffer stores a bounded FIFO of unsent frames across reconnects.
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

func (b *RingBuffer) Push(frame proto.Frame) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.items) < b.cap {
		b.items = append(b.items, frame)
		return
	}
	// Drop the oldest frame once the buffer reaches capacity.
	copy(b.items, b.items[1:])
	b.items[len(b.items)-1] = frame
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

// Run keeps one tracing session alive until the context is cancelled. While
// offline it keeps sampling into the ring buffer so the reconnect can replay
// the gap with original timestamps.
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

	var collector *collect.Collector
	if !cfg.ChecksOnly {
		collector = collect.New(cfg.Version, cfg.DockerSocket)
		// Prime cumulative counters so the first sample contains rates.
		collector.Sample(ctx)
	}

	var statsdServer *statsd.Server
	if !cfg.ChecksOnly && strings.TrimSpace(cfg.StatsDAddr) != "" {
		statsdServer = statsd.New(strings.TrimSpace(cfg.StatsDAddr), cfg.Name)
		go func() {
			if err := statsdServer.Run(ctx); err != nil {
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

	buffer := NewRingBuffer(cfg.BufferCap)
	backoff := time.Second
	for {
		connectedAt := time.Now()
		err := session(ctx, endpoint, cfg, collector, statsdServer, logTail, buffer, log)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Warn("agent disconnected", "error", err, "buffered", buffer.Len())
		}
		if time.Since(connectedAt) >= 30*time.Second {
			backoff = time.Second
		}
		jitter := time.Duration(rand.Int64N(int64(backoff / 2)))
		delay := backoff + jitter
		var sample func() (proto.Frame, bool)
		if collector != nil {
			sample = func() (proto.Frame, bool) {
				sample := collector.Sample(ctx)
				return proto.Frame{Type: "metrics", Metrics: &sample}, true
			}
		}
		waitWithSampling(ctx, cfg.Interval, delay, sample, buffer.Push)
		if ctx.Err() != nil {
			return nil
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

// waitWithSampling waits for the reconnect delay while continuing to sample on
// the interval. Sampling never extends the reconnect timer.
func waitWithSampling(ctx context.Context, interval, delay time.Duration, sample func() (proto.Frame, bool), push func(proto.Frame)) {
	if interval <= 0 {
		interval = proto.DefaultIntervalSec * time.Second
	}
	if delay <= 0 {
		delay = time.Millisecond
	}
	reconnect := time.NewTimer(delay)
	defer reconnect.Stop()
	if sample == nil || push == nil {
		select {
		case <-ctx.Done():
		case <-reconnect.C:
		}
		return
	}
	ticks := time.NewTicker(interval)
	defer ticks.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reconnect.C:
			return
		case <-ticks.C:
			if frame, ok := sample(); ok {
				push(frame)
			}
		}
	}
}

// replayBuffer sends buffered frames in order. On failure the unsent suffix
// returns to the buffer for the next session.
func replayBuffer(buf *RingBuffer, send func(proto.Frame) error) error {
	pending := buf.Drain()
	for i, frame := range pending {
		if err := send(frame); err != nil {
			for _, rest := range pending[i:] {
				buf.Push(rest)
			}
			return err
		}
	}
	return nil
}

func session(ctx context.Context, endpoint string, cfg Config, collector *collect.Collector, statsdServer *statsd.Server, logTail *agentlogs.Tailer, buf *RingBuffer, log *slog.Logger) error {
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
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()

	conn.SetReadLimit(proto.MaxFrameBytes)
	var writeMu sync.Mutex
	send := func(frame proto.Frame) error {
		raw, err := proto.Encode(frame)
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
	if err := send(hello); err != nil {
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

	// Frames collected while disconnected replay before new samples.
	if err := replayBuffer(buf, send); err != nil {
		return err
	}
	log.Info("agent connected", "host", welcome.Name, "checksOnly", cfg.ChecksOnly, "region", cfg.Region)

	readErr := make(chan error, 1)
	// The reader owns server heartbeats and check dispatches.
	go func() {
		for {
			_ = conn.SetReadDeadline(time.Now().Add(max(45*time.Second, cfg.Interval*3)))
			_, data, err := conn.ReadMessage()
			if err != nil {
				readErr <- err
				return
			}
			frame, err := proto.Decode(data)
			if err != nil {
				readErr <- err
				return
			}
			switch frame.Type {
			case "heartbeat":
			case "check":
				if frame.Job == nil {
					continue
				}
				go runDispatchedCheck(ctx, cfg, frame.ID, *frame.Job, send)
			}
		}
	}()

	sampleTicker := time.NewTicker(cfg.Interval)
	defer sampleTicker.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readErr:
			return err
		case <-heartbeat.C:
			if err := send(proto.Frame{Type: "heartbeat"}); err != nil {
				return err
			}
		case <-sampleTicker.C:
			if collector != nil {
				sample := collector.Sample(ctx)
				frame := proto.Frame{Type: "metrics", Metrics: &sample}
				if err := send(frame); err != nil {
					buf.Push(frame)
					return err
				}
			}
			var forwarded []proto.MetricSample
			if statsdServer != nil {
				forwarded = append(forwarded, statsdServer.Drain(time.Now())...)
			}
			if !cfg.ChecksOnly && len(cfg.ScrapeTargets) > 0 {
				forwarded = append(forwarded, ScrapeLocalTargets(ctx, cfg.ScrapeTargets, cfg.Name, cfg.AllowPrivate)...)
			}
			if len(forwarded) > 0 {
				frame := proto.Frame{Type: "remote_write", Samples: forwarded}
				if err := send(frame); err != nil {
					buf.Push(frame)
					return err
				}
			}
			if logTail != nil {
				if entries := logTail.Poll(ctx); len(entries) > 0 {
					frame := proto.Frame{Type: "logs", Logs: entries}
					if err := send(frame); err != nil {
						buf.Push(frame)
						return err
					}
				}
			}
		}
	}
}

func runDispatchedCheck(ctx context.Context, cfg Config, id string, job proto.CheckJob, send func(proto.Frame) error) {
	monitor := store.Monitor{
		Type:            job.Type,
		Target:          job.Target,
		IntervalSeconds: job.Interval,
		TimeoutSeconds:  job.Timeout,
		Retries:         job.Retries,
		Config:          json.RawMessage(job.Config),
	}
	timeout := time.Duration(job.Timeout) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, time.Duration((1+job.Retries)*job.Timeout+5)*time.Second)
	defer cancel()
	deps := check.Deps{
		HTTPClient: safenet.HTTPClient(cfg.AllowPrivate, timeout),
		Dialer:     &safenet.Dialer{AllowPrivate: cfg.AllowPrivate, Timeout: timeout},
		Resolver:   cfg.DNSResolver,
	}
	outcome := check.Run(runCtx, monitor, deps)
	_ = send(proto.Frame{Type: "check_result", ID: id, Result: &outcome})
}
