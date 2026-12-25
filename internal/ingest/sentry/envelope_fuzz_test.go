package sentry

import (
	"strconv"
	"strings"
	"testing"
)

func FuzzParseEnvelope(f *testing.F) {
	event := `{"event_id":"0123456789abcdef0123456789abcdef","message":"hello"}`
	mixed := "{}\n" +
		`{"type":"event","length":` + strconv.Itoa(len(event)) + "}\n" + event + "\n" +
		`{"type":"attachment","length":5,"filename":"a.txt"}` + "\nhello" + "\n" +
		`{"type":"session"}` + "\n" + `{"sid":"x"}` + "\n"
	many := "{}\n" + strings.Repeat("{\"type\":\"event\"}\n{\"message\":\"x\"}\n", maxEnvelopeItems+1)
	seeds := []string{
		mixed,
		"{}\n{\"type\":\"event\"}\n{\"event_id\":\"ABCDEF01-2345-6789-ABCD-EF0123456789\"}\n",
		`{"event_id":"abcdef0123456789abcdef0123456789","sent_at":"2026-12-25T12:00:00Z","dsn":"https://key@example.test/1"}` + "\n" + `{"type":"event","length":28}` + "\n" + `{"event_id":"0123456789abcdef"}`,
		"{}\r\n{\"type\":\"event\",\"length\":2}\r\nab\r\n",
		strings.Repeat("\n", 8) + "{\"dsn\":\"https://k@h/p\"}\n{\"type\":\"event\"}\n{\"message\":\"ü✓\"}\n",
		"{}\n{\"type\":\"event\",\"length\":999}\nx",
		"{}\n{\"type\":\"event\",\"length\":-1}\n",
		"{}\n{\"length\":2}\nab",
		"{}\n{\"type\":\"event\",\"length\":99999999999999999999}\n",
		"{}\n{\"type\":\"event\",\"filename\":\"" + strings.Repeat("a", maxItemHeaderBytes+1) + "\"}\n",
		many,
		"{not json}\n",
		"\n",
		"",
		"\x00\xff\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		env, err := ParseEnvelope(raw)
		if err != nil {
			return
		}
		_ = EnvelopeEventID(env)
		for _, item := range env.Items {
			_ = ClassifyItem(item.Header.Type)
		}
	})
}

func FuzzParseDSN(f *testing.F) {
	seeds := []string{
		"https://abc123@errors.example.test/42",
		"https://public@o123.ingest.sentry.io/456",
		"http://key@localhost:9000/1/",
		"key@host/project?x=1",
		"https://example.test/42",
		"",
		"@host/1",
		"https://@host/1",
		"https://key@/1",
		"https://key@host/",
		"https://key@host/a/b",
		"https://key@host/1?secret=2",
		"https://key@host/1#frag",
		"https://k\u00e9y@h\u00f6st/42",
		"://@@//?",
		"\x00@host/1",
		strings.Repeat("a", 2048),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, dsn string) {
		if len(dsn) > 4096 {
			return
		}
		_, _, _ = ParseDSN(dsn)
	})
}

func FuzzSentryItemHelpers(f *testing.F) {
	seeds := []string{
		"0123456789abcdef0123456789abcdef",
		"ABCDEF01-2345-6789-ABCD-EF0123456789",
		"Sentry sentry_version=7, sentry_key=pubkey, sentry_client=x/1",
		"Sentry sentry_key=\"quoted key\", sentry_version=7",
		"event",
		"attachment",
		"profile",
		"",
		"\x00\xff\u00e9",
		strings.Repeat("f", 1024),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 4096 {
			return
		}
		_ = NormalizeEventID(raw)
		_ = KeyFromSentryAuth(raw)
		_ = ClassifyItem(raw)
	})
}
