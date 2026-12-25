package errors

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var fuzzErrorsNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func FuzzScrubJSON(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"password":"hunter2","request":{"headers":{"Authorization":"Bearer abcdefghijklmnop","Cookie":"sid=secret"},"data":{"card":"4111 1111 1111 1111","safe":"ok"}},"breadcrumbs":[{"message":"token=supersecretvalue failed"}],"message":"card 4111-1111-1111-1111 used"}`),
		[]byte(`{"ip_address":"203.0.113.77","user":{"ip":"2001:db8:1234:5678:9abc::1"},"note":"ref 1234567890123 ok"}`),
		[]byte(`{"api_key":"k","session_id":"abc","nested":{"private_key":"-----BEGIN KEY-----","ssn":"123-45-6789"},"unicode":"ünïcødé ✓"}`),
		[]byte(`[{"token":["a",{"secret":"b"}]},null,true,1,1.5]`),
		[]byte("{\"k\":\"line\\u0000zero\"}"),
		[]byte(`not json`),
		[]byte(`{`),
		[]byte(`""`),
		[]byte(""),
		[]byte{0x00, 0xff, 0xfe},
		[]byte(strings.Repeat("[", 256) + strings.Repeat("]", 256)),
	}
	for _, raw := range seeds {
		f.Add(raw, false)
		f.Add(raw, true)
	}

	f.Fuzz(func(t *testing.T, raw []byte, truncateIP bool) {
		if len(raw) > 1<<18 {
			return
		}
		_, _ = ScrubJSON(raw, ScrubConfig{TruncateIP: truncateIP})
	})
}

func FuzzEventFromPayload(f *testing.F) {
	valid := []byte(`{
		"event_id":"0123456789abcdef0123456789abcdef",
		"timestamp":1766577600,
		"level":"error",
		"platform":"javascript",
		"release":"web@1.4.0",
		"environment":"production",
		"message":"Checkout failed for order 991",
		"transaction":"POST /checkout",
		"culprit":"src/cart.js: pay",
		"fingerprint":["checkout","payment"],
		"tags":{"service":"web","region":"eu"},
		"user":{"id":"user-42","email":"buyer@example.test"},
		"request":{"headers":{"Authorization":"Bearer topsecretvalue","Cookie":"sid=secret"},"data":{"password":"hunter2"}},
		"breadcrumbs":{"values":[{"message":"token=supersecretvalue failed"}]},
		"exception":{"values":[{"type":"TypeError","value":"cannot read total","stacktrace":{"frames":[
			{"function":"pay","filename":"src/cart.js","lineno":42,"in_app":true},
			{"function":"main","module":"src/index.js","in_app":false}]}}]}
	}`)
	types := []struct {
		raw     []byte
		eventID string
	}{
		{valid, ""},
		{valid, "abcdefabcdefabcdefabcdefabcdefab"},
		{[]byte(`{"message":"hello","level":"warning"}`), "abcdefabcdefabcdefabcdefabcdefab"},
		{[]byte(`{"message":"hello","level":"warning"}`), ""},
		{[]byte(`{"event_id":"ABCDEF01-2345-6789-ABCD-EF0123456789","logentry":{"formatted":"User 123 paid"}}`), ""},
		{[]byte(`{"event_id":"0123456789abcdef0123456789abcdef","message":"ü✓日本語","timestamp":"2026-12-25T12:00:00Z","tags":[]}`), ""},
		{[]byte(`{"event_id":"0123456789abcdef0123456789abcdef","message":"` + strings.Repeat("x", 400) + `"}`), ""},
		{[]byte(`{"event_id":"bad\u0000","message":"x"}`), "0123456789abcdef0123456789abcdef"},
		{[]byte(`{"event_id":"0123456789abcdef0123456789abcdef","exception":{"values":["not a map"]},"breadcrumbs":42,"tags":"x"}`), ""},
		{[]byte(`not json`), ""},
		{[]byte(`[]`), ""},
		{[]byte(`null`), ""},
		{[]byte(""), ""},
		{[]byte{0x00, 0xff}, "0123456789abcdef0123456789abcdef"},
	}
	for _, tc := range types {
		f.Add(tc.raw, tc.eventID)
	}

	f.Fuzz(func(t *testing.T, raw []byte, eventID string) {
		if len(raw) > 1<<17 || len(eventID) > 256 {
			return
		}
		in, err := EventFromPayload(raw, eventID, fuzzErrorsNow, ScrubConfig{TruncateIP: true})
		if err != nil {
			return
		}
		if in.EventID == "" {
			t.Fatal("successful EventFromPayload returned an empty event id")
		}
	})
}

func FuzzParseSourceMap(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"version":3,"sources":["a.js"],"sourcesContent":["first\nsecond\n"],"names":["n"],"mappings":"AAAAA,UACAA"}`),
		[]byte(`{"version":3,"file":"min.js","sources":["src/app.js"],"sourcesContent":["line one\n  const value = b + 1;\nline three\n"],"names":["origFn"],"mappings":"AAAAA,UACAA"}`),
		[]byte(`{"version":3,"sources":["a.js"],"mappings":"AAAA,CAAC;AACA;;;A"}`),
		[]byte(`{"version":3,"sources":["ü✓.js"],"mappings":"AAAA"}`),
		[]byte(`{"version":2,"sources":["a.js"]}`),
		[]byte(`{"version":3,"sources":[]}`),
		[]byte(`{"version":3,"sources":["a.js"],"mappings":"!!!!"}`),
		[]byte(`{"version":3,"sources":["a.js"],"mappings":";;;;;;;;;;;;;;;;"}`),
		[]byte(`{"version":3,"sources":["a.js"],"mappings":"` + strings.Repeat("A", 4096) + `"}`),
		[]byte(`{"version":3,"sources":["a.js"],"mappings":"` + strings.Repeat(";", 1024) + `"}`),
		[]byte(`not json`),
		[]byte(`{`),
		[]byte(`null`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<18 {
			return
		}
		sm, err := ParseSourceMap(raw)
		if err != nil || sm == nil {
			return
		}
		for _, pos := range [][2]int{{1, 1}, {1, 1000}, {len(sm.lines) + 1, 1}, {0, 0}, {-1, -1}} {
			_ = sm.Position(pos[0], pos[1])
		}
	})
}

func FuzzArtifactManifest(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"files":{"files/_/_/assets/min.js":{"type":"minified_source","url":"~/assets/min.js","headers":{"sourcemap":"min.js.map"}},"files/_/_/assets/min.js.map":{"type":"source_map","url":"~/assets/min.js.map"}},"debug_id":"eaf46137-a73c-5700-b3a1-28d4410c59b4","org":"o","project":"production-site","release":"test@1.0.0"}`),
		[]byte(`{"files":{"../../etc/passwd":{"type":"minified_source","url":"../../etc/passwd","headers":{"sourcemap":"../secret.map"}}}}`),
		[]byte(`{"files":{"a\\b.js":{"url":"https://cdn.example/assets/a.js?x=1#frag"},"unicode.js":{"url":"~/ünï✓/app.js"}}}`),
		[]byte(`{"files":[],"debug_id":"..","release":""}`),
		[]byte(`{"files":null}`),
		[]byte(`{"files":{"":{"url":""}}}`),
		[]byte(`{"files":{"a":{"url":"` + strings.Repeat("a/", 500) + `x.js"}}}`),
		[]byte(`not json`),
		[]byte(`{`),
		[]byte(`[]`),
		[]byte(`null`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<18 {
			return
		}
		var manifest ArtifactManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return
		}
		_ = safePathComponent(manifest.DebugID)
		_ = safePathComponent(manifest.Release)
		for name, file := range manifest.Files {
			_ = safePathComponent(name)
			_ = safePathComponent(file.URL)
			_, _ = NormalizeArtifactURL(file.URL)
			_, _ = safeArtifactJoin("/srv/fuzz-artifacts", file.URL)
			if ref, ok := file.Headers["sourcemap"]; ok {
				_ = resolveSourceMapURL(file.URL, ref)
			}
		}
	})
}

func FuzzNormalizeArtifactURL(f *testing.F) {
	seeds := []string{
		"~/assets/app.js",
		"https://cdn.example/assets/app.js?v=1#frag",
		"/assets/app.js",
		"assets/../assets/app.js",
		"../../etc/passwd",
		"~//evil\\path.js",
		"https://host/no-path",
		"https://",
		"",
		"./.",
		"ünï✓/app.js",
		"\x00/evil",
		strings.Repeat("../a/", 500) + "x.js",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 1<<16 {
			return
		}
		_, _ = NormalizeArtifactURL(raw)
	})
}

func FuzzAttachmentPayload(f *testing.F) {
	encode := func(filename string, data []byte) []byte {
		raw, err := json.Marshal(map[string]any{
			"filename":       filename,
			"contentType":    "application/octet-stream",
			"attachmentType": "event.attachment",
			"size":           len(data),
			"base64":         base64.StdEncoding.EncodeToString(data),
		})
		if err != nil {
			f.Fatal(err)
		}
		return raw
	}
	seeds := [][]byte{
		encode("../dump.bin", []byte("minidump-bytes")),
		encode(`..\..\secret\shot.png`, []byte{0x00, 0x01, 0xff}),
		encode("ünïcødé ✓ 日本語.png", []byte("hello")),
		encode("", nil),
		encode(strings.Repeat("a", 300)+".png", []byte("x")),
		[]byte(`{"filename":"a","base64":"!!!!not-base64"}`),
		[]byte(`{"filename":123,"base64":["x"]}`),
		[]byte(`{"filename":"a","base64":"` + strings.Repeat("A", 10000) + `"}`),
		[]byte(`null`),
		[]byte(`{}`),
		[]byte(`not json`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<17 {
			return
		}
		var in attachmentPayload
		if err := json.Unmarshal(raw, &in); err != nil {
			return
		}
		_ = sanitizeAttachmentFilename(in.Filename)
		_ = attachmentSafeSegment(in.Filename)
		_, _ = ResolveAttachmentPath("/srv/fuzz-attachments", in.Filename)
		if decoded, err := base64.StdEncoding.DecodeString(in.Base64); err == nil {
			_ = len(decoded)
		}
	})
}

func FuzzParseCheckIn(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"check_in_id":"ci-1","monitor_slug":"nightly-backup","status":" OK ","duration":1.25,"environment":"prod"}`),
		[]byte(`{"check_in_id":"ci-2","monitor_slug":"job","status":"in_progress"}`),
		[]byte(`{"check_in_id":"ci-3","monitor_slug":"job","status":"error","monitor_config":{"schedule":{"type":"crontab","value":"*/5 * * * *"}}}`),
		[]byte(`{"check_in_id":"ü✓","monitor_slug":"ü✓","status":"ok","duration":0,"environment":"ünï"}`),
		[]byte(`{"check_in_id":"ci","monitor_slug":"job","status":"ok","duration":-1}`),
		[]byte(`{}`),
		[]byte(`{"check_in_id":"ci","monitor_slug":"job","status":"failed"}`),
		[]byte(`not json`),
		[]byte(`null`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<16 {
			return
		}
		_, _ = ParseCheckIn(raw)
		_ = MonitorConfigIntervalSeconds(json.RawMessage(raw))
	})
}

func FuzzSessionPayloads(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"sid":"s1","did":"u1","status":"ok","started":"2026-12-24T10:00:00Z","duration":12.5,"attrs":{"release":"1.2.0","environment":"prod"}}`),
		[]byte(`{"aggregates":[{"started":"2026-12-24T10:00:00Z","exited":10,"errored":1,"abnormal":1,"crashed":2,"ok":6}],"attrs":{"release":"2.0.0","environment":"staging"}}`),
		[]byte(`{"sid":"s2","timestamp":1766577600,"errors":3,"status":"crashed"}`),
		[]byte(`{"aggregates":[{"started":1766577600,"exited":0,"ok":1}],"attrs":{"release":"r"}}`),
		[]byte(`{"sid":"ü✓","started":1766577600.5,"attrs":{"release":"ünï"}}`),
		[]byte(`{"aggregates":[]}`),
		[]byte(`{"sid":"s1","status":"ok"`),
		[]byte(`not json`),
		[]byte(`null`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<16 {
			return
		}
		_, _ = ParseSession(raw)
		_, _, _, _ = ParseSessions(raw)
	})
}
