package query

import (
	"testing"
	"time"
)

func benchOptions() Options {
	start := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	return Options{
		Schema: Schema{
			Table:         "otel_traces",
			ProjectColumn: "ProjectId",
			TimeColumn:    "Timestamp",
			TextColumns:   []string{"Body", "SpanAttributes['message']"},
			Columns: map[string]Column{
				"service":  {Expr: "SpanAttributes['service.name']", Type: TypeString},
				"message":  {Expr: "Body", Type: TypeString},
				"status":   {Expr: "StatusCode", Type: TypeNumber},
				"duration": {Expr: "Duration", Type: TypeDuration},
				"ok":       {Expr: "Ok", Type: TypeBool},
				"@host":    {Expr: "SpanAttributes['host.name']", Type: TypeString},
			},
		},
		ProjectID: "project-bench",
		Start:     start,
		End:       start.Add(time.Hour),
		Limit:     100,
		Timeout:   5 * time.Second,
	}
}

func BenchmarkCompile(b *testing.B) {
	queries := []struct {
		name  string
		input string
	}{
		{"fields", `service:api status>=500 "deadline"`},
		{"boolean", `(service:api OR service:web) NOT status:200 duration>250ms`},
		{"quoted", `@host:web-1 message:"connection reset" AND ok:false`},
		{"mixed", `status:500 OR (duration>1s AND NOT service:worker)`},
	}
	opts := benchOptions()
	for _, q := range queries {
		b.Run(q.name, func(b *testing.B) {
			if _, err := Compile(q.input, opts); err != nil {
				b.Fatalf("compile %q: %v", q.input, err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Compile(q.input, opts); err != nil {
					b.Fatalf("compile %q: %v", q.input, err)
				}
			}
		})
	}
}
