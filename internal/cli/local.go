package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/surface"
)

var boolLocalFlags = map[string]bool{"token-stdin": true, "password-stdin": true, "once": true}

func localFlag(args []string, names ...string) (map[string]string, []string, error) {
	allowed := map[string]bool{}
	for _, n := range names {
		allowed[n] = true
	}
	out := map[string]string{}
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			rest = append(rest, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !allowed[name] {
			return nil, nil, exitErr(2, "unknown flag --%s", name)
		}
		if !hasValue && boolLocalFlags[name] {
			out[name] = "true"
			continue
		}
		if !hasValue {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return nil, nil, exitErr(2, "--%s needs a value", name)
			}
			i++
			value = args[i]
		}
		out[name] = value
	}
	return out, rest, nil
}

func readSecretLine(stdin io.Reader) (string, error) {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			return line, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no token received on stdin")
}

func stdinIsTerminal(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runLogin(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags, rest, err := localFlag(args, "token-stdin", "password-stdin", "email", "profile")
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return exitErr(2, "login takes no positional arguments; use --server URL and identity flags")
	}
	if _, ok := flags["token-stdin"]; ok && flags["token-stdin"] != "" && flags["token-stdin"] != "true" {
		return exitErr(2, "--token-stdin reads the token from stdin and takes no value")
	}
	if _, ok := flags["password-stdin"]; ok && flags["password-stdin"] != "" && flags["password-stdin"] != "true" {
		return exitErr(2, "--password-stdin reads the password from stdin and takes no value")
	}
	cfg, path, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	profileName := strings.TrimSpace(flags["profile"])
	if profileName == "" {
		profileName = strings.TrimSpace(opts.profile)
	}
	if profileName == "" {
		profileName = strings.TrimSpace(getenv("CROWSNEST_PROFILE"))
	}
	if profileName == "" {
		profileName = "default"
	}
	server := strings.TrimSpace(flags["server"])
	if server == "" {
		server = strings.TrimSpace(opts.server)
	}
	if server == "" {
		server = strings.TrimSpace(getenv("CROWSNEST_SERVER"))
	}
	if server == "" {
		if p, ok := cfg.Profiles[profileName]; ok {
			server = p.Server
		}
	}
	if server == "" {
		return exitErr(2, "login needs --server URL (for example --server http://localhost:8080)")
	}
	server = strings.TrimRight(server, "/")
	if !strings.HasPrefix(server, "http://") && !strings.HasPrefix(server, "https://") {
		return exitErr(2, "server %q must start with http:// or https://", server)
	}
	project := strings.TrimSpace(opts.project)
	if project == "" {
		if p, ok := cfg.Profiles[profileName]; ok {
			project = p.Project
		}
	}
	var profile Profile
	_, useToken := flags["token-stdin"]
	_, usePassword := flags["password-stdin"]
	if useToken && usePassword {
		return exitErr(2, "use either --token-stdin or --password-stdin, not both")
	}
	switch {
	case useToken:
		token, err := readSecretLine(stdin)
		if err != nil {
			return exitErr(2, "--token-stdin: %v", err)
		}
		if len(token) < 20 {
			return exitErr(3, "that token looks too short to be a crowsnest API key")
		}
		profile = Profile{Server: server, Token: token, Project: project}
	case usePassword:
		email := strings.TrimSpace(flags["email"])
		if email == "" {
			email = strings.TrimSpace(getenv("CROWSNEST_EMAIL"))
		}
		if email == "" {
			return exitErr(2, "login with --password-stdin needs --email you@example.com")
		}
		password, err := readSecretLine(stdin)
		if err != nil {
			return exitErr(2, "--password-stdin: %v", err)
		}
		profile, err = LoginPassword(ctx, server, email, password)
		if err != nil {
			return err
		}
		profile.Project = project
	case stdinIsTerminal(stdin):
		reader := bufio.NewReader(stdin)
		email := strings.TrimSpace(flags["email"])
		if email == "" {
			fmt.Fprint(stderr, "Email: ")
			line, _ := reader.ReadString('\n')
			email = strings.TrimSpace(line)
		}
		fmt.Fprint(stderr, "Password (input is visible; prefer --password-stdin or --token-stdin): ")
		line, _ := reader.ReadString('\n')
		password := strings.TrimSpace(line)
		if email == "" || password == "" {
			return exitErr(2, "email and password are required")
		}
		profile, err = LoginPassword(ctx, server, email, password)
		if err != nil {
			return err
		}
		profile.Project = project
	default:
		return exitErr(2, "no credentials on non-interactive stdin; pass --token-stdin (API key), or --email plus --password-stdin")
	}

	client := newClient(profile)
	resp, raw, err := client.APICall(ctx, "GET", "/me", nil, nil, nil)
	if err != nil {
		return err
	}
	me, err := parseMePayload(raw)
	if err != nil {
		return exitErr(1, "login failed: server returned an invalid identity response")
	}
	for key, value := range map[string]any{"profile": profileName, "server": server, "project": me["projectId"], "user": me["user"]} {
		if value != nil {
			me[key] = value
		}
	}
	cfg.Profiles[profileName] = profile
	cfg.Current = profileName
	if err := saveConfig(path, cfg); err != nil {
		return exitErr(1, "save config: %v", err)
	}
	if opts.jsonMode {
		return writeJSON(stdout, map[string]any{"ok": true, "profile": profileName, "server": server, "user": me["user"], "projectId": me["projectId"], "_status": resp.StatusCode})
	}
	fmt.Fprintf(stdout, "Signed in to %s as profile %q.\n", server, profileName)
	if user, ok := me["user"].(map[string]any); ok {
		fmt.Fprintf(stdout, "User: %v (%v)\n", user["email"], user["role"])
	}
	return nil
}

func parseMePayload(raw []byte) (map[string]any, error) {
	var me map[string]any
	if err := json.Unmarshal(raw, &me); err != nil || me == nil {
		return nil, errors.New("identity payload is not a JSON object")
	}
	user, ok := me["user"].(map[string]any)
	if !ok || user == nil || len(user) == 0 {
		return nil, errors.New("identity payload has no usable user object")
	}
	return me, nil
}

func runLogout(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	cfg, path, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	name := strings.TrimSpace(opts.profile)
	if name == "" {
		name = cfg.Current
	}
	if name == "" {
		name = "default"
	}
	profile, ok := cfg.Profiles[name]
	if !ok {
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"ok": true, "profile": name, "note": "no stored profile"})
		}
		fmt.Fprintf(stdout, "No stored credentials for profile %q.\n", name)
		return nil
	}
	if profile.Session != "" && profile.Token == "" {
		if _, _, err := newClient(profile).APICall(ctx, "POST", "/auth/logout", nil, nil, nil); err != nil {
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != 401 {
				return err
			}
		}
	}
	profile.Session, profile.CSRF, profile.Token = "", "", ""
	cfg.Profiles[name] = profile
	if err := saveConfig(path, cfg); err != nil {
		return exitErr(1, "save config: %v", err)
	}
	if opts.jsonMode {
		return writeJSON(stdout, map[string]any{"ok": true, "profile": name})
	}
	fmt.Fprintf(stdout, "Cleared stored credentials for profile %q. Revoke API keys in Settings > Connect if needed.\n", name)
	return nil
}

func runWhoami(ctx context.Context, args []string, opts globals, getenv func(string) string, stdout io.Writer) error {
	if len(args) > 0 {
		return exitErr(2, "whoami takes no arguments")
	}
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	_, profile, err := resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
	if err != nil {
		return exitErr(3, "%v", err)
	}
	_, raw, err := newClient(profile).APICall(ctx, "GET", "/me", nil, nil, nil)
	if err != nil {
		return err
	}
	if opts.jsonMode {
		_, err = stdout.Write(raw)
		if err == nil && len(raw) > 0 && raw[len(raw)-1] != '\n' {
			_, err = fmt.Fprintln(stdout)
		}
		return err
	}
	var me map[string]any
	if json.Unmarshal(raw, &me) == nil {
		return writePrettyJSON(stdout, me)
	}
	_, err = stdout.Write(raw)
	return err
}

func runProfile(args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return exitErr(2, "usage: crowsnest profile list|use NAME|show [NAME]|remove NAME")
	}
	cfg, path, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	switch args[0] {
	case "list":
		names := make([]string, 0, len(cfg.Profiles))
		for name := range cfg.Profiles {
			names = append(names, name)
		}
		sort.Strings(names)
		rows := make([]map[string]any, 0, len(names))
		for _, name := range names {
			p := cfg.Profiles[name]
			mode := "none"
			if p.Token != "" {
				mode = "token " + RedactToken(p.Token)
			} else if p.Session != "" {
				mode = "session"
			}
			rows = append(rows, map[string]any{"name": name, "current": name == cfg.Current, "server": p.Server, "auth": mode, "project": p.Project})
		}
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"profiles": rows, "currentProfile": cfg.Current})
		}
		return writePrettyJSON(stdout, map[string]any{"profiles": rows, "currentProfile": cfg.Current})
	case "use":
		if len(args) != 2 {
			return exitErr(2, "usage: crowsnest profile use NAME")
		}
		if _, ok := cfg.Profiles[args[1]]; !ok {
			return exitErr(4, "profile %q does not exist; run `crowsnest profile list`", args[1])
		}
		cfg.Current = args[1]
		if err := saveConfig(path, cfg); err != nil {
			return exitErr(1, "save config: %v", err)
		}
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"ok": true, "currentProfile": cfg.Current})
		}
		fmt.Fprintf(stdout, "Current profile: %s\n", cfg.Current)
		return nil
	case "show":
		name := cfg.Current
		if len(args) > 1 {
			name = args[1]
		}
		p, ok := cfg.Profiles[name]
		if !ok {
			return exitErr(4, "profile %q does not exist", name)
		}
		shown := map[string]any{"name": name, "current": name == cfg.Current, "server": p.Server, "project": p.Project, "hasToken": p.Token != "", "tokenPrefix": RedactToken(p.Token), "hasSession": p.Session != ""}
		if opts.jsonMode {
			return writeJSON(stdout, shown)
		}
		return writePrettyJSON(stdout, shown)
	case "remove":
		if len(args) != 2 {
			return exitErr(2, "usage: crowsnest profile remove NAME")
		}
		if _, ok := cfg.Profiles[args[1]]; !ok {
			return exitErr(4, "profile %q does not exist", args[1])
		}
		delete(cfg.Profiles, args[1])
		if cfg.Current == args[1] {
			cfg.Current = ""
			for name := range cfg.Profiles {
				if cfg.Current == "" || name < cfg.Current {
					cfg.Current = name
				}
			}
		}
		if err := saveConfig(path, cfg); err != nil {
			return exitErr(1, "save config: %v", err)
		}
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"ok": true, "removed": args[1], "currentProfile": cfg.Current})
		}
		fmt.Fprintf(stdout, "Removed profile %q.\n", args[1])
		return nil
	default:
		return exitErr(2, "unknown profile command %q; use list, use, show or remove", args[0])
	}
}

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func runDoctor(ctx context.Context, args []string, opts globals, getenv func(string) string, stdout io.Writer) error {
	if len(args) > 0 {
		return exitErr(2, "doctor takes no arguments")
	}
	checks := []doctorCheck{}
	add := func(name, status, detail string) {
		checks = append(checks, doctorCheck{Name: name, Status: status, Detail: detail})
	}
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		add("config", "fail", err.Error())
	}
	name, profile, resolveErr := resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
	if resolveErr != nil {
		add("profile", "fail", resolveErr.Error())
		return finishDoctor(stdout, opts, name, checks, 1)
	}
	authMode := "none"
	if profile.Token != "" {
		authMode = "api token " + RedactToken(profile.Token)
	} else if profile.Session != "" {
		authMode = "session"
	}
	add("profile", "pass", fmt.Sprintf("%s -> %s (%s)", name, profile.Server, authMode))
	client := newClient(profile)
	_, raw, err := client.RootCall(ctx, "GET", "/healthz")
	if err != nil {
		add("healthz", "fail", err.Error())
		return finishDoctor(stdout, opts, name, checks, 1)
	}
	add("healthz", "pass", strings.TrimSpace(string(raw)))
	_, raw, err = client.RootCall(ctx, "GET", "/readyz")
	if err != nil {
		add("readyz", "fail", err.Error())
		return finishDoctor(stdout, opts, name, checks, 1)
	}
	add("readyz", "pass", strings.TrimSpace(string(raw)))
	resp, raw, err := client.APICall(ctx, "GET", "/me", nil, nil, nil)
	if err != nil {
		add("auth", "fail", err.Error())
		code := 1
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Status == 401 || apiErr.Status == 403) {
			code = 3
		}
		return finishDoctor(stdout, opts, name, checks, code)
	}
	var me map[string]any
	_ = json.Unmarshal(raw, &me)
	email := ""
	if user, ok := me["user"].(map[string]any); ok {
		email = fmt.Sprint(user["email"])
	}
	add("auth", "pass", fmt.Sprintf("signed in as %s via HTTP %d", email, resp.StatusCode))
	project := fmt.Sprint(me["projectId"])
	if project == "" || project == "<nil>" {
		project = "(none)"
	}
	add("project", "pass", fmt.Sprintf("%s (%v)", project, me["projectName"]))
	_, raw, err = client.APICall(ctx, "GET", "/project-modules", nil, nil, nil)
	if err != nil {
		add("modules", "warn", err.Error())
	} else {
		var mods struct {
			Modules []struct {
				Module  string `json:"module"`
				Enabled bool   `json:"enabled"`
			} `json:"modules"`
		}
		_ = json.Unmarshal(raw, &mods)
		enabled := []string{}
		for _, m := range mods.Modules {
			if m.Enabled {
				enabled = append(enabled, m.Module)
			}
		}
		add("modules", "pass", strings.Join(enabled, ", "))
	}
	return finishDoctor(stdout, opts, name, checks, 0)
}

func finishDoctor(stdout io.Writer, opts globals, profile string, checks []doctorCheck, code int) error {
	ok := code == 0
	if opts.jsonMode {
		if err := writeJSON(stdout, map[string]any{"ok": ok, "profile": profile, "checks": checks}); err != nil {
			return err
		}
	} else {
		for _, c := range checks {
			fmt.Fprintf(stdout, "%-4s %-8s %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
		}
	}
	if !ok {
		return &ExitError{Code: code, Err: errors.New("doctor found a problem; see the checks above")}
	}
	return nil
}

func runCompletion(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return exitErr(2, "usage: crowsnest completion bash|zsh|fish")
	}
	nouns := map[string][]string{}
	for _, op := range surface.Operations() {
		if op.CLICommand == "" {
			continue
		}
		parts := strings.SplitN(op.CLICommand, " ", 2)
		nouns[parts[0]] = append(nouns[parts[0]], parts[1])
	}
	nounNames := make([]string, 0, len(nouns))
	for n := range nouns {
		nounNames = append(nounNames, n)
	}
	sort.Strings(nounNames)
	local := []string{"help", "login", "logout", "whoami", "profile", "doctor", "completion", "watch", "mcp", "serve", "ingest", "worker", "migrate", "apply", "import", "mark", "cf", "blobs", "agent", "probe", "config", "version"}
	all := append(append([]string{}, local...), nounNames...)
	switch args[0] {
	case "bash":
		fmt.Fprintln(stdout, "# bash completion for crowsnest")
		fmt.Fprintln(stdout, "_crowsnest_completions() {")
		fmt.Fprintln(stdout, "  local cur prev noun")
		fmt.Fprintln(stdout, "  cur=\"${COMP_WORDS[COMP_CWORD]}\"")
		fmt.Fprintln(stdout, "  prev=\"${COMP_WORDS[COMP_CWORD-1]}\"")
		fmt.Fprintf(stdout, "  if [ \"$COMP_CWORD\" -eq 1 ]; then COMPREPLY=( $(compgen -W %q -- \"$cur\") ); return; fi\n", strings.Join(all, " "))
		fmt.Fprintln(stdout, "  noun=\"${COMP_WORDS[1]}\"")
		fmt.Fprintln(stdout, "  case \"$noun\" in")
		for _, n := range nounNames {
			verbs := nouns[n]
			sort.Strings(verbs)
			fmt.Fprintf(stdout, "    %s) COMPREPLY=( $(compgen -W %q -- \"$prev\") );;\n", n, strings.Join(verbs, " "))
		}
		fmt.Fprintln(stdout, "  esac")
		fmt.Fprintln(stdout, "}")
		fmt.Fprintln(stdout, "complete -F _crowsnest_completions crowsnest")
	case "zsh":
		fmt.Fprintln(stdout, "#compdef crowsnest")
		fmt.Fprintln(stdout, "_crowsnest() {")
		fmt.Fprintln(stdout, "  local -a commands")
		fmt.Fprintln(stdout, "  commands=(")
		for _, n := range nounNames {
			fmt.Fprintf(stdout, "    %q\n", n)
		}
		fmt.Fprintln(stdout, "    help login logout whoami profile doctor completion watch mcp serve ingest worker migrate apply import mark cf blobs agent probe config version")
		fmt.Fprintln(stdout, "  )")
		fmt.Fprintln(stdout, "  _describe 'command' commands")
		fmt.Fprintln(stdout, "}")
		fmt.Fprintln(stdout, "compdef _crowsnest crowsnest")
	case "fish":
		fmt.Fprintln(stdout, "# fish completion for crowsnest")
		fmt.Fprintln(stdout, "complete -c crowsnest -f")
		for _, n := range all {
			fmt.Fprintf(stdout, "complete -c crowsnest -n '__fish_use_subcommand' -a %q\n", n)
		}
		for _, n := range nounNames {
			verbs := nouns[n]
			sort.Strings(verbs)
			fmt.Fprintf(stdout, "complete -c crowsnest -n '__fish_seen_subcommand_from %s' -a %q\n", n, strings.Join(verbs, " "))
		}
	default:
		return exitErr(2, "unknown shell %q; use bash, zsh or fish", args[0])
	}
	return nil
}

func runWatch(ctx context.Context, args []string, opts globals, getenv func(string) string, stdout io.Writer) error {
	flags, rest, err := localFlag(args, "interval", "once", "iterations")
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return exitErr(2, "watch takes no positional arguments")
	}
	interval := 5 * time.Second
	if raw := flags["interval"]; raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return exitErr(2, "--interval expects a positive duration such as 5s")
		}
		interval = d
	}
	iterations := 0
	if _, ok := flags["once"]; ok {
		iterations = 1
	}
	if raw := flags["iterations"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return exitErr(2, "--iterations expects a positive integer")
		}
		iterations = n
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
	last := ""
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for i := 0; ; i++ {
		if i > 0 && iterations > 0 && i >= iterations {
			return nil
		}
		_, raw, err := client.APICall(ctx, "GET", "/bootstrap", nil, nil, nil)
		if err != nil {
			return err
		}
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		sig := watchSignature(payload)
		if sig != last {
			event := map[string]any{"event": "snapshot", "at": time.Now().UTC().Format(time.RFC3339), "summary": watchSummary(payload), "signature": sig}
			if i > 0 {
				event["event"] = "change"
			}
			if opts.jsonMode {
				if err := writeJSON(stdout, event); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(stdout, "%s %s %s\n", event["at"], event["event"], event["summary"])
			}
			last = sig
		}
		if i+1 >= iterations && iterations > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
	}
}

func watchSummary(payload map[string]any) string {
	monitors, _ := payload["monitors"].([]any)
	incidents, _ := payload["incidents"].([]any)
	counts := map[string]int{}
	for _, item := range monitors {
		if m, ok := item.(map[string]any); ok {
			counts[fmt.Sprint(m["status"])]++
		}
	}
	open := 0
	for _, item := range incidents {
		if inc, ok := item.(map[string]any); ok && inc["state"] == "open" {
			open++
		}
	}
	return fmt.Sprintf("monitors up=%d down=%d degraded=%d paused=%d, open incidents=%d", counts["up"], counts["down"], counts["degraded"], counts["paused"], open)
}

func watchSignature(payload map[string]any) string {
	monitors, _ := payload["monitors"].([]any)
	incidents, _ := payload["incidents"].([]any)
	parts := []string{}
	for _, item := range monitors {
		if m, ok := item.(map[string]any); ok {
			parts = append(parts, fmt.Sprintf("m:%v:%v", m["id"], m["status"]))
		}
	}
	for _, item := range incidents {
		if inc, ok := item.(map[string]any); ok {
			parts = append(parts, fmt.Sprintf("i:%v:%v", inc["id"], inc["state"]))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}
