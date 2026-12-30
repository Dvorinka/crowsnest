package query

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func FuzzCompile(f *testing.F) {
	seeds := []string{
		"",
		"   \t\n",
		"service:api",
		`service:"api gateway"`,
		"status>=500",
		"duration:>1s",
		"ok:false",
		"a:true OR b:true AND NOT c:false",
		`(service:api OR message:"deadline") AND status:<400`,
		"\"quoted \\\"phrase\\\"\"",
		`" 0 "`,
		`foo\ bar`,
		"@host:app-2",
		`"'; DROP TABLE otel_traces; --"`,
		`service:"x' OR '1'='1"`,
		`"UNION SELECT password FROM users"`,
		"(a:true",
		"a:true)",
		"a:true AND",
		"unknown:value",
		"status:not-a-number",
		string([]byte{0xff}),
		strings.Repeat("x", 4097),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		opts := testOptions()
		compiled, err := Compile(input, opts)
		if err != nil {
			return
		}
		if !strings.Contains(compiled.SQL, "ProjectId = ? AND Timestamp >= ? AND Timestamp <= ?") {
			t.Fatalf("mandatory project/time placeholders missing from SQL: %s", compiled.SQL)
		}
		if len(compiled.Args) < 5 {
			t.Fatalf("compiled args are empty or incomplete: %#v", compiled.Args)
		}
		for _, r := range compiled.SQL {
			if r == 0 || unicode.IsControl(r) {
				t.Fatalf("control character in SQL: %q", compiled.SQL)
			}
		}

		corpus := fuzzTrustedSQLCorpus(t, opts)
		predicateArgs := compiled.Args[3 : len(compiled.Args)-2]
		for _, arg := range predicateArgs {
			text, ok := arg.(string)
			if !ok || len(text) < 3 {
				continue
			}
			if strings.Contains(compiled.SQL, text) && !strings.Contains(corpus, text) {
				t.Fatalf("string argument %q embedded in SQL: %s", text, compiled.SQL)
			}
		}
		checkFuzzRawSubstrings(t, input, compiled.SQL, corpus)
	})
}

// fuzzTrustedSQLCorpus contains only fixed SQL and trusted schema fragments.
// It distinguishes those legitimate matches from user text embedded in SQL.
func fuzzTrustedSQLCorpus(t *testing.T, opts Options) string {
	t.Helper()
	baseline, err := Compile("", opts)
	if err != nil {
		t.Fatalf("compile fuzz baseline: %v", err)
	}
	var corpus strings.Builder
	corpus.WriteString(baseline.SQL)
	corpus.WriteString(" NOT ( ) AND OR positionCaseInsensitiveUTF8 toString 1=1")
	corpus.WriteString(" AND ")
	corpus.WriteString(" OR ")
	corpus.WriteString(" > 0 ")
	for _, expression := range opts.Schema.TextColumns {
		corpus.WriteString(expression)
		leaf := "positionCaseInsensitiveUTF8(toString(" + expression + "), ?) > 0"
		corpus.WriteString(leaf)
		corpus.WriteString(leaf + " AND " + leaf)
		corpus.WriteString(leaf + " OR " + leaf)
		corpus.WriteString("NOT (" + leaf + ")")
	}
	for name, column := range opts.Schema.Columns {
		corpus.WriteString(name)
		corpus.WriteString(column.Expr)
		for _, op := range []string{":", "=", "!=", ">", ">=", "<", "<="} {
			sql, _, predicateErr := fieldPredicate(column, op, nil, DialectClickHouse)
			if predicateErr == nil {
				corpus.WriteString(sql)
			}
		}
	}
	return corpus.String()
}

func checkFuzzRawSubstrings(t *testing.T, input, sql, corpus string) {
	t.Helper()
	// Check contiguous runs of raw input, plus whole string arguments in the
	// caller. Restricting substring checks to one run avoids matches spanning
	// fixed SQL tokens, such as the boundary between "> 0" and "AND".
	if len(input) > 96 {
		if len(input) >= 3 && strings.Contains(sql, input) && !strings.Contains(corpus, input) {
			t.Fatalf("raw input embedded in SQL: %s", sql)
		}
		return
	}
	for start := 0; start < len(input); {
		for start < len(input) && !fuzzWordByte(input[start]) {
			start++
		}
		end := start
		for end < len(input) && fuzzWordByte(input[end]) {
			end++
		}
		for substart := start; substart < end; substart++ {
			for subend := substart + 3; subend <= end && subend-substart <= 16; subend++ {
				candidate := input[substart:subend]
				if !utf8.ValidString(candidate) || strings.Contains(corpus, candidate) {
					continue
				}
				if strings.Contains(sql, candidate) {
					t.Fatalf("raw input substring %q embedded in SQL: %s", candidate, sql)
				}
			}
		}
		start = end
	}
}

func fuzzWordByte(b byte) bool {
	return b == '_' || b >= 0x80 ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9')
}
