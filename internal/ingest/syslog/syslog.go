// Package syslog implements an optional, fail-closed RFC 5424 and RFC 3164
// syslog listener (UDP, TCP, and optional TLS/mTLS) writing into crowsnest logs.
package syslog

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

const maxMessageBytes = 64 << 10

// Config controls the optional syslog receiver. At least one Allowlist CIDR or
// IP must be supplied whenever UDPAddr or TCPAddr is configured.
type Config struct {
	UDPAddr     string
	TCPAddr     string
	Allowlist   []string
	ProjectID   string
	WorkspaceID string
	TLSCertFile string
	TLSKeyFile  string
	TLSCAFile   string
	Sink        func(context.Context, telemetry.LogRecord) error
	Log         *slog.Logger
}

// Server owns active UDP/TCP syslog sockets.
type Server struct {
	cfg      Config
	prefixes []netip.Prefix
	udpConn  *net.UDPConn
	tcpLn    net.Listener
	wg       sync.WaitGroup
}

// ParseAllowlist parses comma-separated IP addresses or CIDRs.
func ParseAllowlist(items []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("invalid syslog allowlist CIDR %q: %w", s, err)
			}
			out = append(out, p.Masked())
		} else {
			addr, err := netip.ParseAddr(s)
			if err != nil {
				return nil, fmt.Errorf("invalid syslog allowlist IP %q: %w", s, err)
			}
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return out, nil
}

// Start opens the configured syslog listeners and returns immediately. Call
// ctx cancellation to stop listeners cleanly.
func Start(ctx context.Context, cfg Config) (*Server, error) {
	cfg.UDPAddr = strings.TrimSpace(cfg.UDPAddr)
	cfg.TCPAddr = strings.TrimSpace(cfg.TCPAddr)
	if cfg.UDPAddr == "" && cfg.TCPAddr == "" {
		return nil, nil
	}
	prefixes, err := ParseAllowlist(cfg.Allowlist)
	if err != nil {
		return nil, err
	}
	if len(prefixes) == 0 {
		return nil, errors.New("syslog listener requires a non-empty CROWSNEST_SYSLOG_ALLOWLIST")
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.ProjectID == "" {
		cfg.ProjectID = "proj_default"
	}
	s := &Server{cfg: cfg, prefixes: prefixes}
	if cfg.UDPAddr != "" {
		addr, err := net.ResolveUDPAddr("udp", cfg.UDPAddr)
		if err != nil {
			return nil, fmt.Errorf("resolve syslog UDP addr: %w", err)
		}
		conn, err := net.ListenUDP("udp", addr)
		if err != nil {
			return nil, fmt.Errorf("listen syslog UDP: %w", err)
		}
		s.udpConn = conn
		s.wg.Add(1)
		go s.serveUDP(ctx)
	}
	if cfg.TCPAddr != "" {
		var ln net.Listener
		if cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" {
			tlsCfg, err := buildTLSConfig(cfg.TLSCertFile, cfg.TLSKeyFile, cfg.TLSCAFile)
			if err != nil {
				if s.udpConn != nil {
					_ = s.udpConn.Close()
				}
				return nil, err
			}
			ln, err = tls.Listen("tcp", cfg.TCPAddr, tlsCfg)
			if err != nil {
				if s.udpConn != nil {
					_ = s.udpConn.Close()
				}
				return nil, fmt.Errorf("listen syslog TLS: %w", err)
			}
		} else {
			ln, err = net.Listen("tcp", cfg.TCPAddr)
			if err != nil {
				if s.udpConn != nil {
					_ = s.udpConn.Close()
				}
				return nil, fmt.Errorf("listen syslog TCP: %w", err)
			}
		}
		s.tcpLn = ln
		s.wg.Add(1)
		go s.serveTCP(ctx)
	}
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	return s, nil
}

// Close closes listeners and waits for active goroutines to return.
func (s *Server) Close() {
	if s == nil {
		return
	}
	if s.udpConn != nil {
		_ = s.udpConn.Close()
	}
	if s.tcpLn != nil {
		_ = s.tcpLn.Close()
	}
	s.wg.Wait()
}

// AddrUDP returns the bound UDP address, or empty if disabled.
func (s *Server) AddrUDP() string {
	if s == nil || s.udpConn == nil {
		return ""
	}
	return s.udpConn.LocalAddr().String()
}

// AddrTCP returns the bound TCP address, or empty if disabled.
func (s *Server) AddrTCP() string {
	if s == nil || s.tcpLn == nil {
		return ""
	}
	return s.tcpLn.Addr().String()
}

func (s *Server) allowed(remote net.Addr) bool {
	if remote == nil {
		return false
	}
	host := ""
	switch a := remote.(type) {
	case *net.UDPAddr:
		host = a.IP.String()
	case *net.TCPAddr:
		host = a.IP.String()
	default:
		h, _, err := net.SplitHostPort(remote.String())
		if err != nil {
			return false
		}
		host = h
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, p := range s.prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) serveUDP(ctx context.Context) {
	defer s.wg.Done()
	buf := make([]byte, maxMessageBytes)
	for {
		n, addr, err := s.udpConn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !s.allowed(addr) {
			continue
		}
		line := strings.TrimSpace(string(buf[:n]))
		if line == "" {
			continue
		}
		rec := ParseMessage(line, s.cfg.ProjectID, s.cfg.WorkspaceID, addr.IP.String(), time.Now().UTC())
		if s.cfg.Sink != nil {
			if err := s.cfg.Sink(ctx, rec); err != nil {
				s.cfg.Log.Warn("syslog sink failed", "error", err)
			}
		}
	}
}

func (s *Server) serveTCP(ctx context.Context) {
	defer s.wg.Done()
	for {
		conn, err := s.tcpLn.Accept()
		if err != nil {
			return
		}
		if !s.allowed(conn.RemoteAddr()) {
			_ = conn.Close()
			continue
		}
		s.wg.Add(1)
		go func(c net.Conn) {
			defer s.wg.Done()
			defer c.Close()
			s.handleTCPConn(ctx, c)
		}(conn)
	}
}

func (s *Server) handleTCPConn(ctx context.Context, c net.Conn) {
	remoteHost, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	br := bufio.NewReaderSize(c, 8192)
	for {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		peek, err := br.Peek(1)
		if err != nil {
			return
		}
		var line string
		if peek[0] >= '0' && peek[0] <= '9' {
			// RFC 6587 octet-counting frame: "<len> <message>".
			lenStr, err := br.ReadString(' ')
			if err != nil {
				return
			}
			n, err := strconv.Atoi(strings.TrimSpace(lenStr))
			if err != nil || n <= 0 || n > maxMessageBytes {
				return
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(br, buf); err != nil {
				return
			}
			line = string(buf)
		} else {
			l, err := br.ReadString('\n')
			if err != nil && len(l) == 0 {
				return
			}
			line = strings.TrimRight(l, "\r\n")
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rec := ParseMessage(line, s.cfg.ProjectID, s.cfg.WorkspaceID, remoteHost, time.Now().UTC())
		if s.cfg.Sink != nil {
			if err := s.cfg.Sink(ctx, rec); err != nil {
				s.cfg.Log.Warn("syslog sink failed", "error", err)
			}
		}
	}
}

func buildTLSConfig(certFile, keyFile, caFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load syslog TLS cert/key: %w", err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caFile) != "" {
		pemBytes, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read syslog TLS CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, errors.New("syslog TLS CA file contains no valid certificates")
		}
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return cfg, nil
}

// ParseMessage parses RFC 5424 and RFC 3164 syslog lines into a LogRecord.
func ParseMessage(line, projectID, workspaceID, remoteIP string, fallback time.Time) telemetry.LogRecord {
	pri := 14 // user.info default
	rest := strings.TrimSpace(line)
	if strings.HasPrefix(rest, "<") {
		if end := strings.IndexByte(rest, '>'); end > 1 && end <= 5 {
			if parsed, err := strconv.Atoi(rest[1:end]); err == nil && parsed >= 0 && parsed <= 191 {
				pri = parsed
				rest = rest[end+1:]
			}
		}
	}
	sev := pri % 8
	sevText, sevNum := syslogSeverity(sev)
	facility := pri / 8

	ts := fallback
	host := remoteIP
	app := "syslog"
	msg := rest

	// RFC 5424 starts with version digit followed by space ("1 2026-...").
	if len(rest) > 2 && rest[0] == '1' && rest[1] == ' ' {
		fields := strings.SplitN(rest[2:], " ", 6)
		if len(fields) >= 5 {
			if t, err := time.Parse(time.RFC3339Nano, fields[0]); err == nil {
				ts = t.UTC()
			}
			if fields[1] != "-" && fields[1] != "" {
				host = fields[1]
			}
			if fields[2] != "-" && fields[2] != "" {
				app = fields[2]
			}
			if len(fields) == 6 {
				// Strip optional structured data "-" or "[...]".
				msgPart := strings.TrimSpace(fields[5])
				if strings.HasPrefix(msgPart, "- ") {
					msg = msgPart[2:]
				} else if strings.HasPrefix(msgPart, "[") {
					if idx := strings.Index(msgPart, "] "); idx > 0 {
						msg = msgPart[idx+2:]
					} else {
						msg = msgPart
					}
				} else {
					msg = msgPart
				}
			}
		}
	} else if len(rest) >= 16 {
		// RFC 3164: "Mmm dd hh:mm:ss host tag: message".
		if t, err := time.Parse("Jan _2 15:04:05", rest[:15]); err == nil {
			ts = time.Date(fallback.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
			after := strings.TrimSpace(rest[15:])
			parts := strings.SplitN(after, " ", 3)
			if len(parts) >= 2 {
				host = parts[0]
				tag := strings.TrimSuffix(parts[1], ":")
				if i := strings.IndexByte(tag, '['); i > 0 {
					tag = tag[:i]
				}
				if tag != "" {
					app = tag
				}
				if len(parts) == 3 {
					msg = parts[2]
				} else {
					msg = ""
				}
			}
		}
	}
	resAttrs := map[string]string{
		"service.name":     app,
		"host.name":        host,
		"crowsnest.source": "syslog",
	}
	logAttrs := map[string]string{
		"crowsnest.source": "syslog",
		"syslog.facility":  strconv.Itoa(facility),
		"syslog.severity":  strconv.Itoa(sev),
		"syslog.remote_ip": remoteIP,
	}
	return telemetry.LogRecord{
		Timestamp:          ts,
		SeverityText:       sevText,
		SeverityNumber:     sevNum,
		ServiceName:        app,
		Body:               msg,
		ResourceAttributes: resAttrs,
		ScopeName:          "syslog",
		LogAttributes:      logAttrs,
		ProjectID:          projectID,
		WorkspaceID:        workspaceID,
	}
}

func syslogSeverity(sev int) (string, int32) {
	switch sev {
	case 0, 1, 2:
		return "FATAL", 21
	case 3:
		return "ERROR", 17
	case 4:
		return "WARN", 13
	case 5, 6:
		return "INFO", 9
	default:
		return "DEBUG", 5
	}
}
