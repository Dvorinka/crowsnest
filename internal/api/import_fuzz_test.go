package api

import (
	"strings"
	"testing"
)

// Kuma backup import is a pure JSON parser. Beszel SQLite adoption parses a
// SQLite database through *sql.DB and database/sql, so it is covered by the
// sqlite integration tests rather than a database-free fuzz target.
func FuzzExtractKumaMonitors(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"monitorList":[{"name":"a","type":"http","url":"https://example.test","interval":60,"retryInterval":60,"maxretries":1,"accepted_statuscodes":["200-299"],"notificationIDList":{"1":true}}]}`),
		[]byte(`{"monitors":[{"name":"a","type":"http","url":"https://example.test"}]}`),
		[]byte(`[{"name":"a"},{"name":"b"}]`),
		[]byte(`{"monitorList":[],"settings":{"x":"y"}}`),
		[]byte(`{"monitorList":[{"name":"ünï✓","url":"https://example.test/日本語","description":"` + strings.Repeat("d", 1000) + `"}]}`),
		[]byte(`{"monitorList":[null,1,"x",{"name":42},{"name":"ok"}]}`),
		[]byte(`{"monitorList":{"0":{"name":"a"}}}`),
		[]byte(`{"nope":1}`),
		[]byte(`{"monitorList":[`),
		[]byte(`not json`),
		[]byte(`null`),
		[]byte(`""`),
		[]byte(``),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<18 {
			return
		}
		_, _ = extractKumaMonitors(body)
	})
}
