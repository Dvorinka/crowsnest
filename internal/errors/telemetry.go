package errors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

type sentryTransactionPayload struct {
	EventID        string            `json:"event_id"`
	Transaction    string            `json:"transaction"`
	Platform       string            `json:"platform"`
	Environment    string            `json:"environment"`
	Release        string            `json:"release"`
	StartTimestamp any               `json:"start_timestamp"`
	Timestamp      any               `json:"timestamp"`
	Tags           map[string]any    `json:"tags"`
	Contexts       sentryTxContexts  `json:"contexts"`
	Spans          []sentryChildSpan `json:"spans"`
	Request        map[string]any    `json:"request"`
	SDK            map[string]any    `json:"sdk"`
}

type sentryTxContexts struct {
	Trace sentryTraceCtx `json:"trace"`
}

type sentryTraceCtx struct {
	TraceID      string         `json:"trace_id"`
	SpanID       string         `json:"span_id"`
	ParentSpanID string         `json:"parent_span_id"`
	Op           string         `json:"op"`
	Description  string         `json:"description"`
	Status       string         `json:"status"`
	Data         map[string]any `json:"data"`
}

type sentryChildSpan struct {
	TraceID        string         `json:"trace_id"`
	SpanID         string         `json:"span_id"`
	ParentSpanID   string         `json:"parent_span_id"`
	Op             string         `json:"op"`
	Description    string         `json:"description"`
	Status         string         `json:"status"`
	StartTimestamp any            `json:"start_timestamp"`
	Timestamp      any            `json:"timestamp"`
	Data           map[string]any `json:"data"`
}

type sentryLogItem struct {
	Timestamp  any             `json:"timestamp"`
	Level      string          `json:"level"`
	Severity   string          `json:"severity"`
	Body       string          `json:"body"`
	Message    string          `json:"message"`
	TraceID    string          `json:"trace_id"`
	SpanID     string          `json:"span_id"`
	Service    string          `json:"service"`
	Attributes map[string]any  `json:"attributes"`
	Items      []sentryLogItem `json:"items"`
}

func (d *Drainer) telemetryReady() bool {
	return d.Telemetry != nil && d.Telemetry.Enabled() && d.TelemetryWriter != nil
}

func (d *Drainer) processTransaction(ctx context.Context, scoped *store.Store, rec SentryRecord) error {
	if !d.telemetryReady() {
		return nil
	}
	var tx sentryTransactionPayload
	if err := json.Unmarshal(rec.Payload, &tx); err != nil {
		d.log().Warn("sentry transaction skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	traceID := normalizeHexID(tx.Contexts.Trace.TraceID, 32, rec.EventID+":trace")
	rootSpanID := normalizeHexID(tx.Contexts.Trace.SpanID, 16, rec.EventID+":root")
	parentSpanID := ""
	if strings.TrimSpace(tx.Contexts.Trace.ParentSpanID) != "" {
		parentSpanID = normalizeHexID(tx.Contexts.Trace.ParentSpanID, 16, tx.Contexts.Trace.ParentSpanID)
	}
	service := sentryServiceName(tx)
	resAttrs := map[string]string{"service.name": service, "crowsnest.source": "sentry"}
	if tx.Environment != "" {
		resAttrs["deployment.environment"] = tx.Environment
	}
	if tx.Release != "" {
		resAttrs["service.version"] = tx.Release
	}
	if lang := sentryLanguage(tx.Platform); lang != "" {
		resAttrs["telemetry.sdk.language"] = lang
	}
	start := parseTelemetryTime(tx.StartTimestamp, rec.ReceivedAt)
	end := parseTelemetryTime(tx.Timestamp, start)
	if end.Before(start) {
		end = start
	}
	rootAttrs := sentrySpanAttrs(tx.Contexts.Trace.Op, tx.Contexts.Trace.Description, tx.Contexts.Trace.Data, tx.Tags)
	if tx.Transaction != "" && rootAttrs["http.route"] == "" && strings.Contains(tx.Transaction, "/") {
		rootAttrs["http.route"] = tx.Transaction
	}
	rootName := firstNonEmptyString(tx.Transaction, tx.Contexts.Trace.Description, tx.Contexts.Trace.Op, "transaction")
	rootWritten := "server"
	root := telemetry.TraceRecord{
		Timestamp:          start,
		TraceID:            traceID,
		SpanID:             rootSpanID,
		ParentSpanID:       parentSpanID,
		SpanName:           truncateStr(rootName, 500),
		SpanKind:           rootWritten,
		EffectiveKind:      rootWritten,
		ServiceName:        truncateStr(service, 200),
		ResourceAttributes: resAttrs,
		ScopeName:          "sentry",
		SpanAttributes:     rootAttrs,
		Duration:           end.Sub(start).Nanoseconds(),
		StatusCode:         sentryStatusCode(tx.Contexts.Trace.Status),
		StatusMessage:      truncateStr(tx.Contexts.Trace.Status, 200),
		ProjectID:          rec.ProjectID,
		WorkspaceID:        rec.WorkspaceID,
	}
	spans := make([]telemetry.TraceRecord, 0, 1+len(tx.Spans))
	spans = append(spans, root)
	for i, sp := range tx.Spans {
		sid := normalizeHexID(sp.SpanID, 16, rec.EventID+":"+strconv.Itoa(i))
		pid := rootSpanID
		if strings.TrimSpace(sp.ParentSpanID) != "" {
			pid = normalizeHexID(sp.ParentSpanID, 16, sp.ParentSpanID)
		}
		tid := traceID
		if strings.TrimSpace(sp.TraceID) != "" {
			tid = normalizeHexID(sp.TraceID, 32, sp.TraceID)
		}
		spStart := parseTelemetryTime(sp.StartTimestamp, start)
		spEnd := parseTelemetryTime(sp.Timestamp, spStart)
		if spEnd.Before(spStart) {
			spEnd = spStart
		}
		attrs := sentrySpanAttrs(sp.Op, sp.Description, sp.Data, nil)
		name := firstNonEmptyString(sp.Description, sp.Op, "span")
		eff := telemetry.EffectiveKind("unspecified", attrs, pid == "")
		spans = append(spans, telemetry.TraceRecord{
			Timestamp:          spStart,
			TraceID:            tid,
			SpanID:             sid,
			ParentSpanID:       pid,
			SpanName:           truncateStr(name, 500),
			SpanKind:           "unspecified",
			EffectiveKind:      eff,
			ServiceName:        truncateStr(service, 200),
			ResourceAttributes: resAttrs,
			ScopeName:          "sentry",
			SpanAttributes:     attrs,
			Duration:           spEnd.Sub(spStart).Nanoseconds(),
			StatusCode:         sentryStatusCode(sp.Status),
			StatusMessage:      truncateStr(sp.Status, 200),
			ProjectID:          rec.ProjectID,
			WorkspaceID:        rec.WorkspaceID,
		})
	}
	d.enrichSpansWithEntities(ctx, spans)
	if err := d.TelemetryWriter.AppendTraces(telemetry.SpanEnvelope{
		ProjectID: rec.ProjectID, WorkspaceID: rec.WorkspaceID, Source: "sentry", Spans: spans,
	}); err != nil {
		return err
	}
	_ = scoped.RecordIngestSourceStats(ctx, "sentry_traces", int64(len(spans)), 0, "")
	return nil
}

func (d *Drainer) enrichSpansWithEntities(ctx context.Context, spans []telemetry.TraceRecord) {
	if d.Entities == nil {
		return
	}
	serviceIDs := map[string]string{}
	for i := range spans {
		svc := spans[i].ServiceName
		serviceID := ""
		if svc != "" {
			if id, ok := serviceIDs[svc]; ok {
				serviceID = id
			} else if ent, err := d.Entities.UpsertEntity(ctx, "", "service", svc, svc, nil); err == nil && ent.ID != "" {
				serviceID = ent.ID
				serviceIDs[svc] = ent.ID
			}
			if serviceID != "" {
				spans[i].EntityIDs = appendUniqueStr(spans[i].EntityIDs, serviceID)
			}
		}
		if spans[i].EffectiveKind == "client" || spans[i].EffectiveKind == "producer" {
			if dep, ok := telemetry.DeriveDependency(spans[i].SpanAttributes); ok {
				if ent, err := d.Entities.ResolveDependencyEntity(ctx, dep.Type, dep.Key(), dep.Target); err == nil && ent.ID != "" {
					spans[i].DependencyType = dep.Type
					spans[i].DependencySystem = dep.System
					spans[i].DependencyTarget = dep.Target
					spans[i].DependencyEntityID = ent.ID
					spans[i].EntityIDs = appendUniqueStr(spans[i].EntityIDs, ent.ID)
					if serviceID != "" {
						_ = d.Entities.LinkEntities(ctx, serviceID, ent.ID, "calls", "sentry")
					}
				}
			}
		}
	}
}

func (d *Drainer) processLog(ctx context.Context, scoped *store.Store, rec SentryRecord) error {
	if !d.telemetryReady() {
		return nil
	}
	var item sentryLogItem
	if err := json.Unmarshal(rec.Payload, &item); err != nil {
		d.log().Warn("sentry log skipped", "error", err, "project", rec.ProjectID)
		return nil
	}
	items := item.Items
	if len(items) == 0 {
		items = []sentryLogItem{item}
	}
	out := make([]telemetry.LogRecord, 0, len(items))
	for _, entry := range items {
		body := firstNonEmptyString(entry.Body, entry.Message)
		if body == "" {
			continue
		}
		sevText, sevNum := normalizeSeverity(firstNonEmptyString(entry.Level, entry.Severity))
		attrs := map[string]string{"crowsnest.source": "sentry"}
		for k, v := range entry.Attributes {
			if s := stringifyAny(v); s != "" {
				attrs[k] = s
			}
		}
		svc := firstNonEmptyString(entry.Service, attrs["service.name"], attrs["service"], "sentry")
		resAttrs := map[string]string{"service.name": svc, "crowsnest.source": "sentry"}
		out = append(out, telemetry.LogRecord{
			Timestamp:          parseTelemetryTime(entry.Timestamp, rec.ReceivedAt),
			TraceID:            cleanHexOptional(entry.TraceID, 32),
			SpanID:             cleanHexOptional(entry.SpanID, 16),
			SeverityText:       sevText,
			SeverityNumber:     sevNum,
			ServiceName:        truncateStr(svc, 200),
			Body:               truncateStr(body, 16000),
			ResourceAttributes: resAttrs,
			ScopeName:          "sentry",
			LogAttributes:      attrs,
			ProjectID:          rec.ProjectID,
			WorkspaceID:        rec.WorkspaceID,
		})
	}
	if len(out) == 0 {
		return nil
	}
	if err := d.TelemetryWriter.AppendLogs(telemetry.LogEnvelope{
		ProjectID: rec.ProjectID, WorkspaceID: rec.WorkspaceID, Source: "sentry", Logs: out,
	}); err != nil {
		return err
	}
	_ = scoped.RecordIngestSourceStats(ctx, "sentry_logs", int64(len(out)), 0, "")
	return nil
}

func sentryServiceName(tx sentryTransactionPayload) string {
	for _, key := range []string{"service", "service.name", "app"} {
		if v := stringifyAny(tx.Tags[key]); v != "" {
			return v
		}
	}
	if tx.Platform != "" {
		return tx.Platform
	}
	return "sentry"
}

func sentryLanguage(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "go", "golang":
		return "go"
	case "node", "javascript":
		return "javascript"
	case "python":
		return "python"
	case "java":
		return "java"
	case "dotnet", "csharp":
		return "dotnet"
	case "ruby":
		return "ruby"
	case "php":
		return "php"
	case "rust":
		return "rust"
	default:
		return ""
	}
}

func sentrySpanAttrs(op, desc string, data, tags map[string]any) map[string]string {
	attrs := map[string]string{}
	for k, v := range tags {
		if s := stringifyAny(v); s != "" {
			attrs[k] = s
		}
	}
	for k, v := range data {
		if s := stringifyAny(v); s != "" {
			attrs[k] = s
		}
	}
	opLow := strings.ToLower(strings.TrimSpace(op))
	if opLow != "" {
		attrs["sentry.op"] = opLow
	}
	switch {
	case strings.HasPrefix(opLow, "db"):
		if attrs["db.system"] == "" {
			if sys := strings.TrimPrefix(opLow, "db."); sys != "" && sys != "db" && sys != "sql" {
				attrs["db.system"] = sys
			} else if strings.Contains(strings.ToLower(desc), "redis") {
				attrs["db.system"] = "redis"
			} else {
				attrs["db.system"] = "sql"
			}
		}
		if attrs["db.statement"] == "" && desc != "" {
			attrs["db.statement"] = desc
		}
	case strings.HasPrefix(opLow, "http.client"):
		parts := strings.Fields(desc)
		if len(parts) >= 2 && attrs["http.request.method"] == "" {
			attrs["http.request.method"] = parts[0]
			if strings.Contains(parts[1], "://") && attrs["url.full"] == "" {
				attrs["url.full"] = parts[1]
			}
		}
	case strings.HasPrefix(opLow, "queue") || strings.HasPrefix(opLow, "messaging"):
		if attrs["messaging.system"] == "" {
			attrs["messaging.system"] = "messaging"
		}
		if strings.Contains(opLow, "process") || strings.Contains(opLow, "receive") {
			attrs["messaging.operation"] = "receive"
		}
	case strings.HasPrefix(opLow, "grpc") || strings.HasPrefix(opLow, "rpc"):
		if attrs["rpc.system"] == "" {
			attrs["rpc.system"] = "grpc"
		}
	}
	return attrs
}

func sentryStatusCode(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	switch s {
	case "", "unknown":
		return "unset"
	case "ok":
		return "ok"
	default:
		return "error"
	}
}

func parseTelemetryTime(v any, fallback time.Time) time.Time {
	switch x := v.(type) {
	case float64:
		if x <= 0 {
			return fallback
		}
		sec := int64(x)
		nsec := int64((x - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC()
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return fallback
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UTC()
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC()
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return parseTelemetryTime(f, fallback)
		}
	}
	return fallback
}

func normalizeHexID(raw string, wantLen int, seed string) string {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	if len(s) == wantLen && isAllHex(s) {
		return s
	}
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])[:wantLen]
}

func cleanHexOptional(raw string, wantLen int) string {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	if len(s) == wantLen && isAllHex(s) {
		return s
	}
	return ""
}

func isAllHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return len(s) > 0
}

func normalizeSeverity(level string) (string, int32) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "fatal", "critical":
		return "FATAL", 21
	case "error", "err":
		return "ERROR", 17
	case "warn", "warning":
		return "WARN", 13
	case "debug":
		return "DEBUG", 5
	case "trace":
		return "TRACE", 1
	default:
		return "INFO", 9
	}
}

func stringifyAny(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func appendUniqueStr(list []string, v string) []string {
	for _, item := range list {
		if item == v {
			return list
		}
	}
	return append(list, v)
}
