package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"

	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func (h *handlers) telemetryReady(c *gin.Context, auth resolvedIngestKey, source, module string) bool {
	if h.telemetry == nil || !h.telemetry.Enabled() || h.telemetryWriter == nil {
		h.recordIngestStats(store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID), source, 0, 1, "ClickHouse telemetry plane not configured")
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": "ClickHouse telemetry plane is not configured"})
		return false
	}
	enabled, found, err := h.cachedModuleEnabled(store.WithProject(c.Request.Context(), auth.ProjectID), auth.ProjectID, module)
	if err != nil || !found || !enabled {
		h.recordIngestStats(store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID), source, 0, 1, module+" module disabled")
		c.JSON(http.StatusAccepted, gin.H{"accepted": 0, "dropped": 1, "reason": module + " module disabled"})
		return false
	}
	return true
}

func otlpJSONResponse(c *gin.Context, msg proto.Message, jsonBody any) {
	if strings.Contains(strings.ToLower(c.GetHeader("Content-Type")), "application/json") {
		c.JSON(http.StatusOK, jsonBody)
		return
	}
	raw, err := proto.Marshal(msg)
	if err != nil {
		c.JSON(http.StatusOK, jsonBody)
		return
	}
	c.Data(http.StatusOK, "application/x-protobuf", raw)
}

func (h *handlers) ingestOTLPTraces(c *gin.Context) {
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "traces")
	if !ok {
		return
	}
	if !h.telemetryReady(c, auth, "otlp_traces", "traces") {
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID)
	scoped := h.store.ForProject(auth.ProjectID)
	spans, rejected, err := telemetry.DecodeOTLPTraces(c.Request.Body, c.GetHeader("Content-Type"), c.GetHeader("Content-Encoding"), auth.ProjectID, auth.WorkspaceID)
	if errors.Is(err, telemetry.ErrTooLarge) {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", err.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_payload", "Could not decode the OTLP trace payload.")
		return
	}
	total := len(spans) + rejected
	if allowed, retry := h.ingest.allow("traces:"+auth.ID, max(1, total), auth.RateLimitPerMin*4, time.Now()); !allowed {
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many spans. Retry shortly.")
		return
	}
	if len(spans) > 0 {
		if h.entities != nil {
			serviceEntity := map[string]string{}
			for i := range spans {
				serviceID := ""
				if spans[i].ServiceName != "" {
					if id, ok := serviceEntity[spans[i].ServiceName]; ok {
						serviceID = id
					} else if ent, eerr := h.entities.UpsertEntity(ingestCtx, "", "service", spans[i].ServiceName, spans[i].ServiceName, nil); eerr == nil && ent.ID != "" {
						serviceID = ent.ID
						serviceEntity[spans[i].ServiceName] = ent.ID
					}
					if serviceID != "" {
						spans[i].EntityIDs = appendUnique(spans[i].EntityIDs, serviceID)
					}
				}
				if spans[i].EffectiveKind == "client" || spans[i].EffectiveKind == "producer" {
					if dep, ok := telemetry.DeriveDependency(spans[i].SpanAttributes); ok {
						if ent, eerr := h.entities.ResolveDependencyEntity(ingestCtx, dep.Type, dep.Key(), dep.Target); eerr == nil && ent.ID != "" {
							spans[i].DependencyType = dep.Type
							spans[i].DependencySystem = dep.System
							spans[i].DependencyTarget = dep.Target
							spans[i].DependencyEntityID = ent.ID
							spans[i].EntityIDs = appendUnique(spans[i].EntityIDs, ent.ID)
							if serviceID != "" {
								_ = h.entities.LinkEntities(ingestCtx, serviceID, ent.ID, "calls", "otlp")
							}
						}
					}
				}
			}
		}
		err = h.telemetryWriter.AppendTraces(telemetry.SpanEnvelope{
			ProjectID: auth.ProjectID, WorkspaceID: auth.WorkspaceID, Source: "otlp", Spans: spans,
		})
		if errors.Is(err, spool.ErrFull) {
			_ = scoped.RecordIngestSourceStats(ingestCtx, "otlp_traces", 0, int64(total), "spool_full")
			c.Header("Retry-After", "5")
			fail(c, http.StatusTooManyRequests, "spool_full", "The ingest spool is full. Retry after the Retry-After seconds.")
			return
		}
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the telemetry batch.")
			return
		}
		if genAI := telemetry.GenAIEvents(spans); len(genAI) > 0 {
			_, _ = scoped.InsertEvents(ingestCtx, "otlp", auth.ID, "", genAI)
		}
	}
	reason := ""
	if rejected > 0 {
		reason = "rejected spans with missing ids or names"
	}
	h.recordIngestStats(ingestCtx, "otlp_traces", int64(len(spans)), int64(rejected), reason)
	if auth.IsIngestKey {
		h.touchIngestKey(ingestCtx, auth.ID)
	}
	resp := &collectortracepb.ExportTraceServiceResponse{}
	if rejected > 0 {
		resp.PartialSuccess = &collectortracepb.ExportTracePartialSuccess{RejectedSpans: int64(rejected), ErrorMessage: reason}
	}
	otlpJSONResponse(c, resp, gin.H{"partialSuccess": gin.H{"rejectedSpans": rejected, "errorMessage": reason}})
}

func (h *handlers) ingestOTLPLogs(c *gin.Context) {
	auth, ok := h.ingestKey(c, tokenFromHeaders(c), "logs")
	if !ok {
		return
	}
	if !h.telemetryReady(c, auth, "otlp_logs", "logs") {
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), auth.WorkspaceID), auth.ProjectID)
	scoped := h.store.ForProject(auth.ProjectID)
	logs, rejected, err := telemetry.DecodeOTLPLogs(c.Request.Body, c.GetHeader("Content-Type"), c.GetHeader("Content-Encoding"), auth.ProjectID, auth.WorkspaceID)
	if errors.Is(err, telemetry.ErrTooLarge) {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", err.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_payload", "Could not decode the OTLP log payload.")
		return
	}
	total := len(logs) + rejected
	if allowed, retry := h.ingest.allow("logs:"+auth.ID, max(1, total), auth.RateLimitPerMin*4, time.Now()); !allowed {
		c.Header("Retry-After", formatRetryAfter(retry))
		fail(c, http.StatusTooManyRequests, "rate_limited", "Too many log records. Retry shortly.")
		return
	}
	if len(logs) > 0 {
		err = h.telemetryWriter.AppendLogs(telemetry.LogEnvelope{
			ProjectID: auth.ProjectID, WorkspaceID: auth.WorkspaceID, Source: "otlp", Logs: logs,
		})
		if errors.Is(err, spool.ErrFull) {
			_ = scoped.RecordIngestSourceStats(ingestCtx, "otlp_logs", 0, int64(total), "spool_full")
			c.Header("Retry-After", "5")
			fail(c, http.StatusTooManyRequests, "spool_full", "The ingest spool is full. Retry after the Retry-After seconds.")
			return
		}
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the telemetry batch.")
			return
		}
	}
	reason := ""
	if rejected > 0 {
		reason = "rejected log records"
	}
	h.recordIngestStats(ingestCtx, "otlp_logs", int64(len(logs)), int64(rejected), reason)
	if auth.IsIngestKey {
		h.touchIngestKey(ingestCtx, auth.ID)
	}
	resp := &collectorlogspb.ExportLogsServiceResponse{}
	if rejected > 0 {
		resp.PartialSuccess = &collectorlogspb.ExportLogsPartialSuccess{RejectedLogRecords: int64(rejected), ErrorMessage: reason}
	}
	otlpJSONResponse(c, resp, gin.H{"partialSuccess": gin.H{"rejectedLogRecords": rejected, "errorMessage": reason}})
}

func appendUnique(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}
