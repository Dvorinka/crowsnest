package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"text/tabwriter"
)

// writeResponse renders an API response for a terminal or --json automation.
func writeResponse(w io.Writer, raw []byte, contentType string, jsonMode bool, status int) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		if jsonMode {
			_, err := fmt.Fprintf(w, "{\"ok\":true,\"status\":%d}\n", status)
			return err
		}
		return nil
	}
	if strings.Contains(contentType, "application/json") || json.Valid(trimmed) {
		var value any
		if err := json.Unmarshal(trimmed, &value); err != nil {
			_, err = w.Write(append(trimmed, '\n'))
			return err
		}
		value = redactCLIValue(value)
		if jsonMode {
			return writeJSON(w, value)
		}
		return writeHuman(w, value)
	}
	_, err := w.Write(raw)
	return err
}

var cliSecretKeys = map[string]bool{
	"token": true, "pushtoken": true, "password": true, "passwd": true, "secret": true,
	"accesstoken": true, "apikey": true, "authorization": true, "cookie": true, "headers": true,
	"bearertoken": true, "webhooksecret": true, "privatekey": true, "clientsecret": true,
}

// redactCLIValue withholds secrets and monitor config from terminal output so
// copies and logs of CLI output never carry credentials. Field names stay
// stable; only sensitive values are replaced.
func redactCLIValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		isMonitor := x["target"] != nil && x["type"] != nil && x["name"] != nil && (x["status"] != nil || x["intervalSeconds"] != nil)
		out := make(map[string]any, len(x))
		for k, val := range x {
			lk := strings.ToLower(k)
			if isMonitor && lk == "config" {
				out[k] = "(withheld)"
				continue
			}
			if cliSecretKeys[lk] && val != nil {
				out[k] = "(hidden)"
				continue
			}
			out[k] = redactCLIValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = redactCLIValue(item)
		}
		return out
	default:
		return v
	}
}

func writeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

// writeHuman prints a compact table when the payload has one obvious list,
// otherwise indented JSON. Stable field names are preserved either way.
func writeHuman(w io.Writer, value any) error {
	if obj, ok := value.(map[string]any); ok {
		if listKey, rows, ok := singleList(obj); ok {
			if tableRows(w, listKey, rows) {
				return nil
			}
		}
	}
	return writePrettyJSON(w, value)
}

func writePrettyJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

func singleList(obj map[string]any) (string, []any, bool) {
	keys := make([]string, 0, len(obj))
	for k, v := range obj {
		if list, ok := v.([]any); ok {
			keys = append(keys, k)
			_ = list
		}
	}
	sort.Strings(keys)
	// Prefer the main collection key when a response also carries metadata lists.
	preferred := []string{"domains", "monitors", "incidents", "issues", "alerts", "silences", "hosts", "dashboards", "traces", "logs", "events", "conversations", "statusPages", "rules", "tasks", "connections", "guests", "entries", "items", "keys", "schedules", "policies", "channels", "webhooks", "data"}
	for _, key := range preferred {
		if v, ok := obj[key].([]any); ok {
			return key, v, true
		}
	}
	if len(keys) == 1 {
		if v, ok := obj[keys[0]].([]any); ok {
			return keys[0], v, true
		}
	}
	return "", nil, false
}

func tableRows(w io.Writer, key string, rows []any) bool {
	if len(rows) == 0 {
		fmt.Fprintf(w, "%s: 0 rows\n", key)
		return true
	}
	if len(rows) > 50 {
		rows = rows[:50]
		fmt.Fprintf(w, "%s: showing first 50 rows; use --json for the full response\n", key)
	}
	first, ok := rows[0].(map[string]any)
	if !ok {
		return false
	}
	columns := make([]string, 0, len(first))
	for k, v := range first {
		switch v.(type) {
		case string, float64, bool, nil:
			columns = append(columns, k)
		}
	}
	if len(columns) == 0 {
		return false
	}
	priority := []string{"id", "name", "title", "status", "state", "type", "target", "level", "monitorName", "severity", "createdAt", "updatedAt", "lastSeenAt", "lastCheckAt", "startedAt", "resolvedAt"}
	ordered := []string{}
	for _, p := range priority {
		for _, c := range columns {
			if c == p {
				ordered = append(ordered, p)
			}
		}
	}
	for _, c := range columns {
		if !contains(ordered, c) && len(ordered) < 8 {
			ordered = append(ordered, c)
		}
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	headers := make([]string, len(ordered))
	for i, c := range ordered {
		headers[i] = headerLabel(c)
	}
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	for _, row := range rows {
		obj, _ := row.(map[string]any)
		cells := make([]string, len(ordered))
		for i, c := range ordered {
			cells[i] = cellString(obj[c])
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	return tw.Flush() == nil
}

func headerLabel(key string) string {
	var b strings.Builder
	for i, r := range key {
		if i == 0 && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		} else if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func cellString(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		s := strings.ReplaceAll(x, "\n", " ")
		s = strings.ReplaceAll(s, "\t", " ")
		if len(s) > 64 {
			return s[:61] + "..."
		}
		return s
	case float64:
		return fmt.Sprintf("%g", x)
	case bool:
		return fmt.Sprintf("%t", x)
	default:
		return fmt.Sprint(x)
	}
}

func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

// streamSSE relays server-sent events line by line. maxEvents stops after N
// events for scripts and tests; zero waits until the context is cancelled.
func streamSSE(w io.Writer, body io.Reader, jsonMode bool, maxEvents int) error {
	dec := newSSEDecoder(body)
	count := 0
	for {
		event, data, err := dec.next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if data == "" {
			continue
		}
		count++
		if jsonMode {
			if err := writeJSON(w, map[string]any{"event": event, "data": json.RawMessage(data), "sequence": count}); err != nil {
				return err
			}
		} else {
			label := event
			if label == "" {
				label = "event"
			}
			fmt.Fprintf(w, "[%s] %s\n", label, data)
		}
		if maxEvents > 0 && count >= maxEvents {
			return nil
		}
	}
}

type sseDecoder struct {
	r    io.Reader
	buf  []byte
	done bool
}

func newSSEDecoder(r io.Reader) *sseDecoder {
	return &sseDecoder{r: r}
}

func (d *sseDecoder) next() (string, string, error) {
	var event string
	var data []string
	for {
		line, eof, err := d.readLine()
		if err != nil {
			return "", "", err
		}
		if eof && line == "" {
			if len(data) > 0 || event != "" {
				return event, strings.Join(data, "\n"), nil
			}
			return "", "", io.EOF
		}
		if line == "" {
			if len(data) > 0 || event != "" {
				return event, strings.Join(data, "\n"), nil
			}
			if eof {
				return "", "", io.EOF
			}
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
		if eof {
			return event, strings.Join(data, "\n"), nil
		}
	}
}

func (d *sseDecoder) readLine() (string, bool, error) {
	for {
		if i := bytes.IndexByte(d.buf, '\n'); i >= 0 {
			line := strings.TrimSuffix(string(d.buf[:i]), "\r")
			d.buf = d.buf[i+1:]
			return line, false, nil
		}
		chunk := make([]byte, 4096)
		n, err := d.r.Read(chunk)
		if n > 0 {
			d.buf = append(d.buf, chunk[:n]...)
			continue
		}
		if err == io.EOF {
			line := strings.TrimSuffix(string(d.buf), "\r")
			d.buf = nil
			return line, true, nil
		}
		if err != nil {
			return "", false, err
		}
	}
}

var _ = http.StatusOK
