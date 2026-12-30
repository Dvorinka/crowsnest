package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	apperrors "github.com/Dvorinka/crowsnest/internal/errors"
	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

// SpoolEnvelope is the durable frame written to internal/spool before an
// ingest endpoint acknowledges a batch.
type SpoolEnvelope struct {
	ProjectID   string         `json:"projectId"`
	WorkspaceID string         `json:"workspaceId"`
	Source      string         `json:"source"`
	KeyID       string         `json:"keyId"`
	DedupeScope string         `json:"dedupeScope"`
	Events      []events.Event `json:"events"`
}

// EventSpooler appends validated event batches to the local disk spool and
// drains them into Postgres in order.
type EventSpooler struct {
	spool     *spool.Spool
	store     *store.Store
	log       *slog.Logger
	notify    chan struct{}
	mu        sync.Mutex
	telemetry telemetry.TelemetryStore
	metrics   *metrics.Store
	dataDir   string
}

func NewEventSpooler(sp *spool.Spool, st *store.Store, log *slog.Logger) *EventSpooler {
	if log == nil {
		log = slog.Default()
	}
	return &EventSpooler{
		spool:  sp,
		store:  st,
		log:    log,
		notify: make(chan struct{}, 1),
	}
}

// SetTelemetry attaches the optional product analytics plane, the embedded
// TSDB for web vitals, and the data directory holding replay and error blobs.
// Enrichment is skipped for nil or disabled dependencies.
func (e *EventSpooler) SetTelemetry(tel telemetry.TelemetryStore, ms *metrics.Store, dataDir string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.telemetry = tel
	e.metrics = ms
	e.dataDir = dataDir
}

func (e *EventSpooler) Enqueue(env SpoolEnvelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := e.spool.Append("events", raw); err != nil {
		return err
	}
	select {
	case e.notify <- struct{}{}:
	default:
	}
	return nil
}

func (e *EventSpooler) Run(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = e.Flush(flushCtx)
			cancel()
			return
		case <-e.notify:
			_ = e.Flush(ctx)
		case <-ticker.C:
			_ = e.Flush(ctx)
		}
	}
}

// Flush synchronously drains pending spool records into Postgres. If Postgres
// returns an error, draining stops without advancing the committed offset.
// After insert, product events, exception issues, and web vitals are written;
// any enrichment error also leaves the record spooled for an idempotent retry.
func (e *EventSpooler) Flush(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.spool.Drain(ctx, func(rec spool.Record) error {
		if rec.Stream != "events" {
			return nil
		}
		var env SpoolEnvelope
		if err := json.Unmarshal(rec.Payload, &env); err != nil {
			e.log.Error("corrupt spool envelope skipped", "error", err)
			return nil
		}
		if env.ProjectID == "" || len(env.Events) == 0 {
			return nil
		}
		writeCtx := store.WithProject(store.WithWorkspace(ctx, env.WorkspaceID), env.ProjectID)
		_, err := e.store.ForProject(env.ProjectID).InsertEvents(writeCtx, env.Source, env.KeyID, env.DedupeScope, env.Events)
		if err != nil {
			e.log.Error("spool drain insert failed", "error", err, "project", env.ProjectID, "source", env.Source)
			return err
		}
		if err := e.enrich(writeCtx, env); err != nil {
			e.log.Error("spool enrichment failed", "error", err, "project", env.ProjectID, "source", env.Source)
			return err
		}
		return nil
	})
	if err != nil && !errors.Is(err, spool.ErrClosed) && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (e *EventSpooler) enrich(ctx context.Context, env SpoolEnvelope) error {
	if e.telemetry != nil && e.telemetry.Enabled() && e.telemetry.Available(ctx) {
		batch := make([]telemetry.ProductEvent, 0, len(env.Events))
		for _, ev := range env.Events {
			batch = append(batch, productEvent(env, ev))
		}
		if err := e.telemetry.InsertProductEvents(ctx, batch); err != nil {
			return fmt.Errorf("insert product events: %w", err)
		}
	}
	var errorSpool *apperrors.SentrySpool
	for _, ev := range env.Events {
		if ev.Name != "$exception" {
			continue
		}
		if errorSpool == nil {
			sp, err := openSentrySpoolDir(e.dataDir)
			if err != nil {
				return fmt.Errorf("open error spool: %w", err)
			}
			errorSpool = sp
		}
		sentryID, payload := posthogException(env, ev)
		rec := apperrors.SentryRecord{
			ProjectID:   env.ProjectID,
			WorkspaceID: env.WorkspaceID,
			Source:      "posthog",
			Kind:        "event",
			EventID:     sentryID,
			ReceivedAt:  time.Now().UTC(),
			Payload:     payload,
		}
		if err := errorSpool.Append(rec); err != nil {
			return fmt.Errorf("append exception event: %w", err)
		}
	}
	if e.metrics != nil {
		samples, metas := webVitalSamples(env)
		if len(samples) > 0 {
			if _, err := e.metrics.WriteSamples(ctx, env.ProjectID, samples, metas); err != nil {
				return fmt.Errorf("write web vitals: %w", err)
			}
		}
	}
	return nil
}

func fallbackEventID(projectID string, ev events.Event) string {
	sum := sha256.Sum256([]byte(projectID + "\x00" + ev.Name + "\x00" + strconv.FormatInt(ev.Time.UnixNano(), 10) + "\x00" + ev.DistinctID + "\x00" + string(encodeSpoolJSON(ev.Props))))
	return hex.EncodeToString(sum[:16])
}

func encodeSpoolJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

func flattenProps(props map[string]any) map[string]string {
	out := make(map[string]string, len(props))
	for k, v := range props {
		switch x := v.(type) {
		case nil:
			continue
		case string:
			out[k] = x
		case json.Number:
			out[k] = x.String()
		default:
			if raw, err := json.Marshal(x); err == nil {
				out[k] = string(raw)
			}
		}
	}
	return out
}

func stringProp(props map[string]any, key string) string {
	if v, ok := props[key].(string); ok {
		return v
	}
	return ""
}

func mapProp(props map[string]any, key string) map[string]string {
	m, _ := props[key].(map[string]any)
	if len(m) == 0 {
		return nil
	}
	return flattenProps(m)
}

func isAliasEvent(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "$alias", "$create_alias", "alias":
		return true
	}
	return false
}

func productEvent(env SpoolEnvelope, ev events.Event) telemetry.ProductEvent {
	id := ev.DedupeID
	if id == "" {
		id = fallbackEventID(env.ProjectID, ev)
	}
	alias := stringProp(ev.Props, "$anon_distinct_id")
	if alias == "" && isAliasEvent(ev.Name) {
		alias = firstNonEmpty(stringProp(ev.Props, "$distinct_id"), stringProp(ev.Props, "distinct_id"), ev.DistinctID)
	}
	personID := ""
	if ev.DistinctID != "" {
		personID = telemetry.PersonID(env.ProjectID, ev.DistinctID)
	}
	return telemetry.ProductEvent{
		EventID:           id,
		ProjectID:         env.ProjectID,
		WorkspaceID:       env.WorkspaceID,
		Event:             ev.Name,
		DistinctID:        ev.DistinctID,
		PersonID:          personID,
		Timestamp:         ev.Time,
		Properties:        flattenProps(ev.Props),
		SetProperties:     mapProp(ev.Props, "$set"),
		SetOnceProperties: mapProp(ev.Props, "$set_once"),
		AliasDistinctID:   alias,
		Source:            env.Source,
	}
}

func sentryEventID(projectID string, ev events.Event) string {
	raw := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(ev.DedupeID, "-", "")))
	if len(raw) == 32 {
		ok := true
		for _, r := range raw {
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
				ok = false
				break
			}
		}
		if ok {
			return raw
		}
	}
	sum := sha256.Sum256([]byte(projectID + "\x00posthog\x00" + fallbackEventID(projectID, ev)))
	return hex.EncodeToString(sum[:16])
}

func propStringAny(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func sentryFrames(v any) []map[string]any {
	var out []map[string]any
	add := func(item any) {
		m, ok := item.(map[string]any)
		if !ok {
			return
		}
		frame := map[string]any{}
		filename := firstNonEmpty(propStringAny(m["filename"]), propStringAny(m["abs_path"]), propStringAny(m["file"]), propStringAny(m["module"]))
		fn := firstNonEmpty(propStringAny(m["function"]), propStringAny(m["symbol"]), propStringAny(m["method"]))
		if filename != "" {
			frame["filename"] = filename
		}
		if fn != "" {
			frame["function"] = fn
		}
		if n, ok := propInt(m["lineno"], m["line"], m["lineNumber"], m["line_number"]); ok {
			frame["lineno"] = n
		}
		if n, ok := propInt(m["colno"], m["column"], m["columnNumber"], m["column_number"]); ok {
			frame["colno"] = n
		}
		if inApp, ok := m["in_app"].(bool); ok {
			frame["in_app"] = inApp
		}
		if len(frame) > 0 {
			out = append(out, frame)
		}
	}
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			add(item)
		}
	case map[string]any:
		if list, ok := x["frames"].([]any); ok {
			for _, item := range list {
				add(item)
			}
		} else if list, ok := x["stacktrace"].([]any); ok {
			for _, item := range list {
				add(item)
			}
		}
	case string:
		// Plain stack strings are kept as a single frame line list so the issue
		// still carries its stack instead of dropping it.
		for _, line := range strings.Split(strings.TrimSpace(x), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				out = append(out, map[string]any{"function": line})
			}
		}
	}
	return out
}

func propInt(values ...any) (int, bool) {
	for _, v := range values {
		switch x := v.(type) {
		case float64:
			if x == math.Trunc(x) {
				return int(x), true
			}
		case int:
			return x, true
		case int64:
			return int(x), true
		case json.Number:
			if n, err := x.Int64(); err == nil {
				return int(n), true
			}
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func exceptionValues(props map[string]any) []map[string]any {
	var out []map[string]any
	add := func(v any) {
		switch x := v.(type) {
		case map[string]any:
			typ := firstNonEmpty(propStringAny(x["type"]), propStringAny(x["name"]))
			val := firstNonEmpty(propStringAny(x["value"]), propStringAny(x["message"]))
			entry := map[string]any{"type": firstNonEmpty(typ, "Exception"), "value": val}
			if frames := sentryFrames(x["stacktrace"]); len(frames) > 0 {
				entry["stacktrace"] = map[string]any{"frames": frames}
			} else if frames := sentryFrames(x["stack"]); len(frames) > 0 {
				entry["stacktrace"] = map[string]any{"frames": frames}
			}
			out = append(out, entry)
		case string:
			if strings.TrimSpace(x) != "" {
				out = append(out, map[string]any{"type": "Exception", "value": x})
			}
		}
	}
	switch list := props["$exception_list"].(type) {
	case []any:
		for _, item := range list {
			add(item)
		}
	default:
		if v, ok := props["$exception_list"]; ok {
			add(v)
		}
	}
	if len(out) == 0 {
		if v, ok := props["$exception"]; ok {
			add(v)
		}
	}
	if len(out) == 0 {
		val := firstNonEmpty(stringProp(props, "$exception_value"), stringProp(props, "message"), stringProp(props, "error"))
		if val == "" {
			val = "Exception"
		}
		out = append(out, map[string]any{"type": firstNonEmpty(stringProp(props, "$exception_type"), "Exception"), "value": val})
	}
	if _, exists := out[0]["stacktrace"]; !exists {
		frames := sentryFrames(props["stacktrace"])
		if len(frames) == 0 {
			frames = sentryFrames(props["stack"])
		}
		if len(frames) > 0 {
			out[0]["stacktrace"] = map[string]any{"frames": frames}
		}
	}
	return out
}

func posthogException(env SpoolEnvelope, ev events.Event) (string, json.RawMessage) {
	id := sentryEventID(env.ProjectID, ev)
	props := ev.Props
	values := exceptionValues(props)
	message := firstNonEmpty(stringProp(props, "$exception_value"), propStringAny(values[0]["value"]), stringProp(props, "message"), "Exception")
	level := strings.ToLower(firstNonEmpty(stringProp(props, "$exception_level"), stringProp(props, "level"), "error"))
	platform := firstNonEmpty(stringProp(props, "platform"), stringProp(props, "$exception_platform"), "web")
	tags := map[string]any{"event": "$exception", "source": "posthog"}
	if level != "" {
		tags["level"] = level
	}
	if mapped, ok := props["$tags"].(map[string]any); ok {
		for k, v := range mapped {
			if s := propStringAny(v); s != "" {
				tags[k] = s
			}
		}
	}
	if distinct := ev.DistinctID; distinct != "" {
		tags["distinct_id"] = distinct
	}
	user := map[string]any{}
	if ev.DistinctID != "" {
		user["id"] = ev.DistinctID
	}
	payload := map[string]any{
		"event_id":  id,
		"timestamp": ev.Time.UTC().Format(time.RFC3339Nano),
		"platform":  platform,
		"level":     level,
		"message":   message,
		"exception": map[string]any{"values": values},
		"tags":      tags,
		"user":      user,
		"sdk":       map[string]any{"name": "crowsnest-posthog"},
	}
	if env.Source != "" {
		payload["logger"] = env.Source
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return id, json.RawMessage(`{}`)
	}
	return id, raw
}

func propFloat(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case float32:
		f = float64(x)
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case json.Number:
		var err error
		f, err = x.Float64()
		if err != nil {
			return 0, false
		}
	case string:
		var err error
		f, err = strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return f, true
}

func webVitalMetricName(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	switch m := strings.ToLower(strings.TrimSpace(s)); m {
	case "lcp", "inp", "cls", "fcp", "ttfb":
		return m
	}
	return ""
}

// extractWebVitals returns 0..5 metric samples from one product event. It
// accepts the pageview snippet's {metric,value} shape and PostHog's
// $web_vitals_<metric>_value properties.
func extractWebVitals(ev events.Event) (map[string]float64, string) {
	if ev.Props == nil {
		return nil, ""
	}
	eligible := ev.Name == "$web_vitals" || ev.Name == "$performance"
	if v, ok := ev.Props["$web_vitals"]; ok && v != nil {
		eligible = true
	}
	if !eligible {
		return nil, ""
	}
	page := firstNonEmpty(
		propStringAny(ev.Props["page"]),
		propStringAny(ev.Props["$pathname"]),
		propStringAny(ev.Props["$current_url"]),
		propStringAny(ev.Props["path"]),
	)
	page = strings.ReplaceAll(page, "\x00", "")
	if utf8.RuneCountInString(page) > 200 {
		page = string([]rune(page)[:200])
	}
	if page == "" {
		page = "/"
	}
	found := map[string]float64{}
	if metric := firstNonEmpty(webVitalMetricName(ev.Props["metric"]), webVitalMetricName(ev.Props["name"])); metric != "" {
		if value, ok := propFloat(firstNonNil(ev.Props["value"], ev.Props["metric_value"])); ok {
			found[metric] = value
		}
	}
	lower := make(map[string]any, len(ev.Props))
	for k, v := range ev.Props {
		lower[strings.ToLower(k)] = v
	}
	for _, metric := range []string{"lcp", "inp", "cls", "fcp", "ttfb"} {
		if _, exists := found[metric]; exists {
			continue
		}
		for _, key := range []string{
			"$web_vitals_" + metric + "_value", "$web_vitals_" + metric,
			"web_vitals_" + metric + "_value", "web_vitals_" + metric,
			"$web_vital_" + metric + "_value", metric + "_value", metric,
		} {
			if v, ok := lower[key]; ok {
				if f, ok := propFloat(v); ok {
					found[metric] = f
					break
				}
			}
		}
	}
	if nested, ok := lower["$web_vitals"].(map[string]any); ok {
		for k, v := range nested {
			lk := strings.ToLower(strings.TrimSpace(k))
			for _, metric := range []string{"lcp", "inp", "cls", "fcp", "ttfb"} {
				if _, exists := found[metric]; exists {
					continue
				}
				if lk == metric || lk == metric+"_value" {
					if f, ok := propFloat(v); ok {
						found[metric] = f
					}
				}
			}
		}
	}
	if len(found) == 0 {
		return nil, ""
	}
	return found, page
}

func firstNonNil(values ...any) any {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func webVitalSamples(env SpoolEnvelope) ([]metrics.Sample, []metrics.MetricMetadata) {
	var samples []metrics.Sample
	usedMS, usedCLS := false, false
	for _, ev := range env.Events {
		found, page := extractWebVitals(ev)
		if len(found) == 0 {
			continue
		}
		ts := ev.Time.UnixMilli()
		for _, metric := range []string{"lcp", "inp", "cls", "fcp", "ttfb"} {
			value, ok := found[metric]
			if !ok {
				continue
			}
			if metric == "cls" {
				samples = append(samples, metrics.Sample{
					Labels: []metrics.Label{
						{Name: "__name__", Value: "crowsnest_web_vitals_cls"},
						{Name: "page", Value: page},
					},
					TimestampMS: ts,
					Value:       value,
				})
				usedCLS = true
				continue
			}
			samples = append(samples, metrics.Sample{
				Labels: []metrics.Label{
					{Name: "__name__", Value: "crowsnest_web_vitals_ms"},
					{Name: "metric", Value: metric},
					{Name: "page", Value: page},
				},
				TimestampMS: ts,
				Value:       value,
			})
			usedMS = true
		}
	}
	var metas []metrics.MetricMetadata
	if usedMS {
		metas = append(metas, metrics.MetricMetadata{
			MetricFamilyName: "crowsnest_web_vitals_ms", Type: "gauge",
			Help: "Web vital timing in milliseconds, by metric and page.", Unit: "ms",
		})
	}
	if usedCLS {
		metas = append(metas, metrics.MetricMetadata{
			MetricFamilyName: "crowsnest_web_vitals_cls", Type: "gauge",
			Help: "Cumulative layout shift score, by page.",
		})
	}
	return samples, metas
}

func (e *EventSpooler) Stats() spool.Stats {
	return e.spool.Stats()
}

// Spool returns the underlying disk spool so callers can avoid double-counting
// when tests share a single spool between EventSpooler and SpoolWriter.
func (e *EventSpooler) Spool() *spool.Spool {
	if e == nil {
		return nil
	}
	return e.spool
}
