// Package logs tails files (with rotation/copytruncate/multiline checkpointing),
// Docker container logs over the Unix socket, and journald cursors for the
// crowsnest host agent.
package logs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

// FileState stores the durable byte offset and file identity (device+inode) so
// rotation, copytruncate and restarts neither lose nor duplicate lines.
type FileState struct {
	Dev    uint64 `json:"dev"`
	Inode  uint64 `json:"inode"`
	Offset int64  `json:"offset"`
}

// State is persisted atomically as JSON between polls.
type State struct {
	Files          map[string]FileState `json:"files"`
	DockerSince    map[string]string    `json:"dockerSince"`
	JournaldCursor string               `json:"journaldCursor"`
}

// Config configures the optional agent log tailer.
type Config struct {
	FileGlobs    []string
	StatePath    string
	DockerSocket string
	DockerLogs   bool
	Journald     bool
	HostName     string
	MaxPerPoll   int
}

// Tailer polls configured log sources and tracks durable checkpoints.
type Tailer struct {
	cfg   Config
	mu    sync.Mutex
	state State
}

// New creates a Tailer and loads any existing checkpoint from StatePath.
func New(cfg Config) *Tailer {
	if cfg.MaxPerPoll <= 0 || cfg.MaxPerPoll > 1000 {
		cfg.MaxPerPoll = 250
	}
	t := &Tailer{
		cfg: cfg,
		state: State{
			Files:       map[string]FileState{},
			DockerSince: map[string]string{},
		},
	}
	t.loadState()
	return t
}

func (t *Tailer) Enabled() bool {
	return len(t.cfg.FileGlobs) > 0 || (t.cfg.DockerLogs && t.cfg.DockerSocket != "") || t.cfg.Journald
}

func (t *Tailer) loadState() {
	if t.cfg.StatePath == "" {
		return
	}
	raw, err := os.ReadFile(t.cfg.StatePath)
	if err != nil {
		return
	}
	var st State
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	if st.Files == nil {
		st.Files = map[string]FileState{}
	}
	if st.DockerSince == nil {
		st.DockerSince = map[string]string{}
	}
	t.state = st
}

func (t *Tailer) saveStateLocked() error {
	if t.cfg.StatePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(t.cfg.StatePath), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(t.state)
	if err != nil {
		return err
	}
	tmp := t.cfg.StatePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, t.cfg.StatePath)
}

// Poll reads new log entries from all enabled sources without advancing the
// checkpoint past incomplete trailing lines.
func (t *Tailer) Poll(ctx context.Context) []proto.LogEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []proto.LogEntry
	for _, glob := range t.cfg.FileGlobs {
		if len(out) >= t.cfg.MaxPerPoll {
			break
		}
		matches, err := filepath.Glob(glob)
		if err != nil {
			continue
		}
		for _, path := range matches {
			if len(out) >= t.cfg.MaxPerPoll {
				break
			}
			entries := t.readFile(path, t.cfg.MaxPerPoll-len(out))
			out = append(out, entries...)
		}
	}
	if t.cfg.DockerLogs && t.cfg.DockerSocket != "" && len(out) < t.cfg.MaxPerPoll {
		out = append(out, t.readDocker(ctx, t.cfg.MaxPerPoll-len(out))...)
	}
	if t.cfg.Journald && len(out) < t.cfg.MaxPerPoll {
		out = append(out, t.readJournald(ctx, t.cfg.MaxPerPoll-len(out))...)
	}
	_ = t.saveStateLocked()
	return out
}

func (t *Tailer) readFile(path string, max int) []proto.LogEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil
	}
	var dev, inode uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		dev = uint64(st.Dev)
		inode = uint64(st.Ino)
	}
	prev := t.state.Files[path]
	offset := prev.Offset
	// Reset offset if rotated (different inode/dev) or truncated (copytruncate).
	if prev.Inode != 0 && (prev.Inode != inode || prev.Dev != dev || info.Size() < prev.Offset) {
		offset = 0
	}
	if offset >= info.Size() {
		t.state.Files[path] = FileState{Dev: dev, Inode: inode, Offset: offset}
		return nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	br := bufio.NewReader(f)
	var out []proto.LogEntry
	consumed := offset
	service := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	nowNS := time.Now().UTC().UnixNano()
	for len(out) < max {
		line, err := br.ReadString('\n')
		if len(line) == 0 {
			break
		}
		if !strings.HasSuffix(line, "\n") {
			// Leave partial trailing line for the next poll.
			break
		}
		consumed += int64(len(line))
		text := strings.TrimRight(line, "\r\n")
		if text == "" {
			continue
		}
		// Fold indented continuation lines into the previous multiline entry.
		if len(out) > 0 && (text[0] == ' ' || text[0] == '\t') {
			out[len(out)-1].Body += "\n" + text
			continue
		}
		out = append(out, proto.LogEntry{
			TimestampNS: nowNS,
			Service:     service,
			Severity:    inferSeverity(text),
			Body:        text,
			Source:      "file",
			Path:        path,
		})
		if err != nil {
			break
		}
	}
	t.state.Files[path] = FileState{Dev: dev, Inode: inode, Offset: consumed}
	return out
}

func (t *Tailer) dockerHTTPClient() *http.Client {
	sock := t.cfg.DockerSocket
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sock)
			},
		},
	}
}

func (t *Tailer) readDocker(ctx context.Context, max int) []proto.LogEntry {
	client := t.dockerHTTPClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var containers []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&containers); err != nil {
		return nil
	}
	var out []proto.LogEntry
	for _, c := range containers {
		if len(out) >= max || c.ID == "" {
			break
		}
		name := c.ID[:min(12, len(c.ID))]
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		since := t.state.DockerSince[c.ID]
		u := "http://docker/containers/" + url.PathEscape(c.ID) + "/logs?stdout=1&stderr=1&timestamps=1&tail=200"
		if since != "" {
			u += "&since=" + url.QueryEscape(since)
		}
		lreq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		lresp, err := client.Do(lreq)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(lresp.Body, 4<<20))
		lresp.Body.Close()
		if lresp.StatusCode != http.StatusOK || len(raw) == 0 {
			continue
		}
		lastTS := since
		for _, line := range decodeDockerStream(raw) {
			if len(out) >= max {
				break
			}
			tsStr, msg, ok := strings.Cut(line, " ")
			if !ok {
				msg = line
				tsStr = time.Now().UTC().Format(time.RFC3339Nano)
			}
			// Avoid re-emitting the exact boundary timestamp from previous poll.
			if since != "" && tsStr == since {
				continue
			}
			ts := time.Now().UTC()
			if parsed, err := time.Parse(time.RFC3339Nano, tsStr); err == nil {
				ts = parsed.UTC()
				lastTS = tsStr
			}
			out = append(out, proto.LogEntry{
				TimestampNS: ts.UnixNano(),
				Service:     name,
				Container:   name,
				Severity:    inferSeverity(msg),
				Body:        msg,
				Source:      "docker",
			})
		}
		if lastTS != "" {
			t.state.DockerSince[c.ID] = lastTS
		}
	}
	return out
}

// decodeDockerStream handles both 8-byte multiplexed Docker stream frames and
// raw TTY newline-delimited logs.
func decodeDockerStream(raw []byte) []string {
	var lines []string
	if len(raw) >= 8 && (raw[0] == 1 || raw[0] == 2) && raw[1] == 0 && raw[2] == 0 && raw[3] == 0 {
		for len(raw) >= 8 {
			size := int(binary.BigEndian.Uint32(raw[4:8]))
			raw = raw[8:]
			if size <= 0 || size > len(raw) {
				break
			}
			chunk := strings.TrimRight(string(raw[:size]), "\r\n")
			for _, l := range strings.Split(chunk, "\n") {
				if l != "" {
					lines = append(lines, l)
				}
			}
			raw = raw[size:]
		}
		return lines
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		if l := sc.Text(); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func (t *Tailer) readJournald(ctx context.Context, max int) []proto.LogEntry {
	args := []string{"--output=json", "--no-pager", "-n", strconv.Itoa(max)}
	if t.state.JournaldCursor != "" {
		args = append(args, "--after-cursor="+t.state.JournaldCursor)
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	raw, err := cmd.Output()
	if err != nil {
		return nil
	}
	var out []proto.LogEntry
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() && len(out) < max {
		var row map[string]any
		if json.Unmarshal(sc.Bytes(), &row) != nil {
			continue
		}
		if cur, ok := row["__CURSOR"].(string); ok && cur != "" {
			t.state.JournaldCursor = cur
		}
		msg, _ := row["MESSAGE"].(string)
		if msg == "" {
			continue
		}
		unit, _ := row["_SYSTEMD_UNIT"].(string)
		if unit == "" {
			unit, _ = row["SYSLOG_IDENTIFIER"].(string)
		}
		if unit == "" {
			unit = "journald"
		}
		tsNS := time.Now().UTC().UnixNano()
		if rawUS, ok := row["__REALTIME_TIMESTAMP"].(string); ok {
			if us, err := strconv.ParseInt(rawUS, 10, 64); err == nil && us > 0 {
				tsNS = us * 1000
			}
		}
		sev := inferSeverity(msg)
		if prioStr, ok := row["PRIORITY"].(string); ok {
			if p, err := strconv.Atoi(prioStr); err == nil {
				switch {
				case p <= 2:
					sev = "FATAL"
				case p == 3:
					sev = "ERROR"
				case p == 4:
					sev = "WARN"
				case p <= 6:
					sev = "INFO"
				default:
					sev = "DEBUG"
				}
			}
		}
		out = append(out, proto.LogEntry{
			TimestampNS: tsNS,
			Service:     unit,
			Severity:    sev,
			Body:        msg,
			Source:      "journald",
		})
	}
	return out
}

func inferSeverity(msg string) string {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "fatal") || strings.Contains(low, "panic"):
		return "FATAL"
	case strings.Contains(low, "error") || strings.Contains(low, "err="):
		return "ERROR"
	case strings.Contains(low, "warn"):
		return "WARN"
	case strings.Contains(low, "debug"):
		return "DEBUG"
	default:
		return "INFO"
	}
}
