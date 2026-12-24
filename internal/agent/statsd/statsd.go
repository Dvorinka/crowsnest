// Package statsd runs a UDP listener for the DogStatsD wire format and turns
// parsed metric lines into Prometheus-style samples for the host agent.
package statsd

import (
	"context"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

// Metric is one accepted DogStatsD datagram line.
type Metric struct {
	Name   string
	Type   string
	Value  float64
	Rate   float64
	Labels map[string]string
}

// canonicalIdentifier maps a metric or tag key to a Prometheus-safe label name.
func canonicalIdentifier(raw string) string {
	mapped := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r
		case r >= 'A' && r <= 'Z':
			return r
		case r >= '0' && r <= '9':
			return r
		case r == '_':
			return r
		default:
			return '_'
		}
	}, strings.TrimSpace(raw))
	mapped = strings.Trim(mapped, "_")
	if mapped == "" {
		return "statsd_metric"
	}
	if mapped[0] >= '0' && mapped[0] <= '9' {
		return "m_" + mapped
	}
	return mapped
}

// ParseLine decodes a single StatsD or DogStatsD line. It reports false for
// empty, truncated, non-numeric, or unsupported metric lines.
func ParseLine(line string) (Metric, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Metric{}, false
	}
	rawName, payload, found := strings.Cut(line, ":")
	if !found || rawName == "" {
		return Metric{}, false
	}
	fields := strings.Split(payload, "|")
	if len(fields) < 2 {
		return Metric{}, false
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return Metric{}, false
	}
	kind := strings.TrimSpace(fields[1])
	switch kind {
	case "c", "g", "ms", "h", "d", "s":
	default:
		return Metric{}, false
	}
	parsed := Metric{
		Name:   canonicalIdentifier(rawName),
		Type:   kind,
		Value:  value,
		Rate:   1,
		Labels: make(map[string]string),
	}
	for _, modifier := range fields[2:] {
		modifier = strings.TrimSpace(modifier)
		switch {
		case strings.HasPrefix(modifier, "@"):
			sampleRate, parseErr := strconv.ParseFloat(modifier[1:], 64)
			if parseErr == nil && sampleRate > 0 && sampleRate <= 1 {
				parsed.Rate = sampleRate
			}
		case strings.HasPrefix(modifier, "#"):
			for _, rawTag := range strings.Split(modifier[1:], ",") {
				tag := strings.TrimSpace(rawTag)
				if tag == "" {
					continue
				}
				key, tagValue, hasValue := strings.Cut(tag, ":")
				if !hasValue {
					parsed.Labels[canonicalIdentifier(tag)] = "true"
					continue
				}
				parsed.Labels[canonicalIdentifier(key)] = strings.TrimSpace(tagValue)
			}
		}
	}
	return parsed, true
}

func fingerprint(name string, labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(name)
	for _, key := range keys {
		b.WriteByte(0)
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(labels[key])
	}
	return b.String()
}

type series struct {
	name    string
	labels  map[string]string
	total   float64
	samples int
	kind    string
}

// Server aggregates metrics received on a UDP socket until Drain is called.
type Server struct {
	Addr string
	Host string

	mu     sync.Mutex
	series map[string]*series
}

// New constructs a Server bound to addr. A non-empty host is attached as the
// default host label for every series that does not already provide one.
func New(addr, host string) *Server {
	return &Server{Addr: addr, Host: host, series: make(map[string]*series)}
}

// IngestPacket parses every newline-delimited metric in packet, aggregates the
// valid lines, and returns how many lines were accepted.
func (s *Server) IngestPacket(packet []byte) int {
	accepted := 0
	for _, line := range strings.Split(string(packet), "\n") {
		metric, ok := ParseLine(line)
		if !ok {
			continue
		}
		s.record(metric)
		accepted++
	}
	return accepted
}

func (s *Server) record(metric Metric) {
	id := metric.Type + ":" + fingerprint(metric.Name, metric.Labels)
	s.mu.Lock()
	defer s.mu.Unlock()
	st, found := s.series[id]
	if !found {
		labels := make(map[string]string, len(metric.Labels)+1)
		for key, value := range metric.Labels {
			labels[key] = value
		}
		if s.Host != "" && labels["host"] == "" {
			labels["host"] = s.Host
		}
		st = &series{name: metric.Name, labels: labels, kind: metric.Type}
		s.series[id] = st
	}
	switch metric.Type {
	case "c":
		st.total += metric.Value / metric.Rate
		st.samples++
	case "g":
		st.total = metric.Value
		st.samples = 1
	case "ms", "h", "d":
		st.total += metric.Value
		st.samples++
	case "s":
		st.total = metric.Value
		st.samples++
	}
}

// Drain returns one sample per aggregated series stamped with now and resets
// the server's accumulator.
func (s *Server) Drain(now time.Time) []proto.MetricSample {
	s.mu.Lock()
	pending := s.series
	s.series = make(map[string]*series)
	s.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	stamp := now.UnixMilli()
	result := make([]proto.MetricSample, 0, len(pending))
	for _, st := range pending {
		value := st.total
		if (st.kind == "ms" || st.kind == "h" || st.kind == "d") && st.samples > 0 {
			value /= float64(st.samples)
		}
		labels := make([]proto.MetricLabel, 0, len(st.labels)+1)
		labels = append(labels, proto.MetricLabel{Name: "__name__", Value: st.name})
		keys := make([]string, 0, len(st.labels))
		for key := range st.labels {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			labels = append(labels, proto.MetricLabel{Name: key, Value: st.labels[key]})
		}
		result = append(result, proto.MetricSample{Labels: labels, TimestampMS: stamp, Value: value})
	}
	return result
}

// Run listens for UDP packets on Addr until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	conn, err := net.ListenPacket("udp", s.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	idle := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-idle:
		}
	}()
	defer close(idle)
	buf := make([]byte, 64*1024)
	for {
		n, _, readErr := conn.ReadFrom(buf)
		if readErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		s.IngestPacket(buf[:n])
	}
}
