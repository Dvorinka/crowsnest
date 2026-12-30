// Package telemetry owns the optional ClickHouse telemetry plane: schema
// migrations, durable batched writers and read queries compiled through
// internal/query. Core runs with this package disabled when
// CROWSNEST_CLICKHOUSE_URL is unset.
package telemetry

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/Dvorinka/crowsnest/internal/query"
)

var (
	ErrDisabled    = errors.New("telemetry: ClickHouse is not configured")
	ErrUnavailable = errors.New("telemetry: ClickHouse is unavailable")
)

// Config describes the ClickHouse connection URLs. ReadURL is optional and
// should point at a read-only database user; it defaults to URL.
type Config struct {
	URL     string
	ReadURL string
}

// Status is the availability snapshot shown by health and settings.
type Status struct {
	Configured    bool      `json:"configured"`
	Available     bool      `json:"available"`
	Backend       string    `json:"backend,omitempty"`
	Error         string    `json:"error,omitempty"`
	CheckedAt     time.Time `json:"checkedAt,omitempty"`
	SchemaVersion int       `json:"schemaVersion,omitempty"`
}

// Service is a ClickHouse client pair with cached availability.
type Service struct {
	writeURL string
	readURL  string
	write    driver.Conn
	read     driver.Conn
	ownRead  bool
	tailHub  *LogTailHub

	mu        sync.Mutex
	available bool
	checkedAt time.Time
	lastErr   string
}

func parseConn(raw string) (*clickhouse.Options, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrDisabled
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("telemetry: invalid ClickHouse URL: %w", err)
	}
	if u.Scheme != "clickhouse" && u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("telemetry: ClickHouse URL scheme must be clickhouse:// or https://")
	}
	host := u.Host
	if host == "" {
		return nil, errors.New("telemetry: ClickHouse URL has no host")
	}
	db := strings.TrimPrefix(u.Path, "/")
	if db == "" {
		db = "default"
	}
	user := ""
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	if user == "" {
		user = "default"
	}
	secure := u.Scheme == "https" || u.Query().Get("secure") == "true" || u.Query().Get("secure") == "1"
	opts := &clickhouse.Options{
		Addr: []string{host},
		Auth: clickhouse.Auth{
			Database: db,
			Username: user,
			Password: pass,
		},
		DialTimeout:     5 * time.Second,
		ReadTimeout:     10 * time.Second,
		MaxOpenConns:    4,
		MaxIdleConns:    2,
		ConnMaxLifetime: time.Hour,
		Compression:     &clickhouse.Compression{Method: clickhouse.CompressionLZ4},
		Protocol:        clickhouse.Native,
		Settings:        clickhouse.Settings{"max_execution_time": 30},
	}
	if secure {
		opts.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return opts, nil
}

// Open prepares writer and reader connections. A bad URL fails, while an
// unreachable server is recorded as unavailable so Core still boots.
func Open(ctx context.Context, cfg Config) (*Service, error) {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, nil
	}
	writeOpts, err := parseConn(cfg.URL)
	if err != nil {
		return nil, err
	}
	readRaw := strings.TrimSpace(cfg.ReadURL)
	if readRaw == "" {
		readRaw = cfg.URL
	}
	readOpts, err := parseConn(readRaw)
	if err != nil {
		return nil, err
	}
	writeConn, err := clickhouse.Open(writeOpts)
	if err != nil {
		return nil, fmt.Errorf("telemetry: open writer: %w", err)
	}
	readConn := writeConn
	ownRead := false
	if readRaw != cfg.URL {
		// Leave Settings empty so ClickHouse enforces a readonly=1 DB user's own
		// profile without rejecting client-side SETTINGS overrides.
		readOpts.Settings = nil
		readConn, err = clickhouse.Open(readOpts)
		if err != nil {
			return nil, fmt.Errorf("telemetry: open reader: %w", err)
		}
		ownRead = true
	}
	s := &Service{writeURL: cfg.URL, readURL: readRaw, write: writeConn, read: readConn, ownRead: ownRead, tailHub: NewLogTailHub(128)}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := writeConn.Ping(pingCtx); err != nil {
		s.record(false, err)
		return s, nil
	}
	s.record(true, nil)
	return s, nil
}

// Enabled reports whether CROWSNEST_CLICKHOUSE_URL is configured.
func (s *Service) Enabled() bool { return s != nil && s.write != nil }

// Available pings ClickHouse, caching the result for five seconds.
func (s *Service) Available(ctx context.Context) bool {
	if !s.Enabled() {
		return false
	}
	s.mu.Lock()
	if time.Since(s.checkedAt) < 5*time.Second {
		ok, ts := s.available, s.checkedAt
		s.mu.Unlock()
		_ = ts
		return ok
	}
	s.mu.Unlock()
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := s.write.Ping(pingCtx)
	s.record(err == nil, err)
	return err == nil
}

func (s *Service) record(ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.available = ok
	s.checkedAt = time.Now().UTC()
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.lastErr = ""
	}
}

// Status returns a cached availability snapshot, pinging when stale.
func (s *Service) Status(ctx context.Context) Status {
	if !s.Enabled() {
		return Status{Configured: false, Available: false}
	}
	ok := s.Available(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{Configured: true, Available: ok, Backend: "clickhouse", Error: s.lastErr, CheckedAt: s.checkedAt, SchemaVersion: len(migrations)}
}

// Err returns the last availability error.
func (s *Service) Err() error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastErr == "" {
		if s.available {
			return nil
		}
		return ErrUnavailable
	}
	return fmt.Errorf("%w: %s", ErrUnavailable, s.lastErr)
}

// Writer returns the writer connection.
func (s *Service) Writer() driver.Conn {
	if s == nil {
		return nil
	}
	return s.write
}

// Reader returns the read-only connection.
func (s *Service) Reader() driver.Conn {
	if s == nil {
		return nil
	}
	return s.read
}

// TailHub returns the bounded in-process live log tail hub.
func (s *Service) TailHub() *LogTailHub {
	if s == nil {
		return nil
	}
	return s.tailHub
}

// Close closes owned connections.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	var first error
	if s.write != nil {
		if err := s.write.Close(); err != nil && first == nil {
			first = err
		}
	}
	if s.ownRead && s.read != nil {
		if err := s.read.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// TraceSchema is the trusted search schema for otel_traces.
var TraceSchema = query.Schema{
	Table:         "otel_traces",
	ProjectColumn: "ProjectId",
	TimeColumn:    "Timestamp",
	TextColumns:   []string{"SpanName", "ServiceName", "StatusCode", "StatusMessage"},
	Columns: map[string]query.Column{
		"service":   {Expr: "ServiceName", Type: query.TypeString},
		"name":      {Expr: "SpanName", Type: query.TypeString},
		"span":      {Expr: "SpanName", Type: query.TypeString},
		"kind":      {Expr: "EffectiveKind", Type: query.TypeString},
		"written":   {Expr: "SpanKind", Type: query.TypeString},
		"status":    {Expr: "StatusCode", Type: query.TypeString},
		"message":   {Expr: "StatusMessage", Type: query.TypeString},
		"trace":     {Expr: "TraceId", Type: query.TypeString},
		"span_id":   {Expr: "SpanId", Type: query.TypeString},
		"parent":    {Expr: "ParentSpanId", Type: query.TypeString},
		"duration":  {Expr: "(Duration / 1000000.0)", Type: query.TypeDuration},
		"scope":     {Expr: "ScopeName", Type: query.TypeString},
		"version":   {Expr: "ScopeVersion", Type: query.TypeString},
		"entity":    {Expr: "arrayStringConcat(EntityIds, ',')", Type: query.TypeString},
		"attribute": {Expr: "arrayStringConcat(mapKeys(SpanAttributes), ',')", Type: query.TypeString},
	},
}

// LogSchema is the trusted search schema for otel_logs.
var LogSchema = query.Schema{
	Table:         "otel_logs",
	ProjectColumn: "ProjectId",
	TimeColumn:    "Timestamp",
	TextColumns:   []string{"Body", "SeverityText", "ServiceName"},
	Columns: map[string]query.Column{
		"service":   {Expr: "ServiceName", Type: query.TypeString},
		"severity":  {Expr: "SeverityText", Type: query.TypeString},
		"level":     {Expr: "SeverityText", Type: query.TypeString},
		"body":      {Expr: "Body", Type: query.TypeString},
		"message":   {Expr: "Body", Type: query.TypeString},
		"trace":     {Expr: "TraceId", Type: query.TypeString},
		"span":      {Expr: "SpanId", Type: query.TypeString},
		"scope":     {Expr: "ScopeName", Type: query.TypeString},
		"host":      {Expr: "ResourceAttributes['host.name']", Type: query.TypeString},
		"container": {Expr: "ResourceAttributes['container.name']", Type: query.TypeString},
		"env":       {Expr: "ResourceAttributes['deployment.environment']", Type: query.TypeString},
		"source":    {Expr: "LogAttributes['crowsnest.source']", Type: query.TypeString},
		"entity":    {Expr: "arrayStringConcat(EntityIds, ',')", Type: query.TypeString},
	},
}

const traceSearchColumns = "Timestamp, TraceId, SpanId, ParentSpanId, TraceState, SpanName, SpanKind, ServiceName, ResourceAttributes, ScopeName, ScopeVersion, SpanAttributes, Duration, StatusCode, StatusMessage, ProjectId, WorkspaceId, EntityIds, EffectiveKind, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId, IngestDedupeToken"

// TraceRow is one searched span row.
type TraceRow struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	ParentSpanID       string            `ch:"ParentSpanId"`
	TraceState         string            `ch:"TraceState"`
	SpanName           string            `ch:"SpanName"`
	SpanKind           string            `ch:"SpanKind"`
	EffectiveKind      string            `ch:"EffectiveKind"`
	ServiceName        string            `ch:"ServiceName"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
	ScopeName          string            `ch:"ScopeName"`
	ScopeVersion       string            `ch:"ScopeVersion"`
	Duration           int64             `ch:"Duration"`
	StatusCode         string            `ch:"StatusCode"`
	StatusMessage      string            `ch:"StatusMessage"`
	ProjectID          string            `ch:"ProjectId"`
	WorkspaceID        string            `ch:"WorkspaceId"`
	EntityIDs          []string          `ch:"EntityIds"`
	DependencyType     string            `ch:"DependencyType"`
	DependencySystem   string            `ch:"DependencySystem"`
	DependencyTarget   string            `ch:"DependencyTarget"`
	DependencyEntityID string            `ch:"DependencyEntityId"`
	IngestDedupeToken  string            `ch:"IngestDedupeToken"`
	Attributes         map[string]string `ch:"SpanAttributes"`
}

// LogRow is one searched log row.
type LogRow struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	TraceFlags         uint32            `ch:"TraceFlags"`
	SeverityText       string            `ch:"SeverityText"`
	SeverityNumber     int32             `ch:"SeverityNumber"`
	Body               string            `ch:"Body"`
	ServiceName        string            `ch:"ServiceName"`
	ResourceSchemaURL  string            `ch:"ResourceSchemaUrl"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
	ScopeSchemaURL     string            `ch:"ScopeSchemaUrl"`
	ScopeName          string            `ch:"ScopeName"`
	ScopeVersion       string            `ch:"ScopeVersion"`
	ScopeAttributes    map[string]string `ch:"ScopeAttributes"`
	ProjectID          string            `ch:"ProjectId"`
	WorkspaceID        string            `ch:"WorkspaceId"`
	EntityIDs          []string          `ch:"EntityIds"`
	IngestDedupeToken  string            `ch:"IngestDedupeToken"`
	Attributes         map[string]string `ch:"LogAttributes"`
}

// SearchTraces compiles user search text through internal/query and executes
// it on the read connection.
func (s *Service) SearchTraces(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]TraceRow, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	compiled, err := query.Compile(input, query.Options{
		Schema: TraceSchema, ProjectID: projectID, Start: start, End: end, Limit: limit, Timeout: timeout,
	})
	if err != nil {
		return nil, err
	}
	var rows []TraceRow
	sqlText, args := s.prepareReadSQL(strings.Replace(compiled.SQL, "SELECT * FROM", "SELECT "+traceSearchColumns+" FROM", 1), searchArgs(compiled))
	qctx, cancel := s.readContext(ctx, compiled.Timeout)
	defer cancel()
	if err := s.read.Select(qctx, &rows, sqlText, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// SearchLogs compiles log search text and executes it on the read connection.
func (s *Service) SearchLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]LogRow, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	compiled, err := query.Compile(input, query.Options{
		Schema: LogSchema, ProjectID: projectID, Start: start, End: end, Limit: limit, Timeout: timeout,
	})
	if err != nil {
		return nil, err
	}
	var rows []LogRow
	sqlText, args := s.prepareReadSQL(compiled.SQL, searchArgs(compiled))
	qctx, cancel := s.readContext(ctx, compiled.Timeout)
	defer cancel()
	if err := s.read.Select(qctx, &rows, sqlText, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// readContext removes Go context deadlines when querying through a dedicated
// readonly=1 ClickHouse user, because clickhouse-go v2 turns deadlines >1s into
// a client-side max_execution_time setting that readonly=1 rejects (code 164).
// The DB user's own max_execution_time and ReadTimeout bound execution instead.
func (s *Service) readContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if s.ownRead {
		return context.WithoutCancel(ctx), func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

// prepareReadSQL strips trailing query-level SETTINGS max_execution_time = ?
// when using a dedicated read-only user so ClickHouse readonly=1 does not
// reject the override. Callers also wrap the query in context.WithTimeout.
func (s *Service) prepareReadSQL(sqlText string, args []any) (string, []any) {
	const suffix = " SETTINGS max_execution_time = ?"
	if s.ownRead && strings.HasSuffix(sqlText, suffix) && len(args) > 0 {
		return strings.TrimSuffix(sqlText, suffix), args[:len(args)-1]
	}
	return sqlText, args
}

// searchArgs adapts compiled query arguments for clickhouse-go literal
// binding. SETTINGS accepts only literals, while clickhouse-go renders
// float64 as cast(x, 'Float64'), so the final timeout argument is converted to
// whole seconds as an integer literal.
func searchArgs(compiled query.Compiled) []any {
	args := append([]any(nil), compiled.Args...)
	if len(args) > 0 {
		if v, ok := args[len(args)-1].(float64); ok {
			seconds := int64(v)
			if float64(seconds) < v {
				seconds++
			}
			if seconds < 1 {
				seconds = 1
			}
			args[len(args)-1] = seconds
		}
	}
	return args
}
