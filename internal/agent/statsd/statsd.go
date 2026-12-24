// Ported from DataDog/datadog-agent comp/dogstatsd (Apache-2.0, Datadog, Inc.).
// Package statsd implements a lightweight UDP DogStatsD / StatsD listener that
// parses counters, gauges, timers, histograms, distributions, and sets into
// Prometheus-compatible metric samples for forwarding by crowsnest agent.
package statsd

import (
	"context"
	"math"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

var invalidLabelRE = regexp.MustCompile(`[^a-zA-Z0-9_]`)

type Metric struct {
	Name   string
	Type   string
	Value  float64
	Rate   float64
	Labels map[string]string
}

func sanitizeName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, ".", "_")
	s = strings.ReplaceAll(s, "-", "_")
	s = invalidLabelRE.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return "statsd_metric"
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "m_" + s
	}
	return s
}

// ParseLine decodes one StatsD or DogStatsD datagram line.
func ParseLine(line string) (Metric, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Metric{}, false
	}
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return Metric{}, false
	}
	name := sanitizeName(line[:colon])
	rest := line[colon+1:]
	parts := strings.Split(rest, "|")
	if len(parts) < 2 {
		return Metric{}, false
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return Metric{}, false
	}
	typ := strings.TrimSpace(parts[1])
	switch typ {
	case "c", "g", "ms", "h", "d", "s":
	default:
		return Metric{}, false
	}
	rate := 1.0
	labels := map[string]string{}
	for _, extra := range parts[2:] {
		extra = strings.TrimSpace(extra)
		if strings.HasPrefix(extra, "@") {
			if r, err := strconv.ParseFloat(extra[1:], 64); err == nil && r > 0 && r <= 1 {
				rate = r
			}
		} else if strings.HasPrefix(extra, "#") {
			for _, tag := range strings.Split(extra[1:], ",") {
				tag = strings.TrimSpace(tag)
				if tag == "" {
					continue
				}
				if k, v, ok := strings.Cut(tag, ":"); ok {
					labels[sanitizeName(k)] = strings.TrimSpace(v)
				} else {
					labels[sanitizeName(tag)] = "true"
				}
			}
		}
	}
	return Metric{Name: name, Type: typ, Value: val, Rate: rate, Labels: labels}, true
}

func seriesKey(name string, labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(name)
	for _, k := range keys {
		b.WriteByte(0)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
	}
	return b.String()
}

type agg struct {
	name   string
	labels map[string]string
	value  float64
	count  int
	typ    string
}

type Server struct {
	Addr string
	Host string

	mu    sync.Mutex
	items map[string]*agg
}

func New(addr, host string) *Server {
	return &Server{Addr: addr, Host: host, items: map[string]*agg{}}
}

func (s *Server) IngestPacket(pkt []byte) int {
	n := 0
	for _, line := range strings.Split(string(pkt), "\n") {
		m, ok := ParseLine(line)
		if !ok {
			continue
		}
		s.add(m)
		n++
	}
	return n
}

func (s *Server) add(m Metric) {
	k := m.Type + ":" + seriesKey(m.Name, m.Labels)
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.items[k]
	if !ok {
		lbls := make(map[string]string, len(m.Labels)+1)
		for lk, lv := range m.Labels {
			lbls[lk] = lv
		}
		if s.Host != "" && lbls["host"] == "" {
			lbls["host"] = s.Host
		}
		a = &agg{name: m.Name, labels: lbls, typ: m.Type}
		s.items[k] = a
	}
	switch m.Type {
	case "c":
		a.value += m.Value / m.Rate
		a.count++
	case "g":
		a.value = m.Value
		a.count = 1
	case "ms", "h", "d":
		a.value += m.Value
		a.count++
	case "s":
		a.value = m.Value
		a.count++
	}
}

func (s *Server) Drain(now time.Time) []proto.MetricSample {
	s.mu.Lock()
	items := s.items
	s.items = map[string]*agg{}
	s.mu.Unlock()
	if len(items) == 0 {
		return nil
	}
	ts := now.UnixMilli()
	out := make([]proto.MetricSample, 0, len(items))
	for _, a := range items {
		val := a.value
		if (a.typ == "ms" || a.typ == "h" || a.typ == "d") && a.count > 0 {
			val = a.value / float64(a.count)
		}
		lbls := make([]proto.MetricLabel, 0, len(a.labels)+1)
		lbls = append(lbls, proto.MetricLabel{Name: "__name__", Value: a.name})
		keys := make([]string, 0, len(a.labels))
		for k := range a.labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lbls = append(lbls, proto.MetricLabel{Name: k, Value: a.labels[k]})
		}
		out = append(out, proto.MetricSample{Labels: lbls, TimestampMS: ts, Value: val})
	}
	return out
}

func (s *Server) Run(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", s.Addr)
	if err != nil {
		return err
	}
	defer pc.Close()
	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()
	buf := make([]byte, 64*1024)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		s.IngestPacket(buf[:n])
	}
}
