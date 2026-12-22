// Package metrics provides Soundings (v1.2): an embedded Prometheus TSDB,
// PromQL engine, remote-write/OTLP decoders, scraper, and YAML importers with
// mandatory per-project tenant isolation.
package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/prompb"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/prometheus/prometheus/storage"
	"github.com/prometheus/prometheus/tsdb"
	"github.com/prometheus/prometheus/util/annotations"
)

const (
	// ProjectLabel isolates tenant series inside the shared TSDB. Callers may
	// never supply, match, or observe this label.
	ProjectLabel = "__crowsnest_project__"

	DefaultRetention          = 30 * 24 * time.Hour
	DefaultMaxBytes           = int64(10 << 30) // 10 GiB
	DefaultMaxSeriesPerMetric = 50_000
	DefaultLookbackDelta      = 5 * time.Minute
	MaxBodyBytes              = 20 << 20  // 20 MiB compressed
	MaxDecompressedBytes      = 100 << 20 // 100 MiB uncompressed
)

var (
	ErrTooLarge    = errors.New("metrics payload exceeds maximum allowed size")
	ErrRemoteStore = errors.New("remote metrics store request failed")
	ErrBadQuery    = errors.New("invalid PromQL query")
	defaultParser  = parser.NewParser(parser.Options{})
)

type Config struct {
	Dir                string
	Retention          time.Duration
	MaxBytes           int64
	MaxSeriesPerMetric int
	RemoteWriteURL     string
	RemoteQueryURL     string
	RemoteHTTPClient   *http.Client
	Logger             *slog.Logger
}

type Label struct {
	Name  string
	Value string
}

type Sample struct {
	Labels      []Label
	TimestampMS int64
	Value       float64
}

type MetricMetadata struct {
	MetricFamilyName string `json:"metricFamilyName"`
	Type             string `json:"type"`
	Help             string `json:"help"`
	Unit             string `json:"unit"`
}

type Stats struct {
	Mode               string `json:"mode"`
	RetentionSeconds   int64  `json:"retentionSeconds"`
	MaxBytes           int64  `json:"maxBytes"`
	MaxSeriesPerMetric int    `json:"maxSeriesPerMetric"`
	ActiveSeries       int64  `json:"activeSeries"`
	DroppedSeries      int64  `json:"droppedSeries"`
}

type WriteResult struct {
	Accepted      int
	DroppedSeries int
	Samples       int
}

type MetricCardinality struct {
	Name   string `json:"name"`
	Series int    `json:"series"`
}

type LabelCardinality struct {
	Name   string `json:"name"`
	Values int    `json:"values"`
	Series int    `json:"series"`
}

type CardinalityReport struct {
	Mode               string              `json:"mode"`
	RetentionSeconds   int64               `json:"retentionSeconds"`
	MaxSeriesPerMetric int                 `json:"maxSeriesPerMetric"`
	ActiveSeries       int                 `json:"activeSeries"`
	UniqueMetrics      int                 `json:"uniqueMetrics"`
	DroppedSeries      int64               `json:"droppedSeries"`
	TopMetrics         []MetricCardinality `json:"topMetrics"`
	TopLabels          []LabelCardinality  `json:"topLabels"`
}

type Store struct {
	cfg    Config
	logger *slog.Logger
	remote bool
	db     *tsdb.DB
	engine *promql.Engine
	client *http.Client

	mu               sync.Mutex
	seriesHashes     map[string]map[string]map[uint64]struct{} // project -> metricName -> label hashes
	droppedTotal     int64
	droppedByProject map[string]int64
	metadata         map[string]map[string]MetricMetadata // project -> family -> metadata
}

// ParseExpr validates a PromQL expression using Prometheus's own parser.
func ParseExpr(expr string) (parser.Expr, error) {
	return defaultParser.ParseExpr(expr)
}

func Open(cfg Config) (*Store, error) {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Retention <= 0 {
		cfg.Retention = DefaultRetention
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = DefaultMaxBytes
	}
	if cfg.MaxSeriesPerMetric <= 0 {
		cfg.MaxSeriesPerMetric = DefaultMaxSeriesPerMetric
	}
	hasWrite := strings.TrimSpace(cfg.RemoteWriteURL) != ""
	hasQuery := strings.TrimSpace(cfg.RemoteQueryURL) != ""
	if hasWrite != hasQuery {
		return nil, errors.New("both RemoteWriteURL and RemoteQueryURL must be set for remote store mode")
	}
	s := &Store{
		cfg:              cfg,
		logger:           cfg.Logger,
		remote:           hasWrite && hasQuery,
		seriesHashes:     map[string]map[string]map[uint64]struct{}{},
		droppedByProject: map[string]int64{},
		metadata:         map[string]map[string]MetricMetadata{},
	}
	if s.remote {
		s.client = cfg.RemoteHTTPClient
		if s.client == nil {
			s.client = &http.Client{Timeout: 30 * time.Second}
		}
		return s, nil
	}
	if strings.TrimSpace(cfg.Dir) == "" {
		return nil, errors.New("metrics TSDB directory is required")
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create metrics dir: %w", err)
	}
	opts := tsdb.DefaultOptions()
	opts.RetentionDuration = cfg.Retention.Milliseconds()
	opts.MaxBytes = cfg.MaxBytes
	opts.OutOfOrderTimeWindow = (10 * time.Minute).Milliseconds()
	db, err := tsdb.Open(cfg.Dir, cfg.Logger, nil, opts, nil)
	if err != nil {
		return nil, fmt.Errorf("open metrics tsdb: %w", err)
	}
	s.db = db
	s.engine = promql.NewEngine(promql.EngineOpts{
		Logger:               cfg.Logger,
		MaxSamples:           50_000_000,
		Timeout:              30 * time.Second,
		LookbackDelta:        DefaultLookbackDelta,
		EnableAtModifier:     true,
		EnableNegativeOffset: true,
	})
	return s, nil
}

func (s *Store) IsRemote() bool { return s.remote }

func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// Snapshot writes a consistent TSDB snapshot (including the head block) into dir.
func (s *Store) Snapshot(dir string) error {
	if s.db == nil {
		return errors.New("snapshot is only available in embedded TSDB mode")
	}
	return s.db.Snapshot(dir, true)
}

func (s *Store) Stats() Stats {
	mode := "embedded"
	var active int64
	if s.remote {
		mode = "remote"
	} else if s.db != nil {
		active = int64(s.db.Head().NumSeries())
	}
	s.mu.Lock()
	dropped := s.droppedTotal
	s.mu.Unlock()
	return Stats{
		Mode:               mode,
		RetentionSeconds:   int64(s.cfg.Retention.Seconds()),
		MaxBytes:           s.cfg.MaxBytes,
		MaxSeriesPerMetric: s.cfg.MaxSeriesPerMetric,
		ActiveSeries:       active,
		DroppedSeries:      dropped,
	}
}

func buildTenantLabels(raw []Label, projectID string) (labels.Labels, string) {
	b := labels.NewBuilder(labels.EmptyLabels())
	metricName := ""
	for _, lbl := range raw {
		if lbl.Name == "" || lbl.Name == ProjectLabel || lbl.Value == "" {
			continue
		}
		if lbl.Name == model.MetricNameLabel {
			metricName = lbl.Value
		}
		b.Set(lbl.Name, lbl.Value)
	}
	if metricName == "" {
		return labels.EmptyLabels(), ""
	}
	b.Set(ProjectLabel, projectID)
	return b.Labels(), metricName
}

// ponytail: in-memory head series tracking for per-metric cardinality caps;
// upgrade path: reconcile evicted series hashes against tsdb.Head compaction events.
func (s *Store) allowSeries(projectID, metricName string, hash uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	byMetric := s.seriesHashes[projectID]
	if byMetric == nil {
		byMetric = map[string]map[uint64]struct{}{}
		s.seriesHashes[projectID] = byMetric
	}
	seen := byMetric[metricName]
	if seen == nil {
		seen = map[uint64]struct{}{}
		byMetric[metricName] = seen
	}
	if _, ok := seen[hash]; ok {
		return true
	}
	if len(seen) >= s.cfg.MaxSeriesPerMetric {
		s.droppedTotal++
		s.droppedByProject[projectID]++
		return false
	}
	seen[hash] = struct{}{}
	return true
}

func (s *Store) recordMetadata(projectID string, metas []MetricMetadata) {
	if len(metas) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pm := s.metadata[projectID]
	if pm == nil {
		pm = map[string]MetricMetadata{}
		s.metadata[projectID] = pm
	}
	for _, m := range metas {
		if m.MetricFamilyName == "" {
			continue
		}
		pm[m.MetricFamilyName] = m
	}
}

func (s *Store) WriteSamples(ctx context.Context, projectID string, samples []Sample, metas []MetricMetadata) (WriteResult, error) {
	if projectID == "" {
		return WriteResult{}, errors.New("project ID is required for metrics write")
	}
	s.recordMetadata(projectID, metas)
	if len(samples) == 0 {
		return WriteResult{}, nil
	}
	if s.remote {
		return s.writeRemote(ctx, projectID, samples, metas)
	}
	app := s.db.Appender(ctx)
	res := WriteResult{}
	for _, sample := range samples {
		if math.IsNaN(sample.Value) && sample.TimestampMS == 0 {
			continue
		}
		lset, metricName := buildTenantLabels(sample.Labels, projectID)
		if metricName == "" {
			res.DroppedSeries++
			continue
		}
		if !s.allowSeries(projectID, metricName, lset.Hash()) {
			res.DroppedSeries++
			continue
		}
		ts := sample.TimestampMS
		if ts <= 0 {
			ts = time.Now().UnixMilli()
		}
		if _, err := app.Append(0, lset, ts, sample.Value); err != nil {
			if errors.Is(err, storage.ErrOutOfOrderSample) || errors.Is(err, storage.ErrDuplicateSampleForTimestamp) || errors.Is(err, storage.ErrOutOfBounds) {
				res.DroppedSeries++
				continue
			}
			_ = app.Rollback()
			return res, err
		}
		res.Accepted++
		res.Samples++
	}
	if err := app.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

func (s *Store) writeRemote(ctx context.Context, projectID string, samples []Sample, metas []MetricMetadata) (WriteResult, error) {
	req := &prompb.WriteRequest{}
	res := WriteResult{}
	for _, sample := range samples {
		lset, metricName := buildTenantLabels(sample.Labels, projectID)
		if metricName == "" {
			res.DroppedSeries++
			continue
		}
		if !s.allowSeries(projectID, metricName, lset.Hash()) {
			res.DroppedSeries++
			continue
		}
		ts := sample.TimestampMS
		if ts <= 0 {
			ts = time.Now().UnixMilli()
		}
		pbLabels := make([]prompb.Label, 0, lset.Len())
		lset.Range(func(l labels.Label) {
			pbLabels = append(pbLabels, prompb.Label{Name: l.Name, Value: l.Value})
		})
		req.Timeseries = append(req.Timeseries, prompb.TimeSeries{
			Labels:  pbLabels,
			Samples: []prompb.Sample{{Value: sample.Value, Timestamp: ts}},
		})
		res.Accepted++
		res.Samples++
	}
	for _, m := range metas {
		req.Metadata = append(req.Metadata, prompb.MetricMetadata{
			Type:             toProtoMetaType(m.Type),
			MetricFamilyName: m.MetricFamilyName,
			Help:             m.Help,
			Unit:             m.Unit,
		})
	}
	raw, err := req.Marshal()
	if err != nil {
		return res, err
	}
	compressed := snappy.Encode(nil, raw)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.RemoteWriteURL, bytes.NewReader(compressed))
	if err != nil {
		return res, err
	}
	httpReq.Header.Set("Content-Type", "application/x-protobuf")
	httpReq.Header.Set("Content-Encoding", "snappy")
	httpReq.Header.Set("X-Prometheus-Remote-Write-Version", "0.1.0")
	httpReq.Header.Set("X-Scope-OrgID", projectID)
	resp, err := s.client.Do(httpReq)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrRemoteStore, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return res, fmt.Errorf("%w: status %d: %s", ErrRemoteStore, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return res, nil
}

func toProtoMetaType(t string) prompb.MetricMetadata_MetricType {
	switch strings.ToLower(t) {
	case "counter":
		return prompb.MetricMetadata_COUNTER
	case "gauge":
		return prompb.MetricMetadata_GAUGE
	case "histogram":
		return prompb.MetricMetadata_HISTOGRAM
	case "summary":
		return prompb.MetricMetadata_SUMMARY
	case "info":
		return prompb.MetricMetadata_INFO
	case "stateset":
		return prompb.MetricMetadata_STATESET
	default:
		return prompb.MetricMetadata_UNKNOWN
	}
}

func hasProjectMatcher(matchers []*labels.Matcher) bool {
	for _, m := range matchers {
		if m.Name == ProjectLabel {
			return true
		}
	}
	return false
}

func stripProjectLabel(in labels.Labels) labels.Labels {
	return labels.NewBuilder(in).Del(ProjectLabel).Labels()
}

type projectQueryable struct {
	base      storage.Queryable
	projectID string
}

func (q projectQueryable) Querier(mint, maxt int64) (storage.Querier, error) {
	inner, err := q.base.Querier(mint, maxt)
	if err != nil {
		return nil, err
	}
	return projectQuerier{base: inner, projectID: q.projectID}, nil
}

type projectQuerier struct {
	base      storage.Querier
	projectID string
}

func (q projectQuerier) Select(ctx context.Context, sortSeries bool, hints *storage.SelectHints, matchers ...*labels.Matcher) storage.SeriesSet {
	if hasProjectMatcher(matchers) {
		return storage.EmptySeriesSet()
	}
	scoped := make([]*labels.Matcher, 0, len(matchers)+1)
	scoped = append(scoped, matchers...)
	scoped = append(scoped, labels.MustNewMatcher(labels.MatchEqual, ProjectLabel, q.projectID))
	return stripProjectSeriesSet{SeriesSet: q.base.Select(ctx, sortSeries, hints, scoped...)}
}

func (q projectQuerier) LabelValues(ctx context.Context, name string, hints *storage.LabelHints, matchers ...*labels.Matcher) ([]string, annotations.Annotations, error) {
	if name == ProjectLabel || hasProjectMatcher(matchers) {
		return []string{}, nil, nil
	}
	scoped := make([]*labels.Matcher, 0, len(matchers)+1)
	scoped = append(scoped, matchers...)
	scoped = append(scoped, labels.MustNewMatcher(labels.MatchEqual, ProjectLabel, q.projectID))
	return q.base.LabelValues(ctx, name, hints, scoped...)
}

func (q projectQuerier) LabelNames(ctx context.Context, hints *storage.LabelHints, matchers ...*labels.Matcher) ([]string, annotations.Annotations, error) {
	if hasProjectMatcher(matchers) {
		return []string{}, nil, nil
	}
	scoped := make([]*labels.Matcher, 0, len(matchers)+1)
	scoped = append(scoped, matchers...)
	scoped = append(scoped, labels.MustNewMatcher(labels.MatchEqual, ProjectLabel, q.projectID))
	names, warns, err := q.base.LabelNames(ctx, hints, scoped...)
	if err != nil {
		return nil, warns, err
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n != ProjectLabel {
			out = append(out, n)
		}
	}
	return out, warns, nil
}

func (q projectQuerier) Close() error { return q.base.Close() }

type stripProjectSeriesSet struct{ storage.SeriesSet }

func (s stripProjectSeriesSet) At() storage.Series {
	return stripProjectSeries{Series: s.SeriesSet.At()}
}

type stripProjectSeries struct{ storage.Series }

func (s stripProjectSeries) Labels() labels.Labels {
	return stripProjectLabel(s.Series.Labels())
}

// QueryPayload is the Prometheus HTTP API `data` object.
type QueryPayload struct {
	ResultType string `json:"resultType"`
	Result     any    `json:"result"`
}

func formatFloat(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	default:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
}

func labelsToMap(l labels.Labels) map[string]string {
	m := make(map[string]string, l.Len())
	l.Range(func(lbl labels.Label) {
		if lbl.Name == ProjectLabel {
			return
		}
		m[lbl.Name] = lbl.Value
	})
	return m
}

func FormatQueryResult(val parser.Value) QueryPayload {
	switch v := val.(type) {
	case promql.Matrix:
		items := make([]map[string]any, 0, len(v))
		for _, ser := range v {
			pts := make([][2]any, 0, len(ser.Floats))
			for _, fp := range ser.Floats {
				pts = append(pts, [2]any{float64(fp.T) / 1000.0, formatFloat(fp.F)})
			}
			items = append(items, map[string]any{
				"metric": labelsToMap(ser.Metric),
				"values": pts,
			})
		}
		return QueryPayload{ResultType: "matrix", Result: items}
	case promql.Vector:
		items := make([]map[string]any, 0, len(v))
		for _, sample := range v {
			items = append(items, map[string]any{
				"metric": labelsToMap(sample.Metric),
				"value":  [2]any{float64(sample.T) / 1000.0, formatFloat(sample.F)},
			})
		}
		return QueryPayload{ResultType: "vector", Result: items}
	case promql.Scalar:
		return QueryPayload{ResultType: "scalar", Result: [2]any{float64(v.T) / 1000.0, formatFloat(v.V)}}
	case promql.String:
		return QueryPayload{ResultType: "string", Result: [2]any{float64(v.T) / 1000.0, v.V}}
	default:
		return QueryPayload{ResultType: "vector", Result: []any{}}
	}
}

func (s *Store) InstantQuery(ctx context.Context, projectID, query string, ts time.Time) (*promql.Result, error) {
	if s.remote {
		return nil, errors.New("use InstantQueryPayload in remote mode")
	}
	qable := projectQueryable{base: s.db, projectID: projectID}
	qry, err := s.engine.NewInstantQuery(ctx, qable, promql.NewPrometheusQueryOpts(false, DefaultLookbackDelta, nil), query, ts)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadQuery, err)
	}
	defer qry.Close()
	return qry.Exec(ctx), nil
}

func (s *Store) InstantQueryPayload(ctx context.Context, projectID, query string, ts time.Time) (QueryPayload, error) {
	if s.remote {
		vals := url.Values{}
		vals.Set("query", query)
		vals.Set("time", strconv.FormatFloat(float64(ts.UnixMilli())/1000.0, 'f', -1, 64))
		var resp struct {
			Status string       `json:"status"`
			Data   QueryPayload `json:"data"`
			Error  string       `json:"error"`
		}
		if err := s.getRemoteJSON(ctx, projectID, "/api/v1/query", vals, &resp); err != nil {
			return QueryPayload{}, err
		}
		return resp.Data, nil
	}
	res, err := s.InstantQuery(ctx, projectID, query, ts)
	if err != nil {
		return QueryPayload{}, err
	}
	if res.Err != nil {
		return QueryPayload{}, res.Err
	}
	return FormatQueryResult(res.Value), nil
}

func (s *Store) RangeQueryPayload(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) (QueryPayload, error) {
	if step <= 0 {
		return QueryPayload{}, fmt.Errorf("%w: step must be positive", ErrBadQuery)
	}
	if s.remote {
		vals := url.Values{}
		vals.Set("query", query)
		vals.Set("start", strconv.FormatFloat(float64(start.UnixMilli())/1000.0, 'f', -1, 64))
		vals.Set("end", strconv.FormatFloat(float64(end.UnixMilli())/1000.0, 'f', -1, 64))
		vals.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
		var resp struct {
			Status string       `json:"status"`
			Data   QueryPayload `json:"data"`
		}
		if err := s.getRemoteJSON(ctx, projectID, "/api/v1/query_range", vals, &resp); err != nil {
			return QueryPayload{}, err
		}
		return resp.Data, nil
	}
	qable := projectQueryable{base: s.db, projectID: projectID}
	qry, err := s.engine.NewRangeQuery(ctx, qable, promql.NewPrometheusQueryOpts(false, DefaultLookbackDelta, nil), query, start, end, step)
	if err != nil {
		return QueryPayload{}, fmt.Errorf("%w: %v", ErrBadQuery, err)
	}
	defer qry.Close()
	res := qry.Exec(ctx)
	if res.Err != nil {
		return QueryPayload{}, res.Err
	}
	return FormatQueryResult(res.Value), nil
}

func (s *Store) Series(ctx context.Context, projectID string, matchSpecs []string, start, end time.Time) ([]map[string]string, error) {
	if s.remote {
		vals := url.Values{}
		for _, m := range matchSpecs {
			vals.Add("match[]", m)
		}
		vals.Set("start", strconv.FormatFloat(float64(start.UnixMilli())/1000.0, 'f', -1, 64))
		vals.Set("end", strconv.FormatFloat(float64(end.UnixMilli())/1000.0, 'f', -1, 64))
		var resp struct {
			Status string              `json:"status"`
			Data   []map[string]string `json:"data"`
		}
		if err := s.getRemoteJSON(ctx, projectID, "/api/v1/series", vals, &resp); err != nil {
			return nil, err
		}
		return resp.Data, nil
	}
	if len(matchSpecs) == 0 {
		return []map[string]string{}, nil
	}
	q, err := (projectQueryable{base: s.db, projectID: projectID}).Querier(start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer q.Close()
	seen := map[uint64]struct{}{}
	out := []map[string]string{}
	for _, spec := range matchSpecs {
		matchers, err := defaultParser.ParseMetricSelector(spec)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadQuery, err)
		}
		ss := q.Select(ctx, false, nil, matchers...)
		for ss.Next() {
			lset := ss.At().Labels()
			h := lset.Hash()
			if _, ok := seen[h]; ok {
				continue
			}
			seen[h] = struct{}{}
			out = append(out, labelsToMap(lset))
		}
		if err := ss.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) LabelNames(ctx context.Context, projectID string, matchSpecs []string, start, end time.Time) ([]string, error) {
	if s.remote {
		vals := url.Values{}
		for _, m := range matchSpecs {
			vals.Add("match[]", m)
		}
		vals.Set("start", strconv.FormatFloat(float64(start.UnixMilli())/1000.0, 'f', -1, 64))
		vals.Set("end", strconv.FormatFloat(float64(end.UnixMilli())/1000.0, 'f', -1, 64))
		var resp struct {
			Data []string `json:"data"`
		}
		if err := s.getRemoteJSON(ctx, projectID, "/api/v1/labels", vals, &resp); err != nil {
			return nil, err
		}
		return resp.Data, nil
	}
	q, err := (projectQueryable{base: s.db, projectID: projectID}).Querier(start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer q.Close()
	if len(matchSpecs) == 0 {
		names, _, err := q.LabelNames(ctx, nil)
		if names == nil {
			names = []string{}
		}
		return names, err
	}
	merged := map[string]struct{}{}
	for _, spec := range matchSpecs {
		matchers, err := defaultParser.ParseMetricSelector(spec)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadQuery, err)
		}
		names, _, err := q.LabelNames(ctx, nil, matchers...)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			merged[n] = struct{}{}
		}
	}
	out := make([]string, 0, len(merged))
	for n := range merged {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) LabelValues(ctx context.Context, projectID, name string, matchSpecs []string, start, end time.Time) ([]string, error) {
	if name == ProjectLabel {
		return []string{}, nil
	}
	if s.remote {
		vals := url.Values{}
		for _, m := range matchSpecs {
			vals.Add("match[]", m)
		}
		vals.Set("start", strconv.FormatFloat(float64(start.UnixMilli())/1000.0, 'f', -1, 64))
		vals.Set("end", strconv.FormatFloat(float64(end.UnixMilli())/1000.0, 'f', -1, 64))
		var resp struct {
			Data []string `json:"data"`
		}
		if err := s.getRemoteJSON(ctx, projectID, "/api/v1/label/"+url.PathEscape(name)+"/values", vals, &resp); err != nil {
			return nil, err
		}
		return resp.Data, nil
	}
	q, err := (projectQueryable{base: s.db, projectID: projectID}).Querier(start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer q.Close()
	if len(matchSpecs) == 0 {
		values, _, err := q.LabelValues(ctx, name, nil)
		if values == nil {
			values = []string{}
		}
		return values, err
	}
	merged := map[string]struct{}{}
	for _, spec := range matchSpecs {
		matchers, err := defaultParser.ParseMetricSelector(spec)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrBadQuery, err)
		}
		values, _, err := q.LabelValues(ctx, name, nil, matchers...)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			merged[v] = struct{}{}
		}
	}
	out := make([]string, 0, len(merged))
	for v := range merged {
		out = append(out, v)
	}
	sort.Strings(out)
	return out, nil
}

func (s *Store) Metadata(projectID, metric string, limit int) map[string][]map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]map[string]string{}
	pm := s.metadata[projectID]
	if len(pm) == 0 {
		return out
	}
	names := make([]string, 0, len(pm))
	for name := range pm {
		if metric == "" || metric == name {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if limit > 0 && len(names) > limit {
		names = names[:limit]
	}
	for _, name := range names {
		m := pm[name]
		t := m.Type
		if t == "" {
			t = "unknown"
		}
		out[name] = []map[string]string{{
			"type": t,
			"help": m.Help,
			"unit": m.Unit,
		}}
	}
	return out
}

func (s *Store) Cardinality(ctx context.Context, projectID string, topN int) (CardinalityReport, error) {
	if topN <= 0 {
		topN = 12
	}
	s.mu.Lock()
	dropped := s.droppedByProject[projectID]
	s.mu.Unlock()
	report := CardinalityReport{
		Mode:               "embedded",
		RetentionSeconds:   int64(s.cfg.Retention.Seconds()),
		MaxSeriesPerMetric: s.cfg.MaxSeriesPerMetric,
		DroppedSeries:      dropped,
		TopMetrics:         []MetricCardinality{},
		TopLabels:          []LabelCardinality{},
	}
	if s.remote {
		report.Mode = "remote"
		return report, nil
	}
	now := time.Now()
	q, err := (projectQueryable{base: s.db, projectID: projectID}).Querier(now.Add(-s.cfg.Retention).UnixMilli(), now.Add(time.Minute).UnixMilli())
	if err != nil {
		return report, err
	}
	defer q.Close()
	allMatch, _ := labels.NewMatcher(labels.MatchRegexp, model.MetricNameLabel, ".+")
	ss := q.Select(ctx, false, nil, allMatch)
	metricCounts := map[string]int{}
	labelSeries := map[string]int{}
	labelVals := map[string]map[string]struct{}{}
	for ss.Next() {
		report.ActiveSeries++
		lset := ss.At().Labels()
		name := lset.Get(model.MetricNameLabel)
		metricCounts[name]++
		lset.Range(func(l labels.Label) {
			if l.Name == ProjectLabel {
				return
			}
			labelSeries[l.Name]++
			if len(labelVals[l.Name]) < 10_000 {
				if labelVals[l.Name] == nil {
					labelVals[l.Name] = map[string]struct{}{}
				}
				labelVals[l.Name][l.Value] = struct{}{}
			}
		})
	}
	if err := ss.Err(); err != nil {
		return report, err
	}
	report.UniqueMetrics = len(metricCounts)
	for name, cnt := range metricCounts {
		report.TopMetrics = append(report.TopMetrics, MetricCardinality{Name: name, Series: cnt})
	}
	sort.Slice(report.TopMetrics, func(i, j int) bool {
		if report.TopMetrics[i].Series != report.TopMetrics[j].Series {
			return report.TopMetrics[i].Series > report.TopMetrics[j].Series
		}
		return report.TopMetrics[i].Name < report.TopMetrics[j].Name
	})
	if len(report.TopMetrics) > topN {
		report.TopMetrics = report.TopMetrics[:topN]
	}
	for name, cnt := range labelSeries {
		report.TopLabels = append(report.TopLabels, LabelCardinality{
			Name:   name,
			Values: len(labelVals[name]),
			Series: cnt,
		})
	}
	sort.Slice(report.TopLabels, func(i, j int) bool {
		if report.TopLabels[i].Series != report.TopLabels[j].Series {
			return report.TopLabels[i].Series > report.TopLabels[j].Series
		}
		return report.TopLabels[i].Name < report.TopLabels[j].Name
	})
	if len(report.TopLabels) > topN {
		report.TopLabels = report.TopLabels[:topN]
	}
	return report, nil
}

func (s *Store) getRemoteJSON(ctx context.Context, projectID, path string, query url.Values, out any) error {
	u := strings.TrimRight(s.cfg.RemoteQueryURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Scope-OrgID", projectID)
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRemoteStore, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%w: status %d: %s", ErrRemoteStore, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}
