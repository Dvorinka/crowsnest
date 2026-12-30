// Package query compiles the crowsnest search syntax into parameterised
// ClickHouse SQL. Schema table names and SQL expressions are trusted server
// configuration; search text is only ever returned in Compiled.Args.
//
// Grammar (whitespace separates terms, and adjacent terms imply AND):
//
//	expression = orExpression
//	orExpression = andExpression { OR andExpression }
//	andExpression = unaryExpression { [AND] unaryExpression }
//	unaryExpression = [NOT] unaryExpression | primary
//	primary = term | "(" expression ")"
//	term = text | field operator value
//	text = bareWord | "quoted phrase"
//	field = a key in Schema.Columns
//	operator = ":" | "=" | "!=" | ">" | ">=" | "<" | "<="
//	value = bareWord | "quoted phrase"
//
// AND, OR and NOT are case-insensitive reserved words when unquoted. NOT has
// the highest precedence, followed by AND and then OR. Quotes and backslash
// escapes allow whitespace, parentheses and operators in text; \n, \r and \t
// have their usual meanings and a backslash before any other character quotes
// that character. Empty input compiles to the predicate 1=1.
//
// A string field's ':' operator means case-insensitive contains; '=' and '!='
// mean exact equality and inequality. For number, duration and bool fields,
// ':' means equality and the other operators have their usual meanings. Number
// values are bound as float64. Duration values are bound as float64
// milliseconds: a plain number is milliseconds, and the suffixes ms, s, m and
// h (case-insensitive) select milliseconds, seconds, minutes and hours. Bool
// values accept true and false case-insensitively and are bound as int 1 or 0;
// bool comparisons therefore compare those numeric values.
//
// Every compiled query has a project predicate, an inclusive time range, a
// bound LIMIT and a bound SETTINGS max_execution_time. Args are ordered as
// ProjectID, Start, End, predicate arguments from left to right, Limit (int),
// and timeout seconds (float64). Limits default to 100 and are clamped to
// 1..1000; timeouts default to 5s and are clamped to 1s..30s.
package query

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ColumnType describes the value type used to compile a field predicate.
type ColumnType string

const (
	TypeString   ColumnType = "string"
	TypeNumber   ColumnType = "number"
	TypeDuration ColumnType = "duration"
	TypeBool     ColumnType = "bool"
)

// Column maps a search field to a trusted ClickHouse SQL expression.
type Column struct {
	Expr string
	Type ColumnType
}

// Schema describes a trusted telemetry table and its searchable columns.
type Schema struct {
	Table         string
	ProjectColumn string
	TimeColumn    string
	TextColumns   []string
	Columns       map[string]Column
}

// Dialect selects the SQL expression syntax for a compiled query. The empty
// value and DialectClickHouse produce ClickHouse SQL; DialectPostgres produces
// PostgreSQL-compatible predicates (used by the PostgreSQL-first telemetry
// store).
type Dialect string

const (
	DialectClickHouse Dialect = ""
	DialectPostgres   Dialect = "postgres"
)

// Options supplies the mandatory query scope and resource limits.
type Options struct {
	Schema    Schema
	ProjectID string
	Start     time.Time
	End       time.Time
	Limit     int
	Timeout   time.Duration
	Dialect   Dialect
}

// Compiled is a parameterised ClickHouse query and its normalized limits.
type Compiled struct {
	SQL     string
	Args    []any
	Limit   int
	Timeout time.Duration
}

type inputError struct {
	message string
}

func (e *inputError) Error() string { return "query: invalid input: " + e.message }

type optionError struct {
	message string
}

func (e *optionError) Error() string { return "query: invalid options: " + e.message }

func inputErrorf(format string, args ...any) error {
	return &inputError{message: fmt.Sprintf(format, args...)}
}

func optionErrorf(format string, args ...any) error {
	return &optionError{message: fmt.Sprintf(format, args...)}
}

var identifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// compilePredicate parses input and returns the SQL predicate and its bound
// arguments without the surrounding scope/time/limit clauses.
func compilePredicate(input string, opts Options) (string, []any, int, time.Duration, error) {
	limit, timeout, err := normalizeOptions(opts)
	if err != nil {
		return "", nil, 0, 0, err
	}
	if err := validateInput(input); err != nil {
		return "", nil, 0, 0, err
	}
	var root *node
	if strings.TrimSpace(input) == "" {
		root = &node{kind: leafNode, sql: "1=1"}
	} else {
		tokens, lexErr := lex(input)
		if lexErr != nil {
			return "", nil, 0, 0, lexErr
		}
		p := parser{tokens: tokens, schema: opts.Schema, dialect: opts.Dialect}
		root, err = p.parse()
		if err != nil {
			return "", nil, 0, 0, err
		}
	}
	predicateArgs := make([]any, 0)
	predicate := renderNode(root, &predicateArgs)
	return predicate, predicateArgs, limit, timeout, nil
}

// CompileWhere parses input and returns only the compiled predicate and its
// arguments. It lets SQL writers for other dialects (such as PostgreSQL)
// compose their own scope, time, ordering and limit clauses.
func CompileWhere(input string, opts Options) (string, []any, int, time.Duration, error) {
	return compilePredicate(input, opts)
}

// Compile parses input and compiles it with the mandatory project, time,
// limit and timeout predicates. No user-controlled text is added to SQL.
func Compile(input string, opts Options) (Compiled, error) {
	predicate, predicateArgs, limit, timeout, err := compilePredicate(input, opts)
	if err != nil {
		return Compiled{}, err
	}
	args := make([]any, 0, 3+len(predicateArgs)+2)
	args = append(args, opts.ProjectID, opts.Start, opts.End)
	args = append(args, predicateArgs...)
	if opts.Dialect == DialectPostgres {
		args = append(args, limit)
		sql := "SELECT * FROM " + opts.Schema.Table +
			" WHERE " + opts.Schema.ProjectColumn + " = ?" +
			" AND " + opts.Schema.TimeColumn + " >= ?" +
			" AND " + opts.Schema.TimeColumn + " <= ?" +
			" AND (" + predicate + ")" +
			" ORDER BY " + opts.Schema.TimeColumn + " DESC" +
			" LIMIT ?"
		return Compiled{SQL: sql, Args: args, Limit: limit, Timeout: timeout}, nil
	}
	args = append(args, limit, timeout.Seconds())
	sql := "SELECT * FROM " + opts.Schema.Table +
		" WHERE " + opts.Schema.ProjectColumn + " = ?" +
		" AND " + opts.Schema.TimeColumn + " >= ?" +
		" AND " + opts.Schema.TimeColumn + " <= ?" +
		" AND (" + predicate + ")" +
		" ORDER BY " + opts.Schema.TimeColumn + " DESC" +
		" LIMIT ? SETTINGS max_execution_time = ?"
	return Compiled{SQL: sql, Args: args, Limit: limit, Timeout: timeout}, nil
}

func normalizeOptions(opts Options) (int, time.Duration, error) {
	if strings.TrimSpace(opts.ProjectID) == "" {
		return 0, 0, optionErrorf("ProjectID must not be empty")
	}
	if opts.Start.IsZero() || opts.End.IsZero() {
		return 0, 0, optionErrorf("Start and End must be non-zero")
	}
	if !opts.Start.Before(opts.End) {
		return 0, 0, optionErrorf("Start must be before End")
	}
	if err := validateSchema(opts.Schema); err != nil {
		return 0, 0, err
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	} else if limit > 1000 {
		limit = 1000
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	} else if timeout < time.Second {
		timeout = time.Second
	} else if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	return limit, timeout, nil
}

func validateSchema(schema Schema) error {
	if err := validateIdentifier(schema.Table); err != nil {
		return optionErrorf("invalid Table")
	}
	if err := validateIdentifier(schema.ProjectColumn); err != nil {
		return optionErrorf("invalid ProjectColumn")
	}
	if err := validateIdentifier(schema.TimeColumn); err != nil {
		return optionErrorf("invalid TimeColumn")
	}
	if len(schema.Columns) == 0 && len(schema.TextColumns) == 0 {
		return optionErrorf("schema has no searchable columns")
	}
	for name, column := range schema.Columns {
		if !validFieldName(name) {
			return optionErrorf("invalid field name in Schema.Columns")
		}
		if err := validateExpression(column.Expr); err != nil {
			return optionErrorf("invalid expression for a Schema.Columns entry")
		}
		switch column.Type {
		case TypeString, TypeNumber, TypeDuration, TypeBool:
		default:
			return optionErrorf("invalid type for a Schema.Columns entry")
		}
	}
	for _, expression := range schema.TextColumns {
		if err := validateExpression(expression); err != nil {
			return optionErrorf("invalid TextColumns entry")
		}
	}
	return nil
}

func validateIdentifier(value string) error {
	if !identifierPattern.MatchString(value) || unsafeFragment(value) {
		return optionErrorf("invalid identifier")
	}
	return nil
}

func validateExpression(value string) error {
	if strings.TrimSpace(value) == "" || unsafeFragment(value) || strings.Contains(value, "?") {
		return optionErrorf("invalid SQL expression")
	}
	return nil
}

func unsafeFragment(value string) bool {
	if value == "" || !utf8.ValidString(value) {
		return true
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return strings.Contains(value, ";") ||
		strings.Contains(value, "--") ||
		strings.Contains(value, "/*") ||
		strings.Contains(value, "*/") ||
		strings.Contains(value, "#")
}

func validFieldName(value string) bool {
	if value == "" || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune(":!=<>()\"\\", r) {
			return false
		}
	}
	return true
}

func validateInput(input string) error {
	if len(input) > 4096 {
		return inputErrorf("input exceeds 4096 bytes")
	}
	if !utf8.ValidString(input) {
		return inputErrorf("input is not valid UTF-8")
	}
	for position, r := range input {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			return inputErrorf("control character at byte %d", position)
		}
	}
	return nil
}

type tokenKind uint8

const (
	tokenEOF tokenKind = iota
	tokenWord
	tokenQuoted
	tokenLParen
	tokenRParen
	tokenOperator
)

type token struct {
	kind tokenKind
	text string
	pos  int
}

func lex(input string) ([]token, error) {
	tokens := make([]token, 0, 16)
	for position := 0; position < len(input); {
		r, size := utf8.DecodeRuneInString(input[position:])
		if unicode.IsSpace(r) {
			position += size
			continue
		}
		switch r {
		case '(':
			tokens = append(tokens, token{kind: tokenLParen, text: "(", pos: position})
			position += size
		case ')':
			tokens = append(tokens, token{kind: tokenRParen, text: ")", pos: position})
			position += size
		case '"':
			tok, next, err := lexQuoted(input, position)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			position = next
		case ':', '=', '<', '>':
			op := string(r)
			next := position + size
			if (r == '<' || r == '>') && next < len(input) && input[next] == '=' {
				op += "="
				next++
			}
			tokens = append(tokens, token{kind: tokenOperator, text: op, pos: position})
			position = next
		case '!':
			if position+size < len(input) && input[position+size] == '=' {
				tokens = append(tokens, token{kind: tokenOperator, text: "!=", pos: position})
				position += size + 1
				continue
			}
			tok, next, err := lexBare(input, position)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			position = next
		default:
			tok, next, err := lexBare(input, position)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			position = next
		}
	}
	tokens = append(tokens, token{kind: tokenEOF, pos: len(input)})
	return tokens, nil
}

func lexQuoted(input string, start int) (token, int, error) {
	var value strings.Builder
	for position := start + 1; position < len(input); {
		r, size := utf8.DecodeRuneInString(input[position:])
		switch r {
		case '"':
			return token{kind: tokenQuoted, text: value.String(), pos: start}, position + size, nil
		case '\\':
			position += size
			if position >= len(input) {
				return token{}, 0, inputErrorf("dangling escape at byte %d", position)
			}
			escaped, escapedSize := utf8.DecodeRuneInString(input[position:])
			value.WriteRune(unescape(escaped))
			position += escapedSize
		default:
			value.WriteRune(r)
			position += size
		}
	}
	return token{}, 0, inputErrorf("unterminated quote at byte %d", start)
}

func lexBare(input string, start int) (token, int, error) {
	var value strings.Builder
	position := start
	for position < len(input) {
		r, size := utf8.DecodeRuneInString(input[position:])
		if unicode.IsSpace(r) || strings.ContainsRune("()\":=<>", r) {
			break
		}
		if r == '!' && position+size < len(input) && input[position+size] == '=' {
			break
		}
		if r == '\\' {
			position += size
			if position >= len(input) {
				return token{}, 0, inputErrorf("dangling escape at byte %d", position)
			}
			escaped, escapedSize := utf8.DecodeRuneInString(input[position:])
			value.WriteRune(unescape(escaped))
			position += escapedSize
			continue
		}
		value.WriteRune(r)
		position += size
	}
	if value.Len() == 0 {
		return token{}, 0, inputErrorf("unexpected character at byte %d", start)
	}
	return token{kind: tokenWord, text: value.String(), pos: start}, position, nil
}

func unescape(r rune) rune {
	switch r {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	default:
		return r
	}
}

type nodeKind uint8

const (
	leafNode nodeKind = iota
	notNode
	andNode
	orNode
)

type node struct {
	kind        nodeKind
	sql         string
	args        []any
	left, right *node
}

type parser struct {
	tokens  []token
	index   int
	schema  Schema
	dialect Dialect
}

func (p *parser) parse() (*node, error) {
	root, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokenEOF {
		if p.peek().kind == tokenRParen {
			return nil, inputErrorf("unbalanced parentheses at byte %d", p.peek().pos)
		}
		return nil, inputErrorf("unexpected trailing token at byte %d", p.peek().pos)
	}
	return root, nil
}

func (p *parser) parseOr() (*node, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.isKeyword(p.peek(), "OR") {
		p.index++
		right, rightErr := p.parseAnd()
		if rightErr != nil {
			return nil, rightErr
		}
		left = &node{kind: orNode, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (*node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		explicit := p.isKeyword(p.peek(), "AND")
		if explicit {
			p.index++
		} else if !p.startsTerm(p.peek()) {
			break
		}
		right, rightErr := p.parseUnary()
		if rightErr != nil {
			return nil, rightErr
		}
		left = &node{kind: andNode, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (*node, error) {
	if p.isKeyword(p.peek(), "NOT") {
		p.index++
		child, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &node{kind: notNode, left: child}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (*node, error) {
	tok := p.peek()
	switch tok.kind {
	case tokenLParen:
		p.index++
		if p.peek().kind == tokenRParen {
			return nil, inputErrorf("empty parentheses at byte %d", p.peek().pos)
		}
		child, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokenRParen {
			return nil, inputErrorf("unclosed parenthesis at byte %d", tok.pos)
		}
		p.index++
		return child, nil
	case tokenQuoted:
		p.index++
		return p.freeText(tok.text, tok.pos)
	case tokenWord:
		if p.peekN(1).kind == tokenOperator {
			return p.parseField()
		}
		if p.isKeyword(tok, "AND") || p.isKeyword(tok, "OR") || p.isKeyword(tok, "NOT") {
			return nil, inputErrorf("expected term at byte %d", tok.pos)
		}
		p.index++
		return p.freeText(tok.text, tok.pos)
	case tokenEOF:
		return nil, inputErrorf("expected term at byte %d", tok.pos)
	case tokenRParen:
		return nil, inputErrorf("unbalanced parentheses at byte %d", tok.pos)
	default:
		return nil, inputErrorf("expected term at byte %d", tok.pos)
	}
}

func (p *parser) parseField() (*node, error) {
	key := p.peek()
	p.index++
	op := p.peek()
	p.index++
	value := p.peek()
	if value.kind != tokenWord && value.kind != tokenQuoted {
		return nil, inputErrorf("expected field value at byte %d", value.pos)
	}
	if value.kind == tokenWord && (p.isKeyword(value, "AND") || p.isKeyword(value, "OR") || p.isKeyword(value, "NOT")) {
		return nil, inputErrorf("expected field value at byte %d", value.pos)
	}
	p.index++
	column, ok := p.schema.Columns[key.text]
	if !ok {
		return nil, inputErrorf("unknown field at byte %d", key.pos)
	}
	parsed, err := parseValue(column.Type, value.text)
	if err != nil {
		return nil, inputErrorf("invalid value for field at byte %d", value.pos)
	}
	sql, arg, err := fieldPredicate(column, op.text, parsed, p.dialect)
	if err != nil {
		return nil, inputErrorf("invalid operator for field at byte %d", op.pos)
	}
	return &node{kind: leafNode, sql: sql, args: []any{arg}}, nil
}

func (p *parser) freeText(value string, position int) (*node, error) {
	if value == "" {
		return nil, inputErrorf("empty text at byte %d", position)
	}
	if len(p.schema.TextColumns) == 0 {
		return nil, optionErrorf("schema has no TextColumns for free text")
	}
	var root *node
	for _, expression := range p.schema.TextColumns {
		leaf := &node{
			kind: leafNode,
			sql:  containsExpression(expression, p.dialect),
			args: []any{value},
		}
		if root == nil {
			root = leaf
		} else {
			root = &node{kind: orNode, left: root, right: leaf}
		}
	}
	return root, nil
}

func containsExpression(expression string, dialect Dialect) string {
	if dialect == DialectPostgres {
		return "strpos(lower(CAST(" + expression + " AS text)), lower(?)) > 0"
	}
	return "positionCaseInsensitiveUTF8(toString(" + expression + "), ?) > 0"
}

func (p *parser) peek() token {
	return p.peekN(0)
}

func (p *parser) peekN(offset int) token {
	index := p.index + offset
	if index >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[index]
}

func (p *parser) isKeyword(tok token, keyword string) bool {
	return tok.kind == tokenWord && strings.EqualFold(tok.text, keyword)
}

func (p *parser) startsTerm(tok token) bool {
	switch tok.kind {
	case tokenLParen, tokenQuoted:
		return true
	case tokenWord:
		return !p.isKeyword(tok, "AND") && !p.isKeyword(tok, "OR")
	default:
		return false
	}
}

func parseValue(columnType ColumnType, value string) (any, error) {
	if value == "" {
		return nil, fmt.Errorf("empty value")
	}
	switch columnType {
	case TypeString:
		return value, nil
	case TypeNumber:
		number, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, fmt.Errorf("invalid number")
		}
		return number, nil
	case TypeDuration:
		return parseDuration(value)
	case TypeBool:
		switch strings.ToLower(value) {
		case "true":
			return 1, nil
		case "false":
			return 0, nil
		default:
			return nil, fmt.Errorf("invalid bool")
		}
	default:
		return nil, fmt.Errorf("invalid column type")
	}
}

func parseDuration(value string) (float64, error) {
	lower := strings.ToLower(value)
	multiplier := 1.0
	number := lower
	for _, suffix := range []struct {
		suffix     string
		multiplier float64
	}{
		{suffix: "ms", multiplier: 1},
		{suffix: "s", multiplier: 1000},
		{suffix: "m", multiplier: 60 * 1000},
		{suffix: "h", multiplier: 60 * 60 * 1000},
	} {
		if strings.HasSuffix(lower, suffix.suffix) {
			number = strings.TrimSuffix(lower, suffix.suffix)
			multiplier = suffix.multiplier
			break
		}
	}
	if number == "" {
		return 0, fmt.Errorf("invalid duration")
	}
	parsed, err := strconv.ParseFloat(number, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, fmt.Errorf("invalid duration")
	}
	milliseconds := parsed * multiplier
	if math.IsNaN(milliseconds) || math.IsInf(milliseconds, 0) {
		return 0, fmt.Errorf("invalid duration")
	}
	return milliseconds, nil
}

func fieldPredicate(column Column, op string, value any, dialect Dialect) (string, any, error) {
	if column.Type == TypeString {
		switch op {
		case ":":
			return containsExpression(column.Expr, dialect), value, nil
		case "=", "!=":
			return column.Expr + " " + op + " ?", value, nil
		default:
			return "", nil, fmt.Errorf("operator not allowed for string")
		}
	}
	switch op {
	case ":", "=", "!=", ">", ">=", "<", "<=":
		if op == ":" {
			op = "="
		}
		return column.Expr + " " + op + " ?", value, nil
	default:
		return "", nil, fmt.Errorf("unknown operator")
	}
}

func renderNode(n *node, args *[]any) string {
	switch n.kind {
	case leafNode:
		*args = append(*args, n.args...)
		return n.sql
	case notNode:
		return "NOT (" + renderNode(n.left, args) + ")"
	case andNode, orNode:
		op := "AND"
		if n.kind == orNode {
			op = "OR"
		}
		left := renderNode(n.left, args)
		if precedence(n.left) < precedence(n) {
			left = "(" + left + ")"
		}
		right := renderNode(n.right, args)
		if precedence(n.right) < precedence(n) {
			right = "(" + right + ")"
		}
		return left + " " + op + " " + right
	default:
		return "1=1"
	}
}

func precedence(n *node) int {
	switch n.kind {
	case orNode:
		return 1
	case andNode:
		return 2
	case notNode:
		return 3
	default:
		return 4
	}
}
