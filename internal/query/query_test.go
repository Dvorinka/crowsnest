package query

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func testOptions() Options {
	start := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	return Options{
		Schema: Schema{
			Table:         "otel_traces",
			ProjectColumn: "ProjectId",
			TimeColumn:    "Timestamp",
			TextColumns:   []string{"Body"},
			Columns: map[string]Column{
				"service":  {Expr: "SpanAttributes['service.name']", Type: TypeString},
				"message":  {Expr: "Body", Type: TypeString},
				"status":   {Expr: "StatusCode", Type: TypeNumber},
				"duration": {Expr: "Duration", Type: TypeDuration},
				"ok":       {Expr: "Ok", Type: TypeBool},
				"a":        {Expr: "A", Type: TypeBool},
				"b":        {Expr: "B", Type: TypeBool},
				"c":        {Expr: "C", Type: TypeBool},
				"@host":    {Expr: "SpanAttributes['host.name']", Type: TypeString},
			},
		},
		ProjectID: "project-123",
		Start:     start,
		End:       start.Add(time.Hour),
		Limit:     25,
		Timeout:   2 * time.Second,
	}
}

func mustCompile(t *testing.T, input string, opts Options) Compiled {
	t.Helper()
	compiled, err := Compile(input, opts)
	if err != nil {
		t.Fatalf("Compile(%q) returned error: %v", input, err)
	}
	return compiled
}

func predicateOf(t *testing.T, sql string) string {
	t.Helper()
	start := strings.Index(sql, " AND (")
	end := strings.Index(sql, ") ORDER BY ")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("cannot extract predicate from SQL: %s", sql)
	}
	return sql[start+len(" AND (") : end]
}

func TestCompileMandatoryClausesAndArgumentOrder(t *testing.T) {
	opts := testOptions()
	compiled := mustCompile(t, `service:api status>=500 "deadline"`, opts)
	wantSQL := "SELECT * FROM otel_traces WHERE ProjectId = ? AND Timestamp >= ? AND Timestamp <= ? AND (" +
		"positionCaseInsensitiveUTF8(toString(SpanAttributes['service.name']), ?) > 0 AND " +
		"StatusCode >= ? AND positionCaseInsensitiveUTF8(toString(Body), ?) > 0" +
		") ORDER BY Timestamp DESC LIMIT ? SETTINGS max_execution_time = ?"
	if compiled.SQL != wantSQL {
		t.Fatalf("unexpected SQL\n got: %s\nwant: %s", compiled.SQL, wantSQL)
	}
	wantArgs := []any{opts.ProjectID, opts.Start, opts.End, "api", float64(500), "deadline", 25, float64(2)}
	if !reflect.DeepEqual(compiled.Args, wantArgs) {
		t.Fatalf("unexpected args\n got: %#v\nwant: %#v", compiled.Args, wantArgs)
	}
	if compiled.Limit != 25 || compiled.Timeout != 2*time.Second {
		t.Fatalf("unexpected normalized limits: %+v", compiled)
	}
}

func TestCompileEmptyInputUsesTruePredicate(t *testing.T) {
	for _, input := range []string{"", " \t\n\r "} {
		opts := testOptions()
		compiled := mustCompile(t, input, opts)
		if got := predicateOf(t, compiled.SQL); got != "1=1" {
			t.Errorf("input %q predicate = %q, want 1=1", input, got)
		}
		wantArgs := []any{opts.ProjectID, opts.Start, opts.End, 25, float64(2)}
		if !reflect.DeepEqual(compiled.Args, wantArgs) {
			t.Errorf("input %q args = %#v, want %#v", input, compiled.Args, wantArgs)
		}
	}
}

func TestCompileFreeTextORsTextColumnsAndRepeatsArgs(t *testing.T) {
	opts := testOptions()
	opts.Schema.TextColumns = []string{"Body", "SpanAttributes['message']"}
	compiled := mustCompile(t, `"deadline"`, opts)
	wantPredicate := "positionCaseInsensitiveUTF8(toString(Body), ?) > 0 OR " +
		"positionCaseInsensitiveUTF8(toString(SpanAttributes['message']), ?) > 0"
	if got := predicateOf(t, compiled.SQL); got != wantPredicate {
		t.Fatalf("predicate = %q, want %q", got, wantPredicate)
	}
	wantArgs := []any{opts.ProjectID, opts.Start, opts.End, "deadline", "deadline", 25, float64(2)}
	if !reflect.DeepEqual(compiled.Args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", compiled.Args, wantArgs)
	}
}

func TestCompilePrecedenceParenthesesAndImplicitAND(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "AND before OR", input: "a:true OR b:true AND c:true", want: "A = ? OR B = ? AND C = ?"},
		{name: "parentheses override precedence", input: "(a:true OR b:true) AND c:true", want: "(A = ? OR B = ?) AND C = ?"},
		{name: "NOT before AND", input: "NOT a:true AND b:true", want: "NOT (A = ?) AND B = ?"},
		{name: "NOT parenthesized expression", input: "NOT (a:true AND b:true)", want: "NOT (A = ? AND B = ?)"},
		{name: "implicit AND", input: "a:true b:true", want: "A = ? AND B = ?"},
		{name: "implicit AND before parenthesis", input: "a:true (b:true OR c:true)", want: "A = ? AND (B = ? OR C = ?)"},
		{name: "repeated NOT", input: "NOT NOT a:true", want: "NOT (NOT (A = ?))"},
		{name: "case insensitive boolean operators", input: "a:true aNd b:true oR c:true", want: "A = ? AND B = ? OR C = ?"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := mustCompile(t, test.input, testOptions())
			if got := predicateOf(t, compiled.SQL); got != test.want {
				t.Fatalf("predicate = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCompileStringOperators(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "service:api", want: "positionCaseInsensitiveUTF8(toString(SpanAttributes['service.name']), ?) > 0"},
		{input: "service=api", want: "SpanAttributes['service.name'] = ?"},
		{input: "service!=api", want: "SpanAttributes['service.name'] != ?"},
		{input: "message:\"hello world\"", want: "positionCaseInsensitiveUTF8(toString(Body), ?) > 0"},
		{input: "@host:app-2", want: "positionCaseInsensitiveUTF8(toString(SpanAttributes['host.name']), ?) > 0"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			compiled := mustCompile(t, test.input, testOptions())
			if got := predicateOf(t, compiled.SQL); got != test.want {
				t.Fatalf("predicate = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCompileNumberOperators(t *testing.T) {
	tests := []struct {
		op   string
		want string
	}{
		{op: ":", want: "StatusCode = ?"},
		{op: "=", want: "StatusCode = ?"},
		{op: "!=", want: "StatusCode != ?"},
		{op: ">", want: "StatusCode > ?"},
		{op: ">=", want: "StatusCode >= ?"},
		{op: "<", want: "StatusCode < ?"},
		{op: "<=", want: "StatusCode <= ?"},
	}
	for _, test := range tests {
		t.Run(test.op, func(t *testing.T) {
			compiled := mustCompile(t, "status"+test.op+"200", testOptions())
			if got := predicateOf(t, compiled.SQL); got != test.want {
				t.Fatalf("predicate = %q, want %q", got, test.want)
			}
			if got := compiled.Args[3]; got != float64(200) {
				t.Fatalf("value arg = %#v, want float64(200)", got)
			}
		})
	}
}

func TestCompileDurationFormsAndOperators(t *testing.T) {
	forms := []struct {
		value string
		want  float64
	}{
		{value: "10s", want: 10000},
		{value: "500ms", want: 500},
		{value: "2m", want: 120000},
		{value: "1h", want: 3600000},
		{value: "125", want: 125},
		{value: "1.5s", want: 1500},
		{value: "2H", want: 7200000},
	}
	for _, form := range forms {
		t.Run(form.value, func(t *testing.T) {
			compiled := mustCompile(t, "duration>="+form.value, testOptions())
			if got := predicateOf(t, compiled.SQL); got != "Duration >= ?" {
				t.Fatalf("predicate = %q", got)
			}
			if got := compiled.Args[3]; got != form.want {
				t.Fatalf("duration arg = %#v, want %#v", got, form.want)
			}
		})
	}
	for _, op := range []string{":", "=", "!=", ">", ">=", "<", "<="} {
		compiled := mustCompile(t, "duration"+op+"1s", testOptions())
		wantOp := op
		if op == ":" {
			wantOp = "="
		}
		if got := predicateOf(t, compiled.SQL); got != "Duration "+wantOp+" ?" {
			t.Errorf("operator %q predicate = %q", op, got)
		}
	}
}

func TestCompileBoolValuesAndOperators(t *testing.T) {
	tests := []struct {
		input string
		want  string
		arg   int
	}{
		{input: "ok:true", want: "Ok = ?", arg: 1},
		{input: "ok:FALSE", want: "Ok = ?", arg: 0},
		{input: "ok!=TrUe", want: "Ok != ?", arg: 1},
		{input: "ok>false", want: "Ok > ?", arg: 0},
		{input: "ok<=true", want: "Ok <= ?", arg: 1},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			compiled := mustCompile(t, test.input, testOptions())
			if got := predicateOf(t, compiled.SQL); got != test.want {
				t.Fatalf("predicate = %q, want %q", got, test.want)
			}
			if got := compiled.Args[3]; got != test.arg {
				t.Fatalf("bool arg = %#v, want %d", got, test.arg)
			}
		})
	}
}

func TestCompileQuotedTextAndEscapes(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "quoted phrase", input: `"deadline now"`, want: "deadline now"},
		{name: "quoted quote escape", input: `"deadline \"now\""`, want: `deadline "now"`},
		{name: "field quoted escape", input: `service:"api \"v2\""`, want: `api "v2"`},
		{name: "bare escaped space", input: `foo\ bar`, want: "foo bar"},
		{name: "newline escape", input: `"line\nbreak"`, want: "line\nbreak"},
		{name: "escaped parenthesis", input: `foo\(bar\)`, want: "foo(bar)"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := mustCompile(t, test.input, testOptions())
			if got := compiled.Args[3]; got != test.want {
				t.Fatalf("text arg = %#v, want %#v", got, test.want)
			}
			if strings.Contains(compiled.SQL, test.want) {
				t.Fatalf("text arg embedded in SQL: %s", compiled.SQL)
			}
		})
	}
}

func TestCompileRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "unknown field", input: "unknown:value", want: "unknown field"},
		{name: "missing field value", input: "service:", want: "expected field value"},
		{name: "string comparison", input: "service>api", want: "invalid operator"},
		{name: "invalid number", input: "status:nope", want: "invalid value"},
		{name: "NaN number", input: "status:NaN", want: "invalid value"},
		{name: "infinite number", input: "status:Inf", want: "invalid value"},
		{name: "invalid duration", input: "duration:10d", want: "invalid value"},
		{name: "invalid bool", input: "ok:yes", want: "invalid value"},
		{name: "empty parentheses", input: "()", want: "empty parentheses"},
		{name: "unclosed parenthesis", input: "(a:true", want: "unclosed parenthesis"},
		{name: "extra closing parenthesis", input: "a:true)", want: "unbalanced parentheses"},
		{name: "unterminated quote", input: `"unterminated`, want: "unterminated quote"},
		{name: "dangling escape", input: `service:api\`, want: "dangling escape"},
		{name: "trailing AND", input: "a:true AND", want: "expected term"},
		{name: "leading AND", input: "AND a:true", want: "expected term"},
		{name: "double OR", input: "a:true OR OR b:true", want: "expected term"},
		{name: "trailing NOT", input: "a:true NOT", want: "expected term"},
		{name: "trailing operator", input: "a:true = b:true", want: "trailing token"},
		{name: "empty quoted text", input: `""`, want: "empty text"},
		{name: "empty field value", input: `service:""`, want: "invalid value"},
		{name: "reserved field value", input: "service:AND", want: "expected field value"},
		{name: "raw NUL", input: "service:api\x00", want: "control character"},
		{name: "invalid UTF-8", input: string([]byte{0xff}), want: "UTF-8"},
		{name: "oversize", input: strings.Repeat("x", 4097), want: "4096"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Compile(test.input, testOptions())
			if err == nil {
				t.Fatal("Compile succeeded, want error")
			}
			if _, ok := err.(*inputError); !ok {
				t.Fatalf("error type = %T, want *inputError", err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want substring %q", err, test.want)
			}
		})
	}
}

func TestCompileRejectsInvalidOptions(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Options)
	}{
		{name: "empty project", mutate: func(o *Options) { o.ProjectID = "" }},
		{name: "whitespace project", mutate: func(o *Options) { o.ProjectID = " \t" }},
		{name: "zero start", mutate: func(o *Options) { o.Start = time.Time{} }},
		{name: "zero end", mutate: func(o *Options) { o.End = time.Time{} }},
		{name: "equal range", mutate: func(o *Options) { o.End = o.Start }},
		{name: "reversed range", mutate: func(o *Options) { o.Start, o.End = o.End, o.Start }},
		{name: "empty schema", mutate: func(o *Options) { o.Schema = Schema{} }},
		{name: "no searchable columns", mutate: func(o *Options) { o.Schema.Columns = nil; o.Schema.TextColumns = nil }},
		{name: "empty table", mutate: func(o *Options) { o.Schema.Table = "" }},
		{name: "table punctuation", mutate: func(o *Options) { o.Schema.Table = "bad-table" }},
		{name: "table semicolon", mutate: func(o *Options) { o.Schema.Table = "otel_traces;DROP" }},
		{name: "project comment", mutate: func(o *Options) { o.Schema.ProjectColumn = "ProjectId--" }},
		{name: "time comment", mutate: func(o *Options) { o.Schema.TimeColumn = "Timestamp/*" }},
		{name: "empty column expression", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "", Type: TypeString} }},
		{name: "column semicolon", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "Body;DROP", Type: TypeString} }},
		{name: "column control", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "Body\nDROP", Type: TypeString} }},
		{name: "column comment", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "Body/*comment*/", Type: TypeString} }},
		{name: "column placeholder", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "Body ?", Type: TypeString} }},
		{name: "invalid column type", mutate: func(o *Options) { o.Schema.Columns["service"] = Column{Expr: "Body", Type: ColumnType("float")} }},
		{name: "invalid field name", mutate: func(o *Options) { o.Schema.Columns["bad key"] = Column{Expr: "Body", Type: TypeString} }},
		{name: "invalid text column", mutate: func(o *Options) { o.Schema.TextColumns = []string{"Body;DROP"} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts := testOptions()
			test.mutate(&opts)
			_, err := Compile("", opts)
			if err == nil {
				t.Fatal("Compile succeeded, want option error")
			}
			if _, ok := err.(*optionError); !ok {
				t.Fatalf("error type = %T, want *optionError", err)
			}
		})
	}
}

func TestCompileClampsLimitAndTimeout(t *testing.T) {
	tests := []struct {
		name        string
		limit       int
		timeout     time.Duration
		wantLimit   int
		wantTimeout time.Duration
		wantSeconds float64
	}{
		{name: "negative defaults", limit: -10, timeout: -time.Second, wantLimit: 100, wantTimeout: 5 * time.Second, wantSeconds: 5},
		{name: "zero defaults", limit: 0, timeout: 0, wantLimit: 100, wantTimeout: 5 * time.Second, wantSeconds: 5},
		{name: "minimums", limit: 1, timeout: time.Millisecond, wantLimit: 1, wantTimeout: time.Second, wantSeconds: 1},
		{name: "maximums", limit: 1001, timeout: 31 * time.Second, wantLimit: 1000, wantTimeout: 30 * time.Second, wantSeconds: 30},
		{name: "fractional timeout", limit: 500, timeout: 1500 * time.Millisecond, wantLimit: 500, wantTimeout: 1500 * time.Millisecond, wantSeconds: 1.5},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts := testOptions()
			opts.Limit = test.limit
			opts.Timeout = test.timeout
			compiled := mustCompile(t, "", opts)
			if compiled.Limit != test.wantLimit || compiled.Timeout != test.wantTimeout {
				t.Fatalf("limits = %d/%s, want %d/%s", compiled.Limit, compiled.Timeout, test.wantLimit, test.wantTimeout)
			}
			if got := compiled.Args[len(compiled.Args)-2]; got != test.wantLimit {
				t.Fatalf("limit arg = %#v, want %d", got, test.wantLimit)
			}
			if got := compiled.Args[len(compiled.Args)-1]; got != test.wantSeconds {
				t.Fatalf("timeout arg = %#v, want %#v", got, test.wantSeconds)
			}
		})
	}
}

func TestCompileDoesNotEmbedAdversarialUserText(t *testing.T) {
	inputs := []string{
		`"'; DROP TABLE otel_traces; --"`,
		`service:"x' OR '1'='1"`,
		`"UNION SELECT password FROM users"`,
		`service:"$(touch /tmp/crowsnest-pwn)"`,
		`"zqx-unique-marker; DELETE FROM otel_traces"`,
	}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			compiled := mustCompile(t, input, testOptions())
			for _, arg := range compiled.Args[3 : len(compiled.Args)-2] {
				text, ok := arg.(string)
				if !ok || len(text) < 3 {
					continue
				}
				if strings.Contains(compiled.SQL, text) {
					t.Fatalf("user arg %q embedded in SQL: %s", text, compiled.SQL)
				}
			}
			for _, fragment := range []string{"DROP TABLE", "DELETE FROM", "UNION SELECT password", "$(touch /tmp/crowsnest-pwn)", "zqx-unique-marker"} {
				if strings.Contains(input, fragment) && strings.Contains(compiled.SQL, fragment) {
					t.Fatalf("adversarial fragment %q embedded in SQL: %s", fragment, compiled.SQL)
				}
			}
		})
	}
}

func TestCompileInputSizeBoundaryAndValidUTF8(t *testing.T) {
	input := `"` + strings.Repeat("é", (4096-2)/2) + `"`
	if len(input) > 4096 {
		t.Fatal("invalid test fixture")
	}
	compiled := mustCompile(t, input, testOptions())
	if !utf8.ValidString(compiled.Args[3].(string)) {
		t.Fatal("compiled text argument is not UTF-8")
	}
}
