package api

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMapKumaMonitorHTTP(t *testing.T) {
	raw := mustJSON(t, `{"name":"Site","type":"https","url":"https://example.com/health","interval":120,"timeout":20,"maxretries":2,"active":true,"accepted_statuscodes":["200-299"],"headers":"{\"X-Test\":\"1\"}","method":"GET"}`)
	src := mapKumaMonitor(raw)
	if src.Reason != "" {
		t.Fatalf("reason: %s", src.Reason)
	}
	m := src.Monitor
	if m.Type != "http" || m.Target != "https://example.com/health" || m.IntervalSeconds != 120 || m.Retries != 2 {
		t.Fatalf("mapped: %+v", m)
	}
	if !strings.Contains(string(m.Config), `"X-Test":"1"`) || !strings.Contains(string(m.Config), `200-299`) {
		t.Fatalf("config: %s", m.Config)
	}
}

func TestMapKumaMonitorTypes(t *testing.T) {
	keyword := mapKumaMonitor(mustJSON(t, `{"name":"K","type":"keyword","url":"https://example.com","keywords":"[{\"value\":\"ok\",\"invert\":false}]"}`))
	if keyword.Reason != "" || keyword.Monitor.Type != "keyword" || !strings.Contains(string(keyword.Monitor.Config), `"keyword":"ok"`) {
		t.Fatalf("keyword: %+v reason %q", keyword.Monitor, keyword.Reason)
	}
	jsonQ := mapKumaMonitor(mustJSON(t, `{"name":"J","type":"json-query","url":"https://example.com/j","json_path":"$.status","expectedValue":"up"}`))
	if jsonQ.Monitor.Type != "json" || !strings.Contains(string(jsonQ.Monitor.Config), `"jsonPath":"$.status"`) {
		t.Fatalf("json: %+v reason %q", jsonQ.Monitor, jsonQ.Reason)
	}
	port := mapKumaMonitor(mustJSON(t, `{"name":"P","type":"port","hostname":"db.example.com","port":5432}`))
	if port.Monitor.Type != "tcp" || port.Monitor.Target != "db.example.com" || !strings.Contains(string(port.Monitor.Config), `"port":5432`) {
		t.Fatalf("port: %+v reason %q", port.Monitor, port.Reason)
	}
	dnsM := mapKumaMonitor(mustJSON(t, `{"name":"D","type":"dns","hostname":"example.com","dns_resolve_type":"MX","dns_expected":"mail.example.com"}`))
	if dnsM.Monitor.Type != "dns" || !strings.Contains(string(dnsM.Monitor.Config), `"recordType":"MX"`) || !strings.Contains(string(dnsM.Monitor.Config), `"expected":"mail.example.com"`) {
		t.Fatalf("dns: %+v reason %q", dnsM.Monitor, dnsM.Reason)
	}
	basic := mapKumaMonitor(mustJSON(t, `{"name":"A","type":"http","url":"https://example.com","authMethod":"basic","username":"u","password":"p"}`))
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("u:p"))
	if !strings.Contains(string(basic.Monitor.Config), want) {
		t.Fatalf("basic auth config: %s want %s", basic.Monitor.Config, want)
	}
}

func TestMapKumaMonitorSkips(t *testing.T) {
	for _, raw := range []string{
		`{"name":"S","type":"steam","url":"x"}`,
		`{"name":"G","type":"gamedig","url":"x"}`,
		`{"name":"I","type":"http","url":"https://example.com","upsideDown":true}`,
		`{"type":"http","url":"https://example.com"}`,
	} {
		src := mapKumaMonitor(mustJSON(t, raw))
		if src.Reason == "" {
			t.Fatalf("%s unexpectedly imported: %+v", raw, src.Monitor)
		}
	}
}

func TestExtractKumaMonitorsShapes(t *testing.T) {
	for _, body := range []string{
		`{"monitorList":[{"name":"a"}]}`,
		`{"monitors":[{"name":"a"}]}`,
		`[{"name":"a"}]`,
	} {
		list, err := extractKumaMonitors([]byte(body))
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: %v %v", body, list, err)
		}
	}
	if _, err := extractKumaMonitors([]byte(`{"nope":1}`)); err == nil {
		t.Fatal("shape without monitors must fail")
	}
}
