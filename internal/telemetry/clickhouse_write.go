package telemetry

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

type traceInsertRow struct {
	Timestamp          time.Time           `ch:"Timestamp"`
	TraceID            string              `ch:"TraceId"`
	SpanID             string              `ch:"SpanId"`
	ParentSpanID       string              `ch:"ParentSpanId"`
	TraceState         string              `ch:"TraceState"`
	SpanName           string              `ch:"SpanName"`
	SpanKind           string              `ch:"SpanKind"`
	ServiceName        string              `ch:"ServiceName"`
	ResourceAttributes map[string]string   `ch:"ResourceAttributes"`
	ScopeName          string              `ch:"ScopeName"`
	ScopeVersion       string              `ch:"ScopeVersion"`
	SpanAttributes     map[string]string   `ch:"SpanAttributes"`
	Duration           int64               `ch:"Duration"`
	StatusCode         string              `ch:"StatusCode"`
	StatusMessage      string              `ch:"StatusMessage"`
	ProjectID          string              `ch:"ProjectId"`
	WorkspaceID        string              `ch:"WorkspaceId"`
	EntityIDs          []string            `ch:"EntityIds"`
	EffectiveKind      string              `ch:"EffectiveKind"`
	DependencyType     string              `ch:"DependencyType"`
	DependencySystem   string              `ch:"DependencySystem"`
	DependencyTarget   string              `ch:"DependencyTarget"`
	DependencyEntityID string              `ch:"DependencyEntityId"`
	IngestDedupeToken  string              `ch:"IngestDedupeToken"`
	EventsName         []string            `ch:"Events.Name"`
	EventsTimeUnixNano []uint64            `ch:"Events.TimeUnixNano"`
	EventsAttributes   []map[string]string `ch:"Events.Attributes"`
	LinksTraceID       []string            `ch:"Links.TraceId"`
	LinksSpanID        []string            `ch:"Links.SpanId"`
	LinksTraceState    []string            `ch:"Links.TraceState"`
	LinksAttributes    []map[string]string `ch:"Links.Attributes"`
}

type logInsertRow struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	TraceFlags         uint32            `ch:"TraceFlags"`
	SeverityText       string            `ch:"SeverityText"`
	SeverityNumber     int32             `ch:"SeverityNumber"`
	ServiceName        string            `ch:"ServiceName"`
	Body               string            `ch:"Body"`
	ResourceSchemaURL  string            `ch:"ResourceSchemaUrl"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
	ScopeSchemaURL     string            `ch:"ScopeSchemaUrl"`
	ScopeName          string            `ch:"ScopeName"`
	ScopeVersion       string            `ch:"ScopeVersion"`
	ScopeAttributes    map[string]string `ch:"ScopeAttributes"`
	LogAttributes      map[string]string `ch:"LogAttributes"`
	ProjectID          string            `ch:"ProjectId"`
	WorkspaceID        string            `ch:"WorkspaceId"`
	EntityIDs          []string          `ch:"EntityIds"`
	IngestDedupeToken  string            `ch:"IngestDedupeToken"`
}

const traceInsertColumns = "Timestamp, TraceId, SpanId, ParentSpanId, TraceState, SpanName, SpanKind, ServiceName, ResourceAttributes, ScopeName, ScopeVersion, SpanAttributes, Duration, StatusCode, StatusMessage, ProjectId, WorkspaceId, EntityIds, EffectiveKind, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId, IngestDedupeToken, Events.Name, Events.TimeUnixNano, Events.Attributes, Links.TraceId, Links.SpanId, Links.TraceState, Links.Attributes"

const logInsertColumns = "Timestamp, TraceId, SpanId, TraceFlags, SeverityText, SeverityNumber, ServiceName, Body, ResourceSchemaUrl, ResourceAttributes, ScopeSchemaUrl, ScopeName, ScopeVersion, ScopeAttributes, LogAttributes, ProjectId, WorkspaceId, EntityIds, IngestDedupeToken"

func (s *Service) InsertTraces(ctx context.Context, rows []TraceRecord, token string) error {
	insCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"insert_deduplication_token": token}))
	batch, err := s.Writer().PrepareBatch(insCtx, "INSERT INTO otel_traces ("+traceInsertColumns+")")
	if err != nil {
		return fmt.Errorf("prepare otel_traces insert: %w", err)
	}
	for i := range rows {
		r := rows[i]
		insert := traceInsertRow{
			Timestamp: r.Timestamp, TraceID: r.TraceID, SpanID: r.SpanID, ParentSpanID: r.ParentSpanID,
			TraceState: r.TraceState, SpanName: r.SpanName, SpanKind: r.SpanKind, ServiceName: r.ServiceName,
			ResourceAttributes: r.ResourceAttributes, ScopeName: r.ScopeName, ScopeVersion: r.ScopeVersion,
			SpanAttributes: r.SpanAttributes, Duration: r.Duration, StatusCode: r.StatusCode, StatusMessage: r.StatusMessage,
			ProjectID: r.ProjectID, WorkspaceID: r.WorkspaceID, EntityIDs: r.EntityIDs, EffectiveKind: r.EffectiveKind,
			DependencyType: r.DependencyType, DependencySystem: r.DependencySystem, DependencyTarget: r.DependencyTarget,
			DependencyEntityID: r.DependencyEntityID, IngestDedupeToken: token,
			EventsName: make([]string, 0, len(r.Events)), EventsTimeUnixNano: make([]uint64, 0, len(r.Events)), EventsAttributes: make([]map[string]string, 0, len(r.Events)),
			LinksTraceID: make([]string, 0, len(r.Links)), LinksSpanID: make([]string, 0, len(r.Links)), LinksTraceState: make([]string, 0, len(r.Links)), LinksAttributes: make([]map[string]string, 0, len(r.Links)),
		}
		for _, ev := range r.Events {
			attrs := ev.Attributes
			if attrs == nil {
				attrs = map[string]string{}
			}
			insert.EventsName = append(insert.EventsName, ev.Name)
			insert.EventsTimeUnixNano = append(insert.EventsTimeUnixNano, ev.TimeUnixNano)
			insert.EventsAttributes = append(insert.EventsAttributes, attrs)
		}
		for _, lk := range r.Links {
			attrs := lk.Attributes
			if attrs == nil {
				attrs = map[string]string{}
			}
			insert.LinksTraceID = append(insert.LinksTraceID, lk.TraceID)
			insert.LinksSpanID = append(insert.LinksSpanID, lk.SpanID)
			insert.LinksTraceState = append(insert.LinksTraceState, lk.TraceState)
			insert.LinksAttributes = append(insert.LinksAttributes, attrs)
		}
		if err := batch.AppendStruct(&insert); err != nil {
			return fmt.Errorf("append otel_traces row: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("insert otel_traces: %w", err)
	}
	return nil
}

func (s *Service) InsertLogs(ctx context.Context, rows []LogRecord, token string) error {
	insCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"insert_deduplication_token": token}))
	batch, err := s.Writer().PrepareBatch(insCtx, "INSERT INTO otel_logs ("+logInsertColumns+")")
	if err != nil {
		return fmt.Errorf("prepare otel_logs insert: %w", err)
	}
	for i := range rows {
		r := rows[i]
		insert := logInsertRow{
			Timestamp: r.Timestamp, TraceID: r.TraceID, SpanID: r.SpanID, TraceFlags: r.TraceFlags,
			SeverityText: r.SeverityText, SeverityNumber: r.SeverityNumber, ServiceName: r.ServiceName, Body: r.Body,
			ResourceSchemaURL: r.ResourceSchemaURL, ResourceAttributes: r.ResourceAttributes, ScopeSchemaURL: r.ScopeSchemaURL,
			ScopeName: r.ScopeName, ScopeVersion: r.ScopeVersion, ScopeAttributes: r.ScopeAttributes,
			LogAttributes: r.LogAttributes, ProjectID: r.ProjectID, WorkspaceID: r.WorkspaceID, EntityIDs: r.EntityIDs,
			IngestDedupeToken: token,
		}
		if err := batch.AppendStruct(&insert); err != nil {
			return fmt.Errorf("append otel_logs row: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("insert otel_logs: %w", err)
	}
	return nil
}
