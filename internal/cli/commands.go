package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/surface"
)

type globals struct {
	jsonMode bool
	profile  string
	server   string
	project  string
	yes      bool
	dryRun   bool
	help     bool
}

// Run executes one CLI invocation. It returns nil or an error whose value maps
// to a process exit code through ExitCode.
func Run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if err := rejectTokenArgs(args); err != nil {
		return err
	}
	opts, rest, err := parseGlobals(args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		if opts.help {
			printHelp(stdout, "")
			return nil
		}
		return exitErr(2, "no command given\n%s", usageSummary())
	}
	if rest[0] == "flags" && len(rest) > 1 && rest[1] == "import" {
		return runFlagsImport(ctx, rest[2:], opts, getenv, stdin, stdout)
	}
	switch rest[0] {
	case "help":
		return runHelp(stdout, rest[1:])
	case "--help":
		return runHelp(stdout, rest[1:])
	case "login":
		return runLogin(ctx, rest[1:], opts, getenv, stdin, stdout, stderr)
	case "logout":
		return runLogout(ctx, rest[1:], opts, getenv, stdin, stdout)
	case "whoami":
		return runWhoami(ctx, rest[1:], opts, getenv, stdout)
	case "profile":
		return runProfile(rest[1:], opts, getenv, stdin, stdout)
	case "doctor":
		return runDoctor(ctx, rest[1:], opts, getenv, stdout)
	case "completion":
		return runCompletion(rest[1:], stdout)
	case "watch":
		return runWatch(ctx, rest[1:], opts, getenv, stdout)
	case "mcp":
		return runMCP(ctx, rest[1:], opts, getenv, stdin, stdout, stderr)
	case "settings":
		return runSettings(ctx, rest[1:], opts, getenv, stdin, stdout)
	}

	ops := surface.Operations()
	byCommand := map[string]surface.Operation{}
	nouns := map[string][]surface.Operation{}
	for _, op := range ops {
		if op.CLICommand == "" {
			continue
		}
		byCommand[op.CLICommand] = op
		parts := strings.SplitN(op.CLICommand, " ", 2)
		nouns[parts[0]] = append(nouns[parts[0]], op)
	}
	if opts.help {
		return runHelp(stdout, rest)
	}
	if len(rest) >= 2 {
		if op, ok := byCommand[rest[0]+" "+rest[1]]; ok {
			return runOperation(ctx, op, rest[2:], opts, getenv, stdin, stdout)
		}
	}
	if verbs, ok := nouns[rest[0]]; ok {
		printNounHelp(stdout, rest[0], verbs)
		if len(rest) == 1 {
			return exitErr(2, "choose a verb for %s", rest[0])
		}
		return exitErr(2, "unknown %s verb %q; run `crowsnest help %s`", rest[0], rest[1], rest[0])
	}
	return exitErr(2, "unknown command %q; run `crowsnest help` for the command list", strings.Join(rest, " "))
}

// RejectTokenArgs rejects --token and --token=value before any command
// dispatch or flag error can echo a synthetic or real token value.
func RejectTokenArgs(args []string) error {
	return rejectTokenArgs(args)
}

func rejectTokenArgs(args []string) error {
	for _, arg := range args {
		if arg == "--token" || strings.HasPrefix(arg, "--token=") {
			return exitErr(2, "tokens are never accepted as an argument; set CROWSNEST_TOKEN, pipe it to `crowsnest login --token-stdin`, or save it in a profile")
		}
	}
	return nil
}

func parseGlobals(args []string) (globals, []string, error) {
	var opts globals
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			rest = append(rest, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--json":
			if hasValue {
				b, err := strconv.ParseBool(value)
				if err != nil {
					return opts, nil, exitErr(2, "--json expects true or false")
				}
				opts.jsonMode = b
			} else {
				opts.jsonMode = true
			}
		case "--yes", "-y":
			if hasValue {
				b, err := strconv.ParseBool(value)
				if err != nil {
					return opts, nil, exitErr(2, "--yes expects true or false")
				}
				opts.yes = b
			} else {
				opts.yes = true
			}
		case "--dry-run":
			if hasValue {
				b, err := strconv.ParseBool(value)
				if err != nil {
					return opts, nil, exitErr(2, "--dry-run expects true or false")
				}
				opts.dryRun = b
			} else {
				opts.dryRun = true
			}
		case "--help", "-h":
			opts.help = true
		case "--profile", "--server", "--project":
			if !hasValue {
				if i+1 >= len(args) {
					return opts, nil, exitErr(2, "%s needs a value", name)
				}
				i++
				value = args[i]
			}
			switch name {
			case "--profile":
				opts.profile = value
			case "--server":
				opts.server = value
			case "--project":
				opts.project = value
			}
		default:
			rest = append(rest, arg)
		}
	}
	return opts, rest, nil
}

// IsClientCommand reports whether main should dispatch this invocation to the
// API client/local CLI layer instead of the server commands.
func IsClientCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "login", "logout", "whoami", "profile", "doctor", "completion", "watch", "mcp", "help", "--help", "-h", "--json":
		return true
	}
	if strings.HasPrefix(args[0], "--") || strings.HasPrefix(args[0], "-") {
		return true
	}
	for _, op := range surface.Operations() {
		if op.CLICommand == "" {
			continue
		}
		parts := strings.SplitN(op.CLICommand, " ", 2)
		if parts[0] == args[0] {
			return true
		}
	}
	return false
}

func usageSummary() string {
	return "usage: crowsnest <noun> <verb> [args] [--json] [--profile NAME] [--project ID] [--yes] [--dry-run]\n       crowsnest login|logout|whoami|profile|doctor|completion|watch|mcp|help"
}

func printHelp(w io.Writer, _ string) {
	fmt.Fprintln(w, "crowsnest - self-hosted monitoring CLI")
	fmt.Fprintln(w)
	fmt.Fprintln(w, usageSummary())
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Local commands:")
	fmt.Fprintln(w, "  serve, ingest, worker, migrate, apply, import, mark, cf, blobs, agent, probe, config check, version")
	fmt.Fprintln(w, "  login, logout, whoami, profile, doctor, completion, watch, mcp stdio, mcp install")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Global flags:")
	fmt.Fprintln(w, "  --json             machine-readable response")
	fmt.Fprintln(w, "  --profile NAME     use a saved server profile")
	fmt.Fprintln(w, "  --server URL       override the profile server")
	fmt.Fprintln(w, "  --project ID       pin the active project (X-Crowsnest-Project)")
	fmt.Fprintln(w, "  --yes              confirm a destructive command")
	fmt.Fprintln(w, "  --dry-run          print a request preview without sending it")
	fmt.Fprintln(w, "  --help             show command help")
	fmt.Fprintln(w, "  --version, -V      print the binary version (version --json for scripts)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run `crowsnest help <noun>` or `crowsnest help <noun> <verb>` for API commands.")
	fmt.Fprintln(w, "Tokens come from CROWSNEST_TOKEN, stdin (`crowsnest login --token-stdin`), or the config file; never from an argument.")
}

func runHelp(w io.Writer, args []string) error {
	ops := surface.Operations()
	if len(args) == 0 {
		printHelp(w, "")
		return nil
	}
	byCommand := map[string]surface.Operation{}
	nouns := map[string][]surface.Operation{}
	for _, op := range ops {
		if op.CLICommand == "" {
			continue
		}
		byCommand[op.CLICommand] = op
		parts := strings.SplitN(op.CLICommand, " ", 2)
		nouns[parts[0]] = append(nouns[parts[0]], op)
	}
	if len(args) >= 2 {
		if op, ok := byCommand[args[0]+" "+args[1]]; ok {
			printOperationHelp(w, op)
			return nil
		}
	}
	if verbs, ok := nouns[args[0]]; ok {
		printNounHelp(w, args[0], verbs)
		return nil
	}
	if len(args) >= 2 {
		// Allow `crowsnest <noun> <verb> --help` to reach here after globals stripped.
		if op, ok := byCommand[args[0]+" "+args[1]]; ok {
			printOperationHelp(w, op)
			return nil
		}
	}
	return exitErr(2, "unknown help topic %q", strings.Join(args, " "))
}

func printNounHelp(w io.Writer, noun string, verbs []surface.Operation) {
	sort.Slice(verbs, func(i, j int) bool { return verbs[i].CLICommand < verbs[j].CLICommand })
	fmt.Fprintf(w, "usage: crowsnest %s <verb> [args] [flags]\n\n", noun)
	for _, op := range verbs {
		verb := strings.TrimPrefix(op.CLICommand, noun+" ")
		fmt.Fprintf(w, "  %-24s %s\n", verb, op.Summary)
	}
}

func printOperationHelp(w io.Writer, op surface.Operation) {
	fmt.Fprintf(w, "usage: crowsnest %s", op.CLICommand)
	for _, p := range op.PathParams {
		fmt.Fprintf(w, " <%s>", p.Name)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "\n%s\n\n", op.Summary)
	fmt.Fprintf(w, "HTTP: %s /api/v1%s\n", op.Method, op.Path)
	if len(op.PathParams) > 0 {
		fmt.Fprintln(w, "\nPositional arguments:")
		for _, p := range op.PathParams {
			fmt.Fprintf(w, "  <%s>  %s path parameter\n", p.Name, p.Type)
		}
	}
	flagRows := make([]string, 0, len(op.QueryParams))
	for _, p := range op.QueryParams {
		kind := p.Type
		if kind == "boolean" {
			kind = "[=true|false]"
		} else {
			kind = "<" + kind + ">"
		}
		req := "optional"
		if p.Required {
			req = "required"
		}
		flagRows = append(flagRows, fmt.Sprintf("  --%s %s  %s query parameter", p.Name, kind, req))
	}
	for _, p := range op.HeaderParams {
		flagRows = append(flagRows, fmt.Sprintf("  --%s <value>  %s header", strings.ToLower(p.Name), p.Name))
	}
	if len(flagRows) > 0 {
		fmt.Fprintln(w, "\nFlags:")
		for _, row := range flagRows {
			fmt.Fprintln(w, row)
		}
	}
	if op.HasBody {
		fmt.Fprintln(w, "\nBody: pass --data JSON, --file FILE (use - for stdin), or repeatable --field key=value.")
	}
	if op.Streaming {
		fmt.Fprintln(w, "\nStreaming: prints server events until interrupted; use --max-events N to stop after N.")
	}
	if op.DryRun {
		fmt.Fprintln(w, "\nMutating command: supports --dry-run for a request preview.")
	}
	if op.Destructive {
		fmt.Fprintln(w, "Destructive command: requires --yes (or preview with --dry-run).")
	}
	if op.Excluded != "" {
		fmt.Fprintf(w, "\nNote: this API operation is deliberately excluded from the CLI: %s\n", op.Excluded)
	}
}

type commandInput struct {
	pathValues []string
	query      url.Values
	header     map[string]string
	data       []byte
	hasData    bool
	file       string
	fields     map[string]any
	maxEvents  int
}

func runOperation(ctx context.Context, op surface.Operation, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	if opts.help {
		printOperationHelp(stdout, op)
		return nil
	}
	in, err := parseCommandInput(op, args)
	if err != nil {
		return err
	}
	if len(in.pathValues) != len(op.PathParams) {
		names := make([]string, len(op.PathParams))
		for i, p := range op.PathParams {
			names[i] = "<" + p.Name + ">"
		}
		return exitErr(2, "usage: crowsnest %s %s - got %d path arguments, want %d", op.CLICommand, strings.Join(names, " "), len(in.pathValues), len(op.PathParams))
	}
	body, contentType, err := buildBody(op, in, stdin)
	if err != nil {
		return err
	}
	_ = contentType // set via header below for form bodies
	specPath := op.Path
	for i, p := range op.PathParams {
		specPath = strings.Replace(specPath, "{"+p.Name+"}", url.PathEscape(in.pathValues[i]), 1)
	}
	if len(in.header) > 0 {
		// header map is reused for request headers below.
	}
	if op.Destructive && !opts.yes && !opts.dryRun {
		return exitErr(2, "%s is destructive; pass --yes to run it or --dry-run to preview the request", op.CLICommand)
	}
	if opts.dryRun {
		if !op.DryRun {
			return exitErr(2, "--dry-run is only meaningful on mutating commands")
		}
		preview := map[string]any{
			"dryRun": true, "method": op.Method, "path": "/api/v1" + specPath,
			"query": in.query, "body": nil,
		}
		if len(in.query) == 0 {
			preview["query"] = nil
		}
		if len(body) > 0 {
			var parsed any
			if json.Unmarshal(body, &parsed) == nil {
				preview["body"] = parsed
			} else {
				preview["body"] = string(body)
			}
		}
		if opts.jsonMode {
			return writeJSON(stdout, preview)
		}
		return writePrettyJSON(stdout, preview)
	}
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	_, profile, err := resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
	if err != nil {
		return exitErr(3, "%v", err)
	}
	client := newClient(profile)
	headers := map[string]string{}
	for k, v := range in.header {
		headers[k] = v
	}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	if op.Streaming {
		streamClient := newStreamClient(profile)
		resp, err := streamClient.Stream(ctx, op.Method, specPath, in.query)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if err := streamSSE(stdout, resp.Body, opts.jsonMode, in.maxEvents); err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				return &ExitError{Code: 130, Err: errors.New("interrupted")}
			}
			return exitErr(ExitCode(err), "%v", err)
		}
		return nil
	}
	resp, raw, err := client.APICall(ctx, op.Method, specPath, in.query, body, headers)
	if err != nil {
		return err
	}
	return writeResponse(stdout, raw, resp.Header.Get("Content-Type"), opts.jsonMode, resp.StatusCode)
}

func parseCommandInput(op surface.Operation, args []string) (commandInput, error) {
	in := commandInput{query: url.Values{}, header: map[string]string{}, fields: map[string]any{}}
	queryFlags := map[string]surface.Param{}
	for _, p := range op.QueryParams {
		queryFlags[p.Name] = p
	}
	headerFlags := map[string]surface.Param{}
	for _, p := range op.HeaderParams {
		headerFlags[strings.ToLower(p.Name)] = p
	}
	var dataArg, fileArg string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			in.pathValues = append(in.pathValues, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		takeValue := func() (string, error) {
			if hasValue {
				return value, nil
			}
			if i+1 >= len(args) {
				return "", exitErr(2, "--%s needs a value", name)
			}
			i++
			return args[i], nil
		}
		switch name {
		case "data":
			v, err := takeValue()
			if err != nil {
				return in, err
			}
			dataArg = v
		case "file":
			v, err := takeValue()
			if err != nil {
				return in, err
			}
			fileArg = v
		case "field":
			v, err := takeValue()
			if err != nil {
				return in, err
			}
			key, raw, ok := strings.Cut(v, "=")
			if !ok || strings.TrimSpace(key) == "" {
				return in, exitErr(2, "--field expects key=value, got %q", v)
			}
			in.fields[key] = coerceFieldValue(raw)
		case "max-events":
			if !op.Streaming {
				return in, exitErr(2, "%s does not stream; --max-events is only for streaming commands", op.CLICommand)
			}
			v, err := takeValue()
			if err != nil {
				return in, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return in, exitErr(2, "--max-events expects a non-negative integer")
			}
			in.maxEvents = n
		default:
			if p, ok := queryFlags[name]; ok {
				if p.Type == "boolean" {
					if hasValue {
						if _, err := strconv.ParseBool(value); err != nil {
							return in, exitErr(2, "--%s expects true or false", name)
						}
						in.query.Set(name, value)
					} else {
						in.query.Set(name, "true")
					}
				} else {
					v, err := takeValue()
					if err != nil {
						return in, err
					}
					in.query.Set(name, v)
				}
				continue
			}
			if p, ok := headerFlags[strings.ToLower(name)]; ok {
				v, err := takeValue()
				if err != nil {
					return in, err
				}
				in.header[p.Name] = v
				continue
			}
			allowed := append([]string{}, sortedQueryNames(op)...)
			return in, exitErr(2, "unknown flag --%s for %s; valid query flags: %s", name, op.CLICommand, strings.Join(allowed, ", "))
		}
	}
	for _, p := range op.QueryParams {
		if p.Required && !in.query.Has(p.Name) {
			return in, exitErr(2, "%s requires --%s", op.CLICommand, p.Name)
		}
	}
	if !op.HasBody && (in.fields != nil && len(in.fields) > 0 || dataArg != "" || fileArg != "") {
		return in, exitErr(2, "%s does not take a request body", op.CLICommand)
	}
	if dataArg != "" && in.fields[""] != nil {
		// never reached; keeps fields map simple
	}
	if dataArg != "" {
		in.data = []byte(dataArg)
		in.hasData = true
	}
	in.file = fileArg
	return in, nil
}

func sortedQueryNames(op surface.Operation) []string {
	out := make([]string, 0, len(op.QueryParams))
	for _, p := range op.QueryParams {
		out = append(out, p.Name)
	}
	sort.Strings(out)
	if op.Streaming {
		out = append(out, "max-events")
	}
	return out
}

func coerceFieldValue(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	var v any
	if json.Unmarshal([]byte(trimmed), &v) == nil {
		return v
	}
	return raw
}

func buildBody(op surface.Operation, in commandInput, stdin io.Reader) ([]byte, string, error) {
	if !op.HasBody {
		return nil, "", nil
	}
	var raw []byte
	if in.hasData {
		raw = []byte(strings.TrimSpace(string(in.data)))
		if !json.Valid(raw) {
			return nil, "", exitErr(2, "--data must be a valid JSON body")
		}
	}
	if in.file != "" {
		if in.hasData {
			return nil, "", exitErr(2, "--data and --file cannot be combined")
		}
		var bytes []byte
		var err error
		if in.file == "-" {
			bytes, err = io.ReadAll(stdin)
		} else {
			bytes, err = os.ReadFile(in.file)
		}
		if err != nil {
			return nil, "", exitErr(2, "read body file %q: %v", in.file, err)
		}
		raw = []byte(strings.TrimSpace(string(bytes)))
		if !json.Valid(raw) {
			return nil, "", exitErr(2, "file %q is not valid JSON", in.file)
		}
		in.hasData = true
	}
	if len(in.fields) > 0 {
		if in.hasData {
			return nil, "", exitErr(2, "--field cannot be combined with --data or --file")
		}
		merged := map[string]any{}
		for k, v := range in.fields {
			merged[k] = v
		}
		var err error
		raw, err = json.Marshal(merged)
		if err != nil {
			return nil, "", exitErr(2, "encode fields: %v", err)
		}
		in.hasData = true
	}
	if !in.hasData {
		if op.BodyRequired {
			return nil, "", exitErr(2, "%s requires a body: pass --data JSON, --file FILE, or --field key=value", op.CLICommand)
		}
		return nil, "", nil
	}
	if op.BodyType == "application/x-www-form-urlencoded" {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, "", exitErr(2, "form body must be a JSON object of field names to values")
		}
		values := url.Values{}
		for k, v := range obj {
			values.Set(k, fmt.Sprint(v))
		}
		return []byte(values.Encode()), "application/x-www-form-urlencoded", nil
	}
	return raw, "application/json", nil
}

// ErrNoBody marks a malformed request before any network call.
var ErrNoBody = errors.New("missing body")
