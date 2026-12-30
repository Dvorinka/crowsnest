// Package validate holds input rules shared by the HTTP API and config files.
package validate

import (
	"encoding/json"
	"errors"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/probe"
)

func Tags(tags []string) ([]string, bool) {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || utf8.RuneCountInString(tag) > 40 || strings.ContainsAny(tag, ",;") {
			return nil, false
		}
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out, true
}

func Thresholds(v []int32) bool {
	if len(v) == 0 || len(v) > 10 {
		return false
	}
	for _, n := range v {
		if n < 0 || n > 365 {
			return false
		}
	}
	return true
}

func MonitorType(t string) bool {
	switch t {
	case "http", "keyword", "json", "tcp", "ping", "dns", "tls", "push", "websocket", "smtp", "postgres", "mysql", "redis", "grpc", "mqtt", "ntp", "snmp", "browser":
		return true
	default:
		return false
	}
}

// MonitorConfig validates type-specific config fields against the target.
func MonitorConfig(typ, target string, raw json.RawMessage) error {
	var cfg struct {
		Community string `json:"community"`
		OID       string `json:"oid"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	if typ == "snmp" && !check.ValidSNMPParams(target, cfg.Community, cfg.OID) {
		return errors.New("SNMP monitors need a numeric OID (target path or config.oid)")
	}
	return nil
}

func MonitorTarget(typ, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || utf8.RuneCountInString(target) > 2048 || strings.ContainsAny(target, "\r\n") {
		return false
	}
	switch typ {
	case "http", "keyword", "json", "browser":
		u, err := url.Parse(target)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
	case "ntp":
		return check.ValidNTPTarget(target)
	case "snmp":
		return check.ValidSNMPTarget(target)
	case "postgres", "mysql", "redis", "mqtt":
		return check.ValidProfileName(target)
	case "grpc":
		return check.ValidGRPCTarget(target)
	case "websocket":
		u, err := url.Parse(target)
		return err == nil && (u.Scheme == "ws" || u.Scheme == "wss") && u.Hostname() != "" && u.User == nil && u.Fragment == ""
	case "smtp":
		if strings.ContainsAny(target, " /?#@\t") {
			return false
		}
		if host, rawPort, err := net.SplitHostPort(target); err == nil {
			port, err := strconv.Atoi(rawPort)
			return host != "" && err == nil && port > 0 && port <= 65535
		}
		if strings.ContainsAny(target, ":[]") {
			_, err := netip.ParseAddr(strings.Trim(target, "[]"))
			return err == nil
		}
		return true
	case "push":
		return true
	default:
		return !strings.ContainsAny(target, " \t")
	}
}

var (
	ErrRegionLabels = errors.New("use distinct region labels using lowercase letters, digits and hyphens")
	ErrLocalQuorum  = errors.New("local checks use a quorum of one")
	ErrRegionQuorum = errors.New("use up to 16 regions for a non-push monitor and quorum settings within that count")
)

func Regions(monitorType string, regions []string, minRegions, required int) (string, error) {
	seen := make(map[string]bool, len(regions))
	for _, region := range regions {
		if !probe.ValidLabel(region) || seen[region] {
			return "", ErrRegionLabels
		}
		seen[region] = true
	}
	if len(regions) == 0 {
		if minRegions == 1 && required == 1 {
			return "", nil
		}
		return "", ErrLocalQuorum
	}
	if monitorType == "push" || len(regions) > 16 || minRegions < 1 || minRegions > len(regions) || required < 1 || required > len(regions) {
		return "", ErrRegionQuorum
	}
	regions = slices.Clone(regions)
	slices.Sort(regions)
	return strings.Join(regions, ","), nil
}

func JSONObject(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	if _, ok := v.(map[string]any); !ok {
		return nil
	}
	return raw
}

func ChannelEvents(events []string) bool {
	if len(events) == 0 || len(events) > 10 {
		return false
	}
	for _, event := range events {
		switch event {
		case "down", "expiry", "change", "test":
		default:
			return false
		}
	}
	return true
}

func ChannelTarget(kind, target string) bool {
	if kind == "email" {
		addr, err := mail.ParseAddress(target)
		return err == nil && addr.Name == "" && strings.EqualFold(addr.Address, target)
	}
	if kind == "webpush" {
		if target == "workspace" {
			return true
		}
		return strings.HasPrefix(target, "usr_") && len(target) <= 64 && !strings.ContainsAny(target, " \t\r\n")
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || utf8.RuneCountInString(target) > 2048 {
		return false
	}
	if kind == "matrix" || kind == "herald" {
		return u.User == nil && u.RawQuery == "" && u.Fragment == ""
	}
	if kind == "mattermost" || kind == "googlechat" {
		return u.User == nil
	}
	return true
}

var statusSlug = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

func StatusSlug(slug string) bool { return statusSlug.MatchString(slug) }
