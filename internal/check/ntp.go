package check

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const ntpEpochOffset = 2208988800

func parseNTPTarget(target string) (string, error) {
	raw := strings.TrimSpace(target)
	if raw == "" || len(raw) > 255 || strings.ContainsAny(raw, " \t\r\n/?#@") {
		return "", errors.New("NTP target must be host or host:port")
	}
	host, port := raw, "123"
	if h, p, err := net.SplitHostPort(raw); err == nil {
		host, port = h, p
	} else if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		host = strings.Trim(raw, "[]")
	} else if _, parseErr := netip.ParseAddr(raw); parseErr != nil {
		if strings.Count(raw, ":") == 1 {
			return "", errors.New("NTP target must be host or host:port")
		}
	}
	if strings.Trim(host, "[]") == "" {
		return "", errors.New("NTP target host is required")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return "", errors.New("NTP port must be between 1 and 65535")
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), port), nil
}

// ValidNTPTarget reports whether target is host or host:port for SNTP.
func ValidNTPTarget(target string) bool {
	_, err := parseNTPTarget(target)
	return err == nil
}

func ntpTimestamp(t time.Time) uint64 {
	sec := uint64(t.Unix() + ntpEpochOffset)
	frac := uint64(float64(t.Nanosecond()) / 1e9 * float64(uint64(1)<<32))
	return sec<<32 | frac
}

func ntpTime(raw uint64) time.Time {
	sec := int64(raw >> 32)
	frac := raw & 0xffffffff
	if sec == 0 && frac == 0 {
		return time.Time{}
	}
	nsec := int64(float64(frac) / float64(uint64(1)<<32) * 1e9)
	return time.Unix(sec-ntpEpochOffset, nsec).UTC()
}

func probeNTP(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	addr, err := parseNTPTarget(m.Target)
	if err != nil {
		return down(err, nil, started)
	}
	host, port, _ := net.SplitHostPort(addr)
	details := map[string]any{"server": host, "port": port}
	conn, err := dialer.DialContext(ctx, "udp", addr)
	if err != nil {
		return down(err, details, started)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	request := make([]byte, 48)
	request[0] = 0x1B // LI=0, VN=3, Mode=3 (client)
	t1 := time.Now()
	binary.BigEndian.PutUint64(request[40:48], ntpTimestamp(t1))
	if _, err := conn.Write(request); err != nil {
		return down(fmt.Errorf("NTP request failed: %w", err), details, started)
	}
	reply := make([]byte, 48)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return down(fmt.Errorf("NTP server did not reply: %w", err), details, started)
	}
	t4 := time.Now()
	li := reply[0] >> 6
	mode := reply[0] & 0x07
	version := (reply[0] >> 3) & 0x07
	stratum := int(reply[1])
	details["version"] = int(version)
	details["stratum"] = stratum
	details["leapIndicator"] = int(li)
	if mode != 4 {
		return down(fmt.Errorf("unexpected NTP mode %d", mode), details, started)
	}
	if stratum == 0 || stratum >= 16 {
		return down(fmt.Errorf("NTP server is unsynchronized (stratum %d)", stratum), details, started)
	}
	t2 := ntpTime(binary.BigEndian.Uint64(reply[32:40]))
	t3 := ntpTime(binary.BigEndian.Uint64(reply[40:48]))
	if t2.IsZero() || t3.IsZero() {
		return down(errors.New("NTP reply has no valid timestamps"), details, started)
	}
	offset := ((t2.Sub(t1).Seconds()) + (t3.Sub(t4).Seconds())) / 2
	roundTrip := (t4.Sub(t1).Seconds()) - (t3.Sub(t2).Seconds())
	details["offsetMs"] = math.Round(offset*1e6) / 1e3
	details["roundTripMs"] = math.Round(roundTrip*1e6) / 1e3
	details["serverTime"] = t3.UTC().Format(time.RFC3339Nano)
	return up(details, started)
}
