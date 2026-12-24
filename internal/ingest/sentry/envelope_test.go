package sentry

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestParseEnvelopeMixedLengthAndLines(t *testing.T) {
	event := `{"event_id":"0123456789abcdef0123456789abcdef","message":"hello"}`
	body := "{}\n" +
		`{"type":"event","length":` + strconv.Itoa(len(event)) + "}\n" + event + "\n" +
		`{"type":"attachment","length":5,"filename":"a.txt"}` + "\nhello" + "\n" +
		`{"type":"session"}` + "\n" + `{"sid":"x"}` + "\n"
	env, err := ParseEnvelope([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(env.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(env.Items))
	}
	if string(env.Items[0].Payload) != event {
		t.Fatalf("event payload = %q", env.Items[0].Payload)
	}
	if string(env.Items[1].Payload) != "hello" || env.Items[1].Header.Filename != "a.txt" {
		t.Fatalf("attachment = %+v %q", env.Items[1].Header, env.Items[1].Payload)
	}
	if string(env.Items[2].Payload) != `{"sid":"x"}` {
		t.Fatalf("session payload = %q", env.Items[2].Payload)
	}
	if got := EnvelopeEventID(env); got != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("event id = %q", got)
	}
}

func TestParseEnvelopeRejectsMalformed(t *testing.T) {
	cases := []string{
		"",
		"not-json\n",
		"{}\n{\"type\":\"event\",\"length\":999}\nx",
		"{}\n{\"type\":\"event\",\"length\":-1}\n",
		"{}\n{\"length\":2}\nab",
	}
	for _, body := range cases {
		if _, err := ParseEnvelope([]byte(body)); err == nil {
			t.Fatalf("ParseEnvelope(%q) succeeded, want error", body)
		}
	}
}

func TestEnvelopeEventIDFallbacks(t *testing.T) {
	env, err := ParseEnvelope([]byte("{}\n{\"type\":\"event\"}\n{\"event_id\":\"ABCDEF01-2345-6789-ABCD-EF0123456789\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := EnvelopeEventID(env); got != "abcdef0123456789abcdef0123456789" {
		t.Fatalf("event id = %q", got)
	}
	env, err = ParseEnvelope([]byte("{}\n{\"type\":\"event\"}\n{not json}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if id := EnvelopeEventID(env); len(id) != 32 {
		t.Fatalf("generated event id = %q", id)
	}
}

func TestDSNAndAuthParsing(t *testing.T) {
	key, id, err := ParseDSN("https://abc123@errors.example.test/42")
	if err != nil || key != "abc123" || id != "42" {
		t.Fatalf("ParseDSN = %q %q %v", key, id, err)
	}
	if _, _, err := ParseDSN("https://example.test/42"); err == nil {
		t.Fatal("missing key accepted")
	}
	if got := KeyFromSentryAuth("Sentry sentry_version=7, sentry_key=pubkey, sentry_client=x/1"); got != "pubkey" {
		t.Fatalf("KeyFromSentryAuth = %q", got)
	}
}

func TestClassifyItems(t *testing.T) {
	for _, typ := range []string{"event", "transaction", "attachment", "session", "sessions", "client_report", "check_in", "user_report", "log"} {
		if ClassifyItem(typ) != ItemAccepted {
			t.Fatalf("%s should be accepted", typ)
		}
	}
	for _, typ := range []string{"profile", "replay_event", "replay_recording", "statsd", "unknown"} {
		if ClassifyItem(typ) != ItemUnsupported {
			t.Fatalf("%s should be unsupported", typ)
		}
	}
	raw, _ := json.Marshal(map[string]string{"ok": "yes"})
	if strings.Contains(string(raw), "event") {
		t.Fatal("unreachable")
	}
}
