package telemetry

import (
	"context"
	"sort"
	"time"
)

// SpanEdge is one bounded newest-span row used to derive service-to-service
// edges. WrittenKind is the OTLP kind as sent; EffectiveKind is derived.
type SpanEdge struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	ParentSpanID       string            `ch:"ParentSpanId"`
	ServiceName        string            `ch:"ServiceName"`
	SpanKind           string            `ch:"SpanKind"`
	EffectiveKind      string            `ch:"EffectiveKind"`
	StatusCode         string            `ch:"StatusCode"`
	Duration           int64             `ch:"Duration"`
	DependencyType     string            `ch:"DependencyType"`
	DependencySystem   string            `ch:"DependencySystem"`
	DependencyTarget   string            `ch:"DependencyTarget"`
	DependencyEntityID string            `ch:"DependencyEntityId"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
}

// SampleSpans reads the bounded newest span window for a project and range.
// The hard maximum is 25,000 spans and the default is 20,000.
func (s *Service) SampleSpans(ctx context.Context, projectID string, start, end time.Time, limit int) ([]SpanEdge, int, bool, error) {
	if !s.Available(ctx) {
		return nil, 0, false, s.Err()
	}
	if limit <= 0 {
		limit = 20000
	}
	if limit > 25000 {
		limit = 25000
	}
	queryText := `SELECT Timestamp, TraceId, SpanId, ParentSpanId, ServiceName, SpanKind, EffectiveKind, StatusCode, Duration,
		DependencyType, DependencySystem, DependencyTarget, DependencyEntityId, ResourceAttributes
		FROM otel_traces
		WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?
		ORDER BY Timestamp DESC
		LIMIT ` + itoa(limit+1)
	rows, err := s.read.Query(ctx, queryText, projectID, start, end)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	out := []SpanEdge{}
	truncated := false
	for rows.Next() {
		var row SpanEdge
		if err := rows.Scan(&row.Timestamp, &row.TraceID, &row.SpanID, &row.ParentSpanID, &row.ServiceName,
			&row.SpanKind, &row.EffectiveKind, &row.StatusCode, &row.Duration, &row.DependencyType,
			&row.DependencySystem, &row.DependencyTarget, &row.DependencyEntityID, &row.ResourceAttributes); err != nil {
			return nil, 0, false, err
		}
		if len(out) >= limit {
			truncated = true
			break
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}
	return out, len(out), truncated, nil
}

// ServiceSparklines returns per-minute entry-span request counts per service,
// aligned to the selected window with at most buckets points.
func (s *Service) ServiceSparklines(ctx context.Context, projectID string, start, end time.Time, buckets int) (map[string][]float64, error) {
	if !s.Available(ctx) {
		return nil, s.Err()
	}
	if buckets <= 0 || buckets > 60 {
		buckets = 12
	}
	rows, err := s.read.Query(ctx, `
		SELECT ServiceName, toUnixTimestamp(Minute), sum(RequestCount)
		FROM span_metrics_1m
		WHERE ProjectId = ? AND Minute >= ? AND Minute <= ?
		GROUP BY ServiceName, Minute
		ORDER BY Minute`, projectID, start.Truncate(time.Minute), end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	raw := map[string]map[int64]float64{}
	for rows.Next() {
		var svc string
		var minute int64
		var count float64
		if err := rows.Scan(&svc, &minute, &count); err != nil {
			return nil, err
		}
		if raw[svc] == nil {
			raw[svc] = map[int64]float64{}
		}
		raw[svc][minute] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	span := end.Sub(start)
	if span < time.Minute {
		span = time.Minute
	}
	step := span / time.Duration(buckets)
	if step < time.Minute {
		step = time.Minute
	}
	points := make([]int64, 0, buckets)
	for i := buckets - 1; i >= 0; i-- {
		points = append(points, start.Add(step*time.Duration(i)).Truncate(time.Minute).Unix())
	}
	out := map[string][]float64{}
	for svc, series := range raw {
		vals := make([]float64, len(points))
		for i, pt := range points {
			vals[i] = series[pt]
		}
		out[svc] = vals
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	if n < 0 {
		return "-" + itoa(-n)
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// Node is one service map node. Health uses crowsnest status terms: up at
// up to 1% errors, warn up to 5%, down above that.
type MapNode struct {
	ID           string    `json:"id"`
	Type         string    `json:"type"`
	EntityID     string    `json:"entityId,omitempty"`
	Name         string    `json:"name"`
	System       string    `json:"system,omitempty"`
	Language     string    `json:"language,omitempty"`
	RequestCount uint64    `json:"requestCount"`
	ErrorCount   uint64    `json:"errorCount"`
	ErrorRate    float64   `json:"errorRate"`
	Throughput   float64   `json:"throughput"`
	P95          float64   `json:"p95"`
	Health       string    `json:"health"`
	Sparkline    []float64 `json:"sparkline"`
}

// Edge is one service map edge. Service-to-service edges are sampled from the
// bounded span window; edges to dependency nodes come from dependency_metrics_1m.
type Edge struct {
	Source       string  `json:"source"`
	Target       string  `json:"target"`
	CallCount    uint64  `json:"callCount"`
	ErrorCount   uint64  `json:"errorCount"`
	ErrorRate    float64 `json:"errorRate"`
	Throughput   float64 `json:"throughput"`
	MeanDuration float64 `json:"meanDuration"`
	Sampled      bool    `json:"sampled"`
	Inferred     bool    `json:"inferred,omitempty"`
}

// MapSample describes the bounded span sample used for service edges.
type MapSample struct {
	SpanCount   int       `json:"spanCount"`
	MaxSpans    int       `json:"maxSpans"`
	CoveredFrom time.Time `json:"coveredFrom"`
	CoveredTo   time.Time `json:"coveredTo"`
	Truncated   bool      `json:"truncated"`
}

// ServiceMap is the response of GET /api/v1/service-map.
type ServiceMap struct {
	Range     map[string]string `json:"range"`
	Nodes     []MapNode         `json:"nodes"`
	Edges     []Edge            `json:"edges"`
	Sample    MapSample         `json:"sample"`
	Truncated bool              `json:"truncated"`
}

// MapInput supplies the whole-range views and the bounded newest-span sample.
type MapInput struct {
	ProjectID       string
	Start           time.Time
	End             time.Time
	Services        []ServiceMetric
	Dependencies    []DependencyMetric
	Spans           []SpanEdge
	Sparklines      map[string][]float64
	ServiceEntities map[string]string
	MaxSpans        int
	Truncated       bool
}

func errorRate(errors, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(errors) / float64(total)
}

func healthFor(rate float64, total uint64) string {
	if total == 0 {
		return "off"
	}
	if rate <= 0.01 {
		return "up"
	}
	if rate <= 0.05 {
		return "warn"
	}
	return "down"
}

// BuildServiceMap merges service RED, dependency RED and the bounded span
// sample into one project-scoped graph.
func BuildServiceMap(in MapInput) ServiceMap {
	windowSeconds := in.End.Sub(in.Start).Seconds()
	if windowSeconds <= 0 {
		windowSeconds = 1
	}
	if in.MaxSpans <= 0 {
		in.MaxSpans = 20000
	}
	nodes := map[string]*MapNode{}
	edges := map[string]*Edge{}
	addNode := func(n MapNode) *MapNode {
		if existing, ok := nodes[n.ID]; ok {
			return existing
		}
		copyNode := n
		nodes[n.ID] = &copyNode
		return &copyNode
	}
	addEdge := func(e Edge) {
		key := e.Source + "\x00" + e.Target
		if existing, ok := edges[key]; ok {
			existing.CallCount += e.CallCount
			existing.ErrorCount += e.ErrorCount
			if existing.MeanDuration == 0 {
				existing.MeanDuration = e.MeanDuration
			}
			existing.ErrorRate = errorRate(existing.ErrorCount, existing.CallCount)
			existing.Throughput = float64(existing.CallCount) / windowSeconds
			existing.Sampled = existing.Sampled || e.Sampled
			return
		}
		copyEdge := e
		copyEdge.ErrorRate = errorRate(copyEdge.ErrorCount, copyEdge.CallCount)
		copyEdge.Throughput = float64(copyEdge.CallCount) / windowSeconds
		edges[key] = &copyEdge
	}

	languages := map[string]string{}
	for i := range in.Spans {
		svc := in.Spans[i].ServiceName
		if svc == "" || languages[svc] != "" {
			continue
		}
		if lang := in.Spans[i].ResourceAttributes["telemetry.sdk.language"]; lang != "" {
			languages[svc] = lang
		}
	}
	for _, svc := range in.Services {
		id := "service:" + svc.ServiceName
		spark := in.Sparklines[svc.ServiceName]
		if spark == nil {
			spark = []float64{}
		}
		addNode(MapNode{
			ID: id, Type: "service", EntityID: in.ServiceEntities[svc.ServiceName], Name: svc.ServiceName,
			Language:     languages[svc.ServiceName],
			RequestCount: svc.RequestCount, ErrorCount: svc.ErrorCount,
			ErrorRate: errorRate(svc.ErrorCount, svc.RequestCount), Throughput: float64(svc.RequestCount) / windowSeconds,
			P95: svc.P95, Health: healthFor(errorRate(svc.ErrorCount, svc.RequestCount), svc.RequestCount), Sparkline: spark,
		})
	}

	// Dependency nodes and whole-range service -> dependency edges from
	// dependency_metrics_1m.
	type depAgg struct {
		node MapNode
		from map[string]struct{}
	}
	deps := map[string]*depAgg{}
	for _, dep := range in.Dependencies {
		depID := dep.DependencyEntity
		if depID == "" {
			depID = dep.DependencyType + ":" + dep.DependencyTarget
		}
		id := "dep:" + depID
		agg, ok := deps[id]
		if !ok {
			agg = &depAgg{node: MapNode{ID: id, Type: dep.DependencyType, EntityID: dep.DependencyEntity, Name: dep.DependencyTarget, System: dep.DependencySystem, Sparkline: []float64{}}, from: map[string]struct{}{}}
			deps[id] = agg
		}
		agg.node.RequestCount += dep.CallCount
		agg.node.ErrorCount += dep.ErrorCount
		if dep.P95 > agg.node.P95 {
			agg.node.P95 = dep.P95
		}
		source := "service:" + dep.ServiceName
		agg.from[source] = struct{}{}
		addEdge(Edge{
			Source: source, Target: id, CallCount: dep.CallCount, ErrorCount: dep.ErrorCount,
			MeanDuration: durationMean(dep.DurationSum, dep.CallCount), Sampled: false,
		})
	}
	for id, agg := range deps {
		n := agg.node
		n.ErrorRate = errorRate(n.ErrorCount, n.RequestCount)
		n.Throughput = float64(n.RequestCount) / windowSeconds
		n.Health = healthFor(n.ErrorRate, n.RequestCount)
		addNode(n)
		_ = id
	}

	// Service-to-service edges from the bounded newest-span window.
	byTraceSpan := make(map[string]*SpanEdge, len(in.Spans))
	hasChildOtherService := map[string]bool{}
	for i := range in.Spans {
		sp := &in.Spans[i]
		if sp.SpanID != "" {
			byTraceSpan[sp.TraceID+"\x00"+sp.SpanID] = sp
		}
	}
	type spanMetrics struct {
		calls    uint64
		errors   uint64
		durSum   int64
		inferred bool
	}
	sampledEdges := map[string]*spanMetrics{}
	for i := range in.Spans {
		child := &in.Spans[i]
		if child.ParentSpanID == "" {
			continue
		}
		parent := byTraceSpan[child.TraceID+"\x00"+child.ParentSpanID]
		if parent == nil || parent.ServiceName == "" || child.ServiceName == "" || parent.ServiceName == child.ServiceName {
			continue
		}
		writtenPair := hasWrittenKind(parent.SpanKind) && hasWrittenKind(child.SpanKind)
		inferred := false
		if writtenPair {
			if !(parent.SpanKind == "client" || parent.SpanKind == "producer") || !(child.SpanKind == "server" || child.SpanKind == "consumer") {
				continue
			}
		} else {
			inferred = true
		}
		hasChildOtherService[parent.TraceID+"\x00"+parent.SpanID] = true
		source := "service:" + parent.ServiceName
		target := "service:" + child.ServiceName
		// Caller-side duration is used when a client span exists.
		duration := child.Duration
		if parent.SpanKind == "client" || parent.SpanKind == "producer" || parent.EffectiveKind == "client" || parent.EffectiveKind == "producer" {
			duration = parent.Duration
		}
		key := source + "\x00" + target
		m := sampledEdges[key]
		if m == nil {
			m = &spanMetrics{}
			sampledEdges[key] = m
		}
		m.calls++
		if child.StatusCode == "error" || parent.StatusCode == "error" {
			m.errors++
		}
		m.durSum += duration
		m.inferred = m.inferred || inferred
		if nodes[source] == nil {
			addNode(MapNode{ID: source, Type: "service", Name: parent.ServiceName, Sparkline: []float64{}, Health: "off"})
		}
		if nodes[target] == nil {
			addNode(MapNode{ID: target, Type: "service", Name: child.ServiceName, Sparkline: []float64{}, Health: "off"})
		}
	}
	for key, m := range sampledEdges {
		parts := splitKey(key)
		addEdge(Edge{
			Source: parts[0], Target: parts[1], CallCount: m.calls, ErrorCount: m.errors,
			MeanDuration: durationMean(uint64(m.durSum), m.calls), Sampled: true, Inferred: m.inferred,
		})
	}

	nodeList := make([]MapNode, 0, len(nodes))
	for _, n := range nodes {
		nodeList = append(nodeList, *n)
	}
	sort.Slice(nodeList, func(i, j int) bool {
		if nodeList[i].Type != nodeList[j].Type {
			if nodeList[i].Type == "service" {
				return true
			}
			if nodeList[j].Type == "service" {
				return false
			}
			return nodeList[i].Type < nodeList[j].Type
		}
		if nodeList[i].RequestCount != nodeList[j].RequestCount {
			return nodeList[i].RequestCount > nodeList[j].RequestCount
		}
		return nodeList[i].Name < nodeList[j].Name
	})
	edgeList := make([]Edge, 0, len(edges))
	for _, e := range edges {
		edgeList = append(edgeList, *e)
	}
	sort.Slice(edgeList, func(i, j int) bool {
		if edgeList[i].Source != edgeList[j].Source {
			return edgeList[i].Source < edgeList[j].Source
		}
		return edgeList[i].Target < edgeList[j].Target
	})
	coveredFrom, coveredTo := in.End, in.End
	if len(in.Spans) > 0 {
		coveredFrom, coveredTo = in.Spans[len(in.Spans)-1].Timestamp, in.Spans[0].Timestamp
	}
	return ServiceMap{
		Range: map[string]string{"from": in.Start.UTC().Format(time.RFC3339), "to": in.End.UTC().Format(time.RFC3339)},
		Nodes: nodeList, Edges: edgeList,
		Sample:    MapSample{SpanCount: len(in.Spans), MaxSpans: in.MaxSpans, CoveredFrom: coveredFrom.UTC(), CoveredTo: coveredTo.UTC(), Truncated: in.Truncated},
		Truncated: in.Truncated,
	}
}

// FilterServiceMap returns the subgraph within hops of any focus node. Focus
// may name a node id, entity id or service/dependency name.
func FilterServiceMap(m ServiceMap, focus []string, hops int) ServiceMap {
	if len(focus) == 0 {
		return m
	}
	if hops <= 0 {
		hops = 1
	}
	if hops > 2 {
		hops = 2
	}
	adj := map[string][]string{}
	for _, e := range m.Edges {
		adj[e.Source] = append(adj[e.Source], e.Target)
		adj[e.Target] = append(adj[e.Target], e.Source)
	}
	keep := map[string]bool{}
	var queue []string
	for _, f := range focus {
		for _, n := range m.Nodes {
			if n.ID == f || n.EntityID == f || n.Name == f {
				if !keep[n.ID] {
					keep[n.ID] = true
					queue = append(queue, n.ID)
				}
			}
		}
	}
	for depth := 0; depth < hops && len(queue) > 0; depth++ {
		var next []string
		for _, id := range queue {
			for _, nb := range adj[id] {
				if !keep[nb] {
					keep[nb] = true
					next = append(next, nb)
				}
			}
		}
		queue = next
	}
	out := ServiceMap{Range: m.Range, Sample: m.Sample, Truncated: m.Truncated}
	for _, n := range m.Nodes {
		if keep[n.ID] {
			out.Nodes = append(out.Nodes, n)
		}
	}
	for _, e := range m.Edges {
		if keep[e.Source] && keep[e.Target] {
			out.Edges = append(out.Edges, e)
		}
	}
	if out.Nodes == nil {
		out.Nodes = []MapNode{}
	}
	if out.Edges == nil {
		out.Edges = []Edge{}
	}
	return out
}

func hasWrittenKind(kind string) bool {
	return kind != "" && kind != "unspecified"
}

func durationMean(sum uint64, calls uint64) float64 {
	if calls == 0 {
		return 0
	}
	return float64(sum) / float64(calls)
}

func splitKey(key string) [2]string {
	for i := 0; i < len(key); i++ {
		if key[i] == 0 {
			return [2]string{key[:i], key[i+1:]}
		}
	}
	return [2]string{key, ""}
}
