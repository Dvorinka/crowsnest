package probe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/safenet"
)

type Config struct {
	Server, Token, Name, Region, DNSResolver string
	AllowPrivate                             bool
}

func Run(ctx context.Context, cfg Config, log *slog.Logger) error {
	if len(cfg.Token) < 32 || !ValidLabel(cfg.Name) || !ValidLabel(cfg.Region) {
		return errors.New("set a probe token of at least 32 characters and valid probe name and region labels")
	}
	u, err := endpoint(cfg.Server)
	if err != nil {
		return err
	}
	for ctx.Err() == nil {
		err := runSession(ctx, u, cfg, log)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errUnauthorized) {
			return err
		}
		log.Warn("probe disconnected, retrying in 5 seconds", "error", err)
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func endpoint(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("set CROWSNEST_PROBE_SERVER to the server origin")
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		addr, err := netip.ParseAddr(u.Hostname())
		if !strings.EqualFold(u.Hostname(), "localhost") && (err != nil || !addr.IsLoopback()) {
			return "", errors.New("remote probe connections require HTTPS")
		}
		u.Scheme = "ws"
	default:
		return "", errors.New("set CROWSNEST_PROBE_SERVER to the server origin")
	}
	if strings.Trim(u.Path, "/") != "" {
		return "", errors.New("probe server URL must be an origin without a path")
	}
	u.Path, u.RawPath = ConnectPath, ""
	return u.String(), nil
}

var errUnauthorized = errors.New("probe token was rejected by the server")

func runSession(parent context.Context, target string, cfg Config, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, NetDialContext: (&net.Dialer{}).DialContext}
	conn, response, err := dialer.DialContext(ctx, target, http.Header{"Authorization": {"Bearer " + cfg.Token}})
	if response != nil {
		_ = response.Body.Close()
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return errUnauthorized
		}
	}
	if err != nil {
		return fmt.Errorf("connect probe: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	conn.SetReadLimit(MessageLimit)
	write := func(msg Message) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(msg)
	}
	if err := write(Message{Type: "hello", ID: cfg.Name, Region: cfg.Region}); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var welcome Message
	if err := conn.ReadJSON(&welcome); err != nil {
		return err
	}
	if welcome.Type != "welcome" || welcome.ID != cfg.Name {
		return errors.New("invalid probe welcome")
	}
	_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
	log.Info("probe connected", "name", cfg.Name, "region", cfg.Region)

	incoming := make(chan Message, Concurrency)
	readError := make(chan error, 1)
	go func() {
		for {
			var msg Message
			if err := conn.ReadJSON(&msg); err != nil {
				readError <- err
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
			if msg.Type == "heartbeat" {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case incoming <- msg:
			}
		}
	}()
	output := make(chan Message, Concurrency)
	jobs := make(chan Message, Concurrency)
	deps := check.Deps{
		HTTPClient: safenet.HTTPClient(cfg.AllowPrivate, 120*time.Second),
		Dialer:     &safenet.Dialer{AllowPrivate: cfg.AllowPrivate},
		Resolver:   cfg.DNSResolver,
	}
	for range Concurrency {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case msg := <-jobs:
					budget, stop := context.WithTimeout(ctx, msg.Job.Deadline())
					out, err := check.RunWithRetries(budget, msg.Job.Monitor(), deps)
					stop()
					if err != nil {
						out = check.Outcome{Status: "down", Error: err.Error()}
					}
					select {
					case <-ctx.Done():
						return
					case output <- Message{Type: "result", ID: msg.ID, Result: &out}:
					}
				}
			}
		}()
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readError:
			return err
		case <-heartbeat.C:
			if err := write(Message{Type: "heartbeat"}); err != nil {
				return err
			}
		case msg := <-incoming:
			if msg.Type != "check" || msg.Job == nil || msg.ID == "" ||
				msg.Job.Timeout < 1 || msg.Job.Timeout > 120 || msg.Job.Retries < 0 || msg.Job.Retries > 10 {
				return errors.New("invalid probe job")
			}
			select {
			case jobs <- msg:
			default:
				return errors.New("probe received too many jobs")
			}
		case msg := <-output:
			if err := write(msg); err != nil {
				return err
			}
		}
	}
}
