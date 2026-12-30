package check

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func serveNTP(t *testing.T, reply func(request []byte) []byte) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 64)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if reply == nil {
				continue
			}
			out := reply(append([]byte(nil), buf[:n]...))
			if out != nil {
				_, _ = conn.WriteTo(out, addr)
			}
		}
	}()
	return conn.LocalAddr().String()
}

func ntpReply(stratum byte) func([]byte) []byte {
	return func(req []byte) []byte {
		if len(req) < 48 {
			return nil
		}
		reply := make([]byte, 48)
		reply[0] = 0x24 // LI=0, VN=4, Mode=4 (server)
		reply[1] = stratum
		copy(reply[24:32], req[40:48]) // originate = client transmit
		now := time.Now().UTC()
		binary.BigEndian.PutUint64(reply[32:40], ntpTimestamp(now.Add(-2*time.Millisecond)))
		binary.BigEndian.PutUint64(reply[40:48], ntpTimestamp(now))
		return reply
	}
}

func TestNTPProbeOffsetAndStratum(t *testing.T) {
	addr := serveNTP(t, ntpReply(2))
	m := store.Monitor{Type: "ntp", Target: addr, TimeoutSeconds: 2}
	got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
	if got.Status != "up" {
		t.Fatalf("NTP positive = %+v", got)
	}
	if got.Details["stratum"] != 2 {
		t.Fatalf("stratum = %v, want 2", got.Details["stratum"])
	}
	if _, ok := got.Details["offsetMs"]; !ok {
		t.Fatalf("offsetMs missing: %+v", got.Details)
	}
	if _, ok := got.Details["roundTripMs"]; !ok {
		t.Fatalf("roundTripMs missing: %+v", got.Details)
	}
}

func TestNTPFailuresTimeoutUnsynchronizedAndSSRF(t *testing.T) {
	// No reply -> timeout error.
	silent := serveNTP(t, nil)
	m := store.Monitor{Type: "ntp", Target: silent, TimeoutSeconds: 1}
	got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
	if got.Status != "down" || !strings.Contains(got.Error, "did not reply") {
		t.Fatalf("NTP timeout = %+v", got)
	}
	// Stratum 16 is unsynchronized -> down.
	unsynced := serveNTP(t, ntpReply(16))
	m.Target = unsynced
	got = Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
	if got.Status != "down" || !strings.Contains(got.Error, "unsynchronized") {
		t.Fatalf("NTP stratum 16 = %+v", got)
	}
	// Loopback is blocked without AllowPrivate.
	got = Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{}})
	if got.Status != "down" || !strings.Contains(got.Error, "blocked") {
		t.Fatalf("NTP SSRF block = %+v", got)
	}
	for _, tc := range []struct {
		target string
		ok     bool
	}{
		{"pool.ntp.org", true},
		{"127.0.0.1:12345", true},
		{"[2001:db8::1]:123", true},
		{"bad target", false},
		{"example.com:99999", false},
		{"", false},
	} {
		if ValidNTPTarget(tc.target) != tc.ok {
			t.Errorf("ValidNTPTarget(%q) = %v, want %v", tc.target, !tc.ok, tc.ok)
		}
	}
}

func snmpQueryRequestID(request []byte) (int64, string, error) {
	tag, seq, _, err := berDecodeTLV(request)
	if err != nil || tag != 0x30 {
		return 0, "", fmt.Errorf("request outer sequence")
	}
	tag, _, seq, err = berDecodeTLV(seq) // version
	if err != nil || tag != 0x02 {
		return 0, "", fmt.Errorf("request version")
	}
	tag, community, seq, err := berDecodeTLV(seq)
	if err != nil || tag != 0x04 {
		return 0, "", fmt.Errorf("request community")
	}
	tag, pdu, _, err := berDecodeTLV(seq)
	if err != nil || tag != 0xA0 {
		return 0, "", fmt.Errorf("request pdu")
	}
	tag, content, pdu, err := berDecodeTLV(pdu)
	if err != nil || tag != 0x02 {
		return 0, "", fmt.Errorf("request id")
	}
	reqID, _ := berDecodeInt(content)
	tag, content, pdu, err = berDecodeTLV(pdu) // error status
	if err != nil || tag != 0x02 {
		return 0, "", fmt.Errorf("request error status")
	}
	tag, content, _, err = berDecodeTLV(pdu) // error index
	if err != nil || tag != 0x02 {
		return 0, "", fmt.Errorf("request error index")
	}
	_ = content
	return reqID, string(community), nil
}

func snmpReplyPacket(reqID int64, oid string, valTag byte, valContent []byte, errStatus int64) []byte {
	oidBytes, _ := encodeOID(oid)
	varbind := berTLV(0x30, append(berTLV(0x06, oidBytes), berTLV(valTag, valContent)...))
	vbl := berTLV(0x30, varbind)
	pdu := append(berInt(reqID), berInt(errStatus)...)
	pdu = append(pdu, berInt(0)...)
	pdu = append(pdu, vbl...)
	msg := append(berInt(1), berTLV(0x04, []byte("public"))...)
	msg = append(msg, berTLV(0xA2, pdu)...)
	return berTLV(0x30, msg)
}

func serveSNMP(t *testing.T, respond func(req []byte) []byte) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if respond == nil {
				continue
			}
			if out := respond(append([]byte(nil), buf[:n]...)); out != nil {
				_, _ = conn.WriteTo(out, addr)
			}
		}
	}()
	return conn.LocalAddr().String()
}

func TestSNMPProbeValuesExpectedAndErrors(t *testing.T) {
	oid := "1.3.6.1.2.1.1.3.0"
	for _, tc := range []struct {
		name       string
		valTag     byte
		valContent []byte
		wantType   string
		wantValue  string
		expected   string
	}{
		{"timeticks", 0x43, []byte{0x00, 0x00, 0x12, 0x34}, "timeticks", "4660", "4660"},
		{"integer", 0x02, []byte{0x2a}, "integer", "42", ""},
		{"octetString", 0x04, []byte("router-1"), "octetString", "router-1", "router-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := serveSNMP(t, func(req []byte) []byte {
				reqID, community, err := snmpQueryRequestID(req)
				if err != nil || community != "public" {
					return nil
				}
				return snmpReplyPacket(reqID, oid, tc.valTag, tc.valContent, 0)
			})
			target := fmt.Sprintf("udp://%s/%s?community=public", addr, oid)
			m := store.Monitor{Type: "snmp", Target: target, Config: []byte(fmt.Sprintf(`{"expected":%q}`, tc.expected)), TimeoutSeconds: 2}
			got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
			if got.Status != "up" {
				t.Fatalf("SNMP %s = %+v", tc.name, got)
			}
			if got.Details["valueType"] != tc.wantType || got.Details["value"] != tc.wantValue {
				t.Fatalf("SNMP %s details = %+v, want %s %s", tc.name, got.Details, tc.wantType, tc.wantValue)
			}
		})
	}

	addr := serveSNMP(t, func(req []byte) []byte {
		reqID, _, err := snmpQueryRequestID(req)
		if err != nil {
			return nil
		}
		return snmpReplyPacket(reqID, oid, 0x02, []byte{0x07}, 0)
	})
	// Expected mismatch fails.
	m := store.Monitor{Type: "snmp", Target: fmt.Sprintf("udp://%s/%s", addr, oid), Config: []byte(`{"expected":"8"}`), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "down" || !strings.Contains(got.Error, "does not equal") {
		t.Fatalf("SNMP expected mismatch = %+v", got)
	}
	// Host:port + config OID/community also works.
	m = store.Monitor{Type: "snmp", Target: addr, Config: []byte(fmt.Sprintf(`{"community":"public","oid":%q,"expected":"7"}`, oid)), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "up" {
		t.Fatalf("SNMP host+config = %+v", got)
	}
	// SNMP error-status fails.
	errAddr := serveSNMP(t, func(req []byte) []byte {
		reqID, _, _ := snmpQueryRequestID(req)
		return snmpReplyPacket(reqID, oid, 0x02, []byte{0}, 2)
	})
	m = store.Monitor{Type: "snmp", Target: fmt.Sprintf("udp://%s/%s", errAddr, oid), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "down" || !strings.Contains(got.Error, "error-status") {
		t.Fatalf("SNMP error-status = %+v", got)
	}
	// Malformed packet fails.
	badAddr := serveSNMP(t, func([]byte) []byte { return []byte{0x30, 0x01, 0xff} })
	m = store.Monitor{Type: "snmp", Target: fmt.Sprintf("udp://%s/%s", badAddr, oid), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "down" {
		t.Fatalf("SNMP malformed = %+v", got)
	}
	// Timeout when agent does not reply.
	silent := serveSNMP(t, nil)
	m = store.Monitor{Type: "snmp", Target: fmt.Sprintf("udp://%s/%s", silent, oid), TimeoutSeconds: 1}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "down" || !strings.Contains(got.Error, "did not reply") {
		t.Fatalf("SNMP timeout = %+v", got)
	}
	// SSRF to loopback is blocked.
	m = store.Monitor{Type: "snmp", Target: fmt.Sprintf("udp://%s/%s", addr, oid), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{}}); got.Status != "down" || !strings.Contains(got.Error, "blocked") {
		t.Fatalf("SNMP SSRF = %+v", got)
	}
	// Validation covers target + config.
	if !ValidSNMPTarget("udp://switch.example:161/1.3.6.1.2.1.1.3.0?community=public") {
		t.Error("valid udp SNMP target rejected")
	}
	if ValidSNMPTarget("udp://switch.example:161/") || ValidSNMPTarget("udp://switch.example:161/not-an-oid") {
		t.Error("invalid SNMP target accepted")
	}
	if !ValidSNMPParams("switch.example", "public", "1.3.6.1.2.1.1.3.0") {
		t.Error("host+config SNMP params rejected")
	}
	if ValidSNMPParams("switch.example", "public", "") {
		t.Error("SNMP params without OID accepted")
	}
}

func TestBEROIDAndIntegerRoundTrip(t *testing.T) {
	for _, oid := range []string{"1.3.6.1.2.1.1.3.0", "1.2.840.113549.1.1.11", "2.999.1"} {
		raw, err := encodeOID(oid)
		if err != nil {
			t.Fatalf("encode %s: %v", oid, err)
		}
		got, err := decodeOID(raw)
		if err != nil || got != oid {
			t.Fatalf("decode %s = %q err=%v", oid, got, err)
		}
	}
	for _, v := range []int64{0, 1, 42, 127, 128, 4660, -1, -129} {
		encoded := berInt(v)
		tag, content, _, err := berDecodeTLV(encoded)
		if err != nil || tag != 0x02 {
			t.Fatalf("berInt %d TLV: %v", v, err)
		}
		got, err := berDecodeInt(content)
		if err != nil || got != v {
			t.Fatalf("berInt round trip %d = %d err=%v", v, got, err)
		}
	}
}

func TestBrowserCheckMissingChromiumAndProxyThroughSafenet(t *testing.T) {
	m := store.Monitor{Type: "browser", Target: "https://example.com", TimeoutSeconds: 2}
	got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
	if got.Status != "down" || !strings.Contains(got.Error, "CROWSNEST_CHROMIUM_PATH") {
		t.Fatalf("browser without Chromium = %+v", got)
	}
	if ValidBrowserTarget("ftp://example.com") || !ValidBrowserTarget("https://example.com/health") {
		t.Error("browser URL validation wrong")
	}

	// The proxy handler routes plain HTTP through safenet (blocked unless allowed).
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok from target")
	}))
	defer target.Close()
	req := httptest.NewRequest(http.MethodGet, target.URL+"/path", nil)
	rec := httptest.NewRecorder()
	browserProxyHandler(context.Background(), &safenet.Dialer{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("blocked proxy status = %d, want 502", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, target.URL+"/path", nil)
	rec = httptest.NewRecorder()
	browserProxyHandler(context.Background(), &safenet.Dialer{AllowPrivate: true}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok from target") {
		t.Fatalf("allowed proxy = %d %q", rec.Code, rec.Body.String())
	}
}

func findTestChromium() string {
	for _, key := range []string{"CROWSNEST_TEST_CHROMIUM_PATH", "CROWSNEST_CHROMIUM_PATH"} {
		if p := strings.TrimSpace(os.Getenv(key)); p != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	for _, p := range []string{"/usr/bin/chromium-browser", "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func TestBrowserCheckRealHeadlessWhenAvailable(t *testing.T) {
	chromium := findTestChromium()
	if chromium == "" {
		t.Skip("no local Chromium binary; set CROWSNEST_TEST_CHROMIUM_PATH to run the positive browser check")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>Browser Check OK</title></head><body><p>rendered keyword</p></body></html>`)
	}))
	defer srv.Close()
	// Generous check budget only for Chromium startup on loaded -race/CI hosts;
	// production monitor timeout enforcement is unchanged.
	m := store.Monitor{
		Type: "browser", Target: srv.URL, TimeoutSeconds: 45,
		Config: []byte(`{"keyword":"rendered keyword"}`),
	}
	got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}, ChromiumPath: chromium})
	if got.Status != "up" {
		t.Fatalf("browser positive = %+v", got)
	}
	if got.Details["title"] != "Browser Check OK" || got.Details["statusCode"] != 200 || got.Details["keywordPresent"] != true {
		t.Fatalf("browser details = %+v", got.Details)
	}
	// Non-2xx fails.
	m.Target = srv.URL + "/missing"
	m.Config = []byte(`{}`)
	got = Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}, ChromiumPath: chromium})
	if got.Status != "down" || !strings.Contains(got.Error, "HTTP 404") {
		t.Fatalf("browser 404 = %+v", got)
	}
	// Missing keyword fails.
	m.Target = srv.URL
	m.Config = []byte(`{"keyword":"not on page"}`)
	got = Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}, ChromiumPath: chromium})
	if got.Status != "down" || !strings.Contains(got.Error, "keyword is missing") {
		t.Fatalf("browser keyword missing = %+v", got)
	}
}

func TestBrowserSandboxUnavailableDetection(t *testing.T) {
	if !browserSandboxUnavailable(fmt.Errorf("chrome failed to start: The setuid sandbox is not running as root. Failed to move to new namespace")) {
		t.Error("sandbox namespace failure should trigger the no-sandbox retry")
	}
	if browserSandboxUnavailable(fmt.Errorf("browser navigation returned no HTTP response")) {
		t.Error("unrelated navigation errors must not disable the sandbox")
	}
	if browserSandboxUnavailable(nil) {
		t.Error("nil error is not a sandbox failure")
	}
}
