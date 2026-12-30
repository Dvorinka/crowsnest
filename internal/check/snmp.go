package check

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type snmpParams struct {
	Host      string
	Port      string
	Community string
	OID       string
}

var snmpOIDPattern = regexp.MustCompile(`^\.?[0-9]+(\.[0-9]+)+$`)

func validSNMPCommunity(community string) bool {
	if community == "" || len(community) > 255 || !utf8.ValidString(community) {
		return false
	}
	for _, r := range community {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func parseHostPortTarget(raw, defaultPort string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 255 || strings.ContainsAny(raw, " \t\r\n/?#@") {
		return "", "", errors.New("target must be host or host:port")
	}
	host, port := raw, defaultPort
	if h, p, err := net.SplitHostPort(raw); err == nil {
		host, port = h, p
	} else if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		host = strings.Trim(raw, "[]")
	} else if _, parseErr := netip.ParseAddr(raw); parseErr != nil {
		if strings.Count(raw, ":") == 1 {
			return "", "", errors.New("target must be host or host:port")
		}
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return "", "", errors.New("target host is required")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return "", "", errors.New("port must be between 1 and 65535")
	}
	return host, port, nil
}

func parseSNMPParams(target string, cfg Config) (snmpParams, error) {
	raw := strings.TrimSpace(target)
	if raw == "" {
		return snmpParams{}, errors.New("SNMP target is required")
	}
	var host, port, oid, community string
	if strings.HasPrefix(strings.ToLower(raw), "udp://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "udp" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return snmpParams{}, errors.New("SNMP target must be udp://host:port/oid?community=name")
		}
		host = u.Hostname()
		port = u.Port()
		if port == "" {
			port = "161"
		}
		oid = strings.TrimPrefix(u.Path, "/")
		community = u.Query().Get("community")
	} else {
		h, p, err := parseHostPortTarget(raw, "161")
		if err != nil {
			return snmpParams{}, errors.New("SNMP target must be udp://host:port/oid?community=name or host:port")
		}
		host, port = h, p
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return snmpParams{}, errors.New("SNMP port must be between 1 and 65535")
	}
	if oid == "" {
		oid = strings.TrimSpace(cfg.OID)
	}
	if community == "" {
		community = cfg.Community
	}
	if community == "" {
		community = "public"
	}
	if oid == "" {
		return snmpParams{}, errors.New("SNMP OID is required (target path or config.oid)")
	}
	if !snmpOIDPattern.MatchString(oid) || len(oid) > 128 {
		return snmpParams{}, errors.New("SNMP OID must be numeric dotted notation such as 1.3.6.1.2.1.1.3.0")
	}
	if !validSNMPCommunity(community) {
		return snmpParams{}, errors.New("SNMP community must be 1-255 printable characters")
	}
	return snmpParams{Host: host, Port: port, Community: community, OID: strings.TrimPrefix(oid, ".")}, nil
}

// ValidSNMPParams reports whether target plus config community/OID form a valid
// SNMP v2c GET request.
func ValidSNMPParams(target, community, oid string) bool {
	_, err := parseSNMPParams(target, Config{Community: community, OID: oid})
	return err == nil
}

// ValidSNMPTarget reports whether target is an SNMP host target or a udp:// URL
// with a numeric OID path.
func ValidSNMPTarget(target string) bool {
	raw := strings.TrimSpace(target)
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(strings.ToLower(raw), "udp://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "udp" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return false
		}
		oid := strings.TrimPrefix(u.Path, "/")
		if oid == "" || !snmpOIDPattern.MatchString(oid) {
			return false
		}
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return false
			}
		}
		return true
	}
	_, _, err := parseHostPortTarget(raw, "161")
	return err == nil
}

// --- minimal BER codec for SNMP v2c GET ---

func berLength(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	var buf [4]byte
	i := 4
	for v := n; v > 0; v >>= 8 {
		i--
		buf[i] = byte(v)
	}
	return append([]byte{byte(0x80 | (4 - i))}, buf[i:]...)
}

func berTLV(tag byte, content []byte) []byte {
	out := make([]byte, 0, 1+len(berLength(len(content)))+len(content))
	out = append(out, tag)
	out = append(out, berLength(len(content))...)
	out = append(out, content...)
	return out
}

func berInt(v int64) []byte {
	if v >= 0 && v < 0x80 {
		return berTLV(0x02, []byte{byte(v)})
	}
	var raw [8]byte
	binary.BigEndian.PutUint64(raw[:], uint64(v))
	i := 0
	for i < 7 && ((v >= 0 && raw[i] == 0 && raw[i+1]&0x80 == 0) || (v < 0 && raw[i] == 0xff && raw[i+1]&0x80 != 0)) {
		i++
	}
	return berTLV(0x02, raw[i:])
}

func encodeOID(dotted string) ([]byte, error) {
	parts := strings.Split(strings.TrimPrefix(dotted, "."), ".")
	if len(parts) < 2 {
		return nil, errors.New("OID needs at least two arcs")
	}
	arcs := make([]uint64, len(parts))
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid OID arc %q", part)
		}
		arcs[i] = n
	}
	if arcs[0] > 2 || (arcs[0] < 2 && arcs[1] > 39) {
		return nil, errors.New("invalid OID leading arcs")
	}
	out := make([]byte, 0, len(parts)*3)
	appendBase128 := func(v uint64) {
		var tmp [10]byte
		i := len(tmp)
		i--
		tmp[i] = byte(v & 0x7f)
		for v >>= 7; v > 0; v >>= 7 {
			i--
			tmp[i] = byte(v&0x7f) | 0x80
		}
		out = append(out, tmp[i:]...)
	}
	appendBase128(arcs[0]*40 + arcs[1])
	for _, a := range arcs[2:] {
		appendBase128(a)
	}
	return out, nil
}

func decodeOID(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty OID")
	}
	vals := []uint64{}
	var cur uint64
	started := false
	for _, b := range data {
		if cur > 1<<28 {
			return "", errors.New("OID arc too large")
		}
		cur = (cur << 7) | uint64(b&0x7f)
		started = true
		if b&0x80 == 0 {
			vals = append(vals, cur)
			cur = 0
			started = false
		}
	}
	if started {
		return "", errors.New("truncated OID")
	}
	if len(vals) == 0 {
		return "", errors.New("empty OID")
	}
	first := vals[0]
	var a, b uint64
	if first < 40 {
		a, b = 0, first
	} else if first < 80 {
		a, b = 1, first-40
	} else {
		a, b = 2, first-80
	}
	parts := []string{strconv.FormatUint(a, 10), strconv.FormatUint(b, 10)}
	for _, v := range vals[1:] {
		parts = append(parts, strconv.FormatUint(v, 10))
	}
	return strings.Join(parts, "."), nil
}

func berDecodeTLV(data []byte) (tag byte, content []byte, rest []byte, err error) {
	if len(data) < 2 {
		return 0, nil, nil, errors.New("truncated BER TLV")
	}
	tag = data[0]
	lenByte := data[1]
	offset := 2
	var length int
	if lenByte&0x80 == 0 {
		length = int(lenByte)
	} else {
		count := int(lenByte & 0x7f)
		if count == 0 || count > 4 || len(data) < offset+count {
			return 0, nil, nil, errors.New("invalid BER length")
		}
		for i := 0; i < count; i++ {
			length = length<<8 | int(data[offset+i])
		}
		offset += count
	}
	if length < 0 || offset+length > len(data) {
		return 0, nil, nil, errors.New("BER value exceeds packet")
	}
	return tag, data[offset : offset+length], data[offset+length:], nil
}

func berDecodeInt(content []byte) (int64, error) {
	if len(content) == 0 || len(content) > 8 {
		return 0, errors.New("invalid BER integer")
	}
	var v int64
	if content[0]&0x80 != 0 {
		v = -1
	}
	for _, b := range content {
		v = (v << 8) | int64(b)
	}
	return v, nil
}

func berDecodeUnsigned(content []byte) (uint64, error) {
	if len(content) == 0 || len(content) > 8 {
		return 0, errors.New("invalid BER unsigned integer")
	}
	var v uint64
	for _, b := range content {
		v = (v << 8) | uint64(b)
	}
	return v, nil
}

func buildSNMPGetRequest(community, oid string, requestID int64) ([]byte, error) {
	oidBytes, err := encodeOID(oid)
	if err != nil {
		return nil, err
	}
	varbind := berTLV(0x30, append(berTLV(0x06, oidBytes), berTLV(0x05, nil)...))
	varbindList := berTLV(0x30, varbind)
	pduContent := append(berInt(requestID), berInt(0)...)
	pduContent = append(pduContent, berInt(0)...)
	pduContent = append(pduContent, varbindList...)
	msg := append(berInt(1), berTLV(0x04, []byte(community))...)
	msg = append(msg, berTLV(0xA0, pduContent)...)
	return berTLV(0x30, msg), nil
}

type snmpValue struct {
	OID   string
	Type  string
	Value string
}

func decodeSNMPResponse(packet []byte, wantRequestID int64) (snmpValue, error) {
	tag, seq, _, err := berDecodeTLV(packet)
	if err != nil || tag != 0x30 {
		return snmpValue{}, errors.New("malformed SNMP response: expected sequence")
	}
	// version
	tag, content, seq, err := berDecodeTLV(seq)
	if err != nil || tag != 0x02 {
		return snmpValue{}, errors.New("malformed SNMP response: version")
	}
	version, _ := berDecodeInt(content)
	if version != 1 {
		return snmpValue{}, fmt.Errorf("unexpected SNMP version %d (want v2c)", version)
	}
	// community
	tag, _, seq, err = berDecodeTLV(seq)
	if err != nil || tag != 0x04 {
		return snmpValue{}, errors.New("malformed SNMP response: community")
	}
	// PDU
	tag, pdu, _, err := berDecodeTLV(seq)
	if err != nil || tag != 0xA2 {
		return snmpValue{}, errors.New("malformed SNMP response: expected GetResponse PDU")
	}
	tag, content, pdu, err = berDecodeTLV(pdu)
	if err != nil || tag != 0x02 {
		return snmpValue{}, errors.New("malformed SNMP response: request id")
	}
	respID, _ := berDecodeInt(content)
	if wantRequestID != 0 && respID != wantRequestID {
		return snmpValue{}, errors.New("SNMP response request id does not match")
	}
	tag, content, pdu, err = berDecodeTLV(pdu)
	if err != nil || tag != 0x02 {
		return snmpValue{}, errors.New("malformed SNMP response: error status")
	}
	errStatus, _ := berDecodeInt(content)
	tag, content, pdu, err = berDecodeTLV(pdu)
	if err != nil || tag != 0x02 {
		return snmpValue{}, errors.New("malformed SNMP response: error index")
	}
	errIndex, _ := berDecodeInt(content)
	if errStatus != 0 {
		return snmpValue{}, fmt.Errorf("SNMP error-status %d at index %d", errStatus, errIndex)
	}
	tag, vbl, _, err := berDecodeTLV(pdu)
	if err != nil || tag != 0x30 {
		return snmpValue{}, errors.New("malformed SNMP response: varbind list")
	}
	tag, vb, _, err := berDecodeTLV(vbl)
	if err != nil || tag != 0x30 {
		return snmpValue{}, errors.New("malformed SNMP response: varbind")
	}
	tag, oidContent, vb, err := berDecodeTLV(vb)
	if err != nil || tag != 0x06 {
		return snmpValue{}, errors.New("malformed SNMP response: varbind OID")
	}
	oid, err := decodeOID(oidContent)
	if err != nil {
		return snmpValue{}, fmt.Errorf("malformed SNMP response OID: %w", err)
	}
	valTag, valContent, _, err := berDecodeTLV(vb)
	if err != nil {
		return snmpValue{}, errors.New("malformed SNMP response: varbind value")
	}
	out := snmpValue{OID: oid}
	switch valTag {
	case 0x02:
		v, err := berDecodeInt(valContent)
		if err != nil {
			return snmpValue{}, err
		}
		out.Type, out.Value = "integer", strconv.FormatInt(v, 10)
	case 0x04:
		out.Type, out.Value = "octetString", string(valContent)
	case 0x05:
		return snmpValue{}, errors.New("SNMP value is null")
	case 0x06:
		v, err := decodeOID(valContent)
		if err != nil {
			return snmpValue{}, err
		}
		out.Type, out.Value = "oid", v
	case 0x40:
		if len(valContent) != 4 {
			return snmpValue{}, errors.New("invalid SNMP IpAddress value")
		}
		out.Type, out.Value = "ipAddress", net.IP(valContent).String()
	case 0x41, 0x42, 0x43, 0x46:
		v, err := berDecodeUnsigned(valContent)
		if err != nil {
			return snmpValue{}, err
		}
		names := map[byte]string{0x41: "counter32", 0x42: "gauge32", 0x43: "timeticks", 0x46: "counter64"}
		out.Type, out.Value = names[valTag], strconv.FormatUint(v, 10)
	case 0x44:
		out.Type, out.Value = "opaque", hex.EncodeToString(valContent)
	case 0x80:
		return snmpValue{}, errors.New("SNMP noSuchObject exception")
	case 0x81:
		return snmpValue{}, errors.New("SNMP noSuchInstance exception")
	case 0x82:
		return snmpValue{}, errors.New("SNMP endOfMibView exception")
	default:
		return snmpValue{}, fmt.Errorf("unsupported SNMP value tag 0x%02x", valTag)
	}
	return out, nil
}

func probeSNMP(ctx context.Context, m store.Monitor, cfg Config, dialer *safenet.Dialer) Outcome {
	started := time.Now()
	params, err := parseSNMPParams(m.Target, cfg)
	if err != nil {
		return down(err, nil, started)
	}
	addr := net.JoinHostPort(params.Host, params.Port)
	details := map[string]any{"server": params.Host, "port": params.Port, "oid": params.OID}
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
	var seed [8]byte
	_, _ = rand.Read(seed[:])
	requestID := int64(binary.BigEndian.Uint32(seed[:4]) & 0x7fffffff)
	if requestID == 0 {
		requestID = 1
	}
	packet, err := buildSNMPGetRequest(params.Community, params.OID, requestID)
	if err != nil {
		return down(err, details, started)
	}
	if _, err := conn.Write(packet); err != nil {
		return down(fmt.Errorf("SNMP request failed: %w", err), details, started)
	}
	reply := make([]byte, 65535)
	n, err := conn.Read(reply)
	if err != nil {
		if errors.Is(err, io.EOF) || ctx.Err() != nil {
			return down(fmt.Errorf("SNMP agent did not reply: %w", err), details, started)
		}
		return down(fmt.Errorf("SNMP agent did not reply: %w", err), details, started)
	}
	value, err := decodeSNMPResponse(reply[:n], requestID)
	if err != nil {
		return down(err, details, started)
	}
	details["value"] = value.Value
	details["valueType"] = value.Type
	details["responseOid"] = value.OID
	if cfg.Expected != "" && value.Value != cfg.Expected {
		return down(fmt.Errorf("SNMP value %q does not equal expected %q", value.Value, cfg.Expected), details, started)
	}
	return up(details, started)
}
