package errors

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type groupingFixture struct {
	Input    map[string]any `json:"input"`
	Reason   string         `json:"reason"`
	Expected string         `json:"expected"`
}

func TestGroupingFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/grouping/*.json")
	if err != nil || len(files) < 4 {
		t.Fatalf("fixtures = %v (%v)", files, err)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var fx groupingFixture
			if err := json.Unmarshal(raw, &fx); err != nil {
				t.Fatal(err)
			}
			key, reason := GroupKey(fx.Input)
			if fx.Expected == "" || key != fx.Expected || reason != fx.Reason {
				t.Fatalf("GroupKey = (%q, %q), fixture expected (%q, %q)", key, reason, fx.Expected, fx.Reason)
			}
		})
	}
}

func TestGroupingPriorityAndNormalization(t *testing.T) {
	a := map[string]any{"message": "User 123 failed at 12:01 from 10.0.0.1",
		"exception": map[string]any{"values": []any{map[string]any{"type": "Err", "value": "User 123 failed at 12:01 from 10.0.0.1"}}}}
	b := map[string]any{"message": "User 987 failed at 23:59 from 10.9.9.9",
		"exception": map[string]any{"values": []any{map[string]any{"type": "Err", "value": "User 987 failed at 23:59 from 10.9.9.9"}}}}
	ka, ra := GroupKey(a)
	kb, rb := GroupKey(b)
	if ka != kb || ra != "exception" || rb != "exception" {
		t.Fatalf("normalised messages did not group: %s/%s vs %s/%s", ka, ra, kb, rb)
	}
	c := map[string]any{"fingerprint": []any{"custom"}, "message": a["message"]}
	kc, rc := GroupKey(c)
	if rc != "fingerprint" || kc == ka {
		t.Fatalf("fingerprint did not win: %s/%s", kc, rc)
	}
	// In-app frames win over message normalization.
	d1 := map[string]any{"exception": map[string]any{"values": []any{map[string]any{"type": "E", "value": "one", "stacktrace": map[string]any{"frames": []any{map[string]any{"function": "render", "module": "ui", "in_app": true, "lineno": 1}}}}}}}
	d2 := map[string]any{"exception": map[string]any{"values": []any{map[string]any{"type": "E", "value": "two", "stacktrace": map[string]any{"frames": []any{map[string]any{"function": "render", "module": "ui", "in_app": true, "lineno": 99}}}}}}}
	kd1, rd1 := GroupKey(d1)
	kd2, rd2 := GroupKey(d2)
	if rd1 != "in_app_frames" || kd1 != kd2 {
		t.Fatalf("frames did not group: %s/%s vs %s/%s", kd1, rd1, kd2, rd2)
	}
	f := map[string]any{"logentry": map[string]any{"formatted": "User 123 paid order 9"}}
	g := map[string]any{"logentry": map[string]any{"formatted": "User 999 paid order 1"}}
	kf, rf := GroupKey(f)
	kg, rg := GroupKey(g)
	if rf != "log_template" || rg != "log_template" || kf != kg {
		t.Fatalf("log template did not group: %s/%s vs %s/%s", kf, rf, kg, rg)
	}
	if !strings.HasPrefix(ka, "exc:") || !strings.HasPrefix(kd1, "stack:") || !strings.HasPrefix(kf, "log:") {
		t.Fatal("unexpected key prefixes")
	}
}

func TestScrubJSONMasksSecretsEverywhere(t *testing.T) {
	raw := []byte(`{"password":"hunter2","request":{"headers":{"Authorization":"Bearer abcdefghijklmnop","Cookie":"sid=secret"},"data":{"card":"4111 1111 1111 1111","safe":"ok"}},"breadcrumbs":[{"message":"token=supersecretvalue failed"}],"message":"card 4111-1111-1111-1111 used"}`)
	out, err := ScrubJSON(raw, ScrubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, secret := range []string{"hunter2", "abcdefghijklmnop", "sid=secret", "4111 1111 1111 1111", "supersecretvalue", "4111-1111-1111-1111"} {
		if strings.Contains(text, secret) {
			t.Fatalf("scrubbed JSON contains %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, `"safe":"ok"`) {
		t.Fatalf("safe field lost: %s", text)
	}
}

func TestScrubTruncatesIPSafelyAndLuhn(t *testing.T) {
	raw := []byte(`{"ip_address":"203.0.113.77","user":{"ip":"2001:db8:1234:5678:9abc::1"},"note":"ref 1234567890123 ok"}`)
	out, err := ScrubJSON(raw, ScrubConfig{TruncateIP: true})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["ip_address"] != "203.0.113.0" {
		t.Fatalf("ip = %v", got["ip_address"])
	}
	if got["user"].(map[string]any)["ip"] != "2001:db8:1234::" {
		t.Fatalf("ipv6 = %v", got["user"])
	}
	if !strings.Contains(string(out), "1234567890123") {
		t.Fatalf("non-Luhn reference was scrubbed: %s", out)
	}
}
