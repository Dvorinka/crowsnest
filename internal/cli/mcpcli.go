package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func runMCP(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: crowsnest mcp stdio [--server URL]\n       crowsnest mcp install <claude|codex|cursor|opencode|vscode> [--dry-run] [--token-stdin]")
		return exitErr(2, "mcp needs a subcommand: stdio or install")
	}
	switch args[0] {
	case "stdio":
		return runMCPStdio(ctx, args[1:], opts, getenv, stdin, stdout, stderr)
	case "install":
		return runMCPInstall(ctx, args[1:], opts, getenv, stdin, stdout)
	default:
		return exitErr(2, "unknown mcp command %q; use stdio or install", args[0])
	}
}

// runMCPStdio bridges newline-delimited stdio JSON-RPC to the server's
// authenticated streamable HTTP endpoint. It keeps the exact API auth and
// tenancy path and writes only protocol messages on stdout.
func runMCPStdio(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 {
		return exitErr(2, "mcp stdio takes no positional arguments; use --server or a profile")
	}
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	_, profile, err := resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
	if err != nil {
		return exitErr(3, "%v", err)
	}
	if profile.Token == "" && profile.Session == "" {
		return exitErr(3, "no credential for MCP stdio; run `crowsnest login --token-stdin` or set CROWSNEST_TOKEN")
	}
	client := newStreamClient(profile)
	endpoint := strings.TrimRight(profile.Server, "/") + "/api/v1/mcp"

	lines := make(chan string)
	scanErr := make(chan error, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdin)
		scanner.Buffer(make([]byte, 64*1024), 16<<20)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				scanErr <- nil
				return
			}
		}
		scanErr <- scanner.Err()
	}()
	for {
		var line string
		select {
		case <-ctx.Done():
			return nil
		case next, ok := <-lines:
			if !ok {
				if err := <-scanErr; err != nil {
					return exitErr(1, "mcp stdio: %v", err)
				}
				return nil
			}
			line = strings.TrimSpace(next)
		}
		if line == "" {
			continue
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.Unmarshal([]byte(line), &request)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte(line)))
		if err != nil {
			fmt.Fprintln(stderr, "crowsnest mcp stdio:", err)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if profile.Token != "" {
			req.Header.Set("Authorization", "Bearer "+profile.Token)
		} else {
			req.Header.Set("Cookie", "crowsnest_session="+profile.Session)
			if profile.CSRF != "" {
				req.Header.Set("X-Crowsnest-CSRF", profile.CSRF)
			}
		}
		if profile.Project != "" {
			req.Header.Set("X-Crowsnest-Project", profile.Project)
		}
		resp, err := client.HTTPClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Fprintln(stderr, "crowsnest mcp stdio: request failed:", err)
			if len(request.ID) > 0 && string(request.ID) != "null" {
				writeJSONRPCError(stdout, request.ID, -32000, "cannot reach crowsnest server")
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if readErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Fprintln(stderr, "crowsnest mcp stdio: read response:", readErr)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			apiErr := parseAPIError(http.MethodPost, "/api/v1/mcp", resp.StatusCode, body)
			fmt.Fprintln(stderr, "crowsnest mcp stdio:", apiErr.Error())
			if len(request.ID) > 0 && string(request.ID) != "null" {
				writeJSONRPCError(stdout, request.ID, -32001, apiErr.Error())
			}
			continue
		}
		if len(resp.Header.Get("Content-Type")) > 0 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			dec := newSSEDecoder(bytes.NewReader(body))
			for {
				_, data, err := dec.next()
				if err == io.EOF {
					break
				}
				if err != nil {
					fmt.Fprintln(stderr, "crowsnest mcp stdio: decode stream:", err)
					break
				}
				if data == "" {
					continue
				}
				if err := writeJSONLine(stdout, data); err != nil {
					return err
				}
			}
			continue
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) == 0 {
			continue
		}
		if err := writeJSONLine(stdout, string(trimmed)); err != nil {
			return err
		}
	}
}

func writeJSONLine(w io.Writer, raw string) error {
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(raw)); err != nil {
		return exitErr(1, "invalid JSON from MCP endpoint: %v", err)
	}
	_, err := fmt.Fprintln(w, compact.String())
	return err
}

func writeJSONRPCError(w io.Writer, id json.RawMessage, code int, message string) {
	payload := map[string]any{
		"jsonrpc": "2.0",
		"error":   map[string]any{"code": code, "message": message},
	}
	if len(id) > 0 {
		payload["id"] = id
	} else {
		payload["id"] = nil
	}
	raw, _ := json.Marshal(payload)
	fmt.Fprintln(w, string(raw))
}

func runMCPInstall(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return exitErr(2, "usage: crowsnest mcp install <claude|codex|cursor|opencode|vscode> [--dry-run] [--token-stdin]")
	}
	client := strings.ToLower(strings.TrimSpace(args[0]))
	switch client {
	case "claude-code":
		client = "claude"
	case "vs-code":
		client = "vscode"
	case "open-code":
		client = "opencode"
	}
	if !validMCPClient(client) {
		return exitErr(2, "unknown MCP client %q; use claude, codex, cursor, opencode or vscode", args[0])
	}
	flags, rest, err := localFlag(args[1:], "token-stdin")
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return exitErr(2, "mcp install takes only the client name and flags")
	}
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	var profile Profile
	if _, ok := flags["token-stdin"]; ok {
		token, err := readSecretLine(stdin)
		if err != nil {
			return exitErr(2, "--token-stdin: %v", err)
		}
		profileName := strings.TrimSpace(opts.profile)
		if profileName == "" {
			profileName = strings.TrimSpace(getenv("CROWSNEST_PROFILE"))
		}
		if profileName == "" {
			profileName = cfg.Current
		}
		stored := cfg.Profiles[profileName]
		server := strings.TrimSpace(opts.server)
		if server == "" {
			server = strings.TrimSpace(getenv("CROWSNEST_SERVER"))
		}
		if server == "" {
			server = stored.Server
		}
		if server == "" {
			return exitErr(2, "mcp install --token-stdin needs --server URL or a saved profile")
		}
		server = strings.TrimRight(server, "/")
		if !strings.HasPrefix(server, "http://") && !strings.HasPrefix(server, "https://") {
			return exitErr(2, "server %q must start with http:// or https://", server)
		}
		project := strings.TrimSpace(opts.project)
		if project == "" {
			project = strings.TrimSpace(getenv("CROWSNEST_PROJECT"))
		}
		if project == "" {
			project = stored.Project
		}
		profile = Profile{Server: server, Token: token, Project: project}
	} else {
		_, profile, err = resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
		if err != nil {
			return exitErr(3, "%v", err)
		}
	}
	if profile.Token == "" {
		return exitErr(3, "mcp install needs an API key token; run `crowsnest login --token-stdin` or set CROWSNEST_TOKEN (or pass --token-stdin)")
	}
	// Verify the credential before writing a client config.
	if _, _, err := newClient(profile).APICall(ctx, "GET", "/me", nil, nil, nil); err != nil {
		return err
	}
	targetPath, err := clientConfigPath(client, getenv)
	if err != nil {
		return exitErr(1, "%v", err)
	}
	oldContent, readErr := os.ReadFile(targetPath)
	exists := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return exitErr(1, "read %s: %v", targetPath, readErr)
	}
	serverRoot := strings.TrimRight(profile.Server, "/")
	endpoint := serverRoot + "/api/v1/mcp"
	var newContent []byte
	if client == "codex" {
		newContent = mergeCodexTOML(string(oldContent), serverRoot, profile.Token, profile.Project)
	} else {
		newContent, err = mergeMCPJSON(client, string(oldContent), endpoint, profile.Token, profile.Project)
		if err != nil {
			return exitErr(1, "%s: %v; leaving it unchanged", targetPath, err)
		}
	}
	changed := !exists || string(oldContent) != string(newContent)
	summary := mcpInstallSummary(client, targetPath, oldContent, exists, serverRoot, profile, changed)
	if opts.dryRun {
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"client": client, "path": targetPath, "dryRun": true, "changed": changed, "summary": summary})
		}
		fmt.Fprint(stdout, summary)
		if changed {
			fmt.Fprintf(stdout, "Would update %s (%s). Re-run without --dry-run to write it.\n", targetPath, client)
		} else {
			fmt.Fprintf(stdout, "%s is already up to date for %s.\n", targetPath, client)
		}
		return nil
	}
	if changed {
		if err := writeFileAtomic(targetPath, newContent, exists); err != nil {
			return exitErr(1, "write %s: %v", targetPath, err)
		}
	}
	if opts.jsonMode {
		return writeJSON(stdout, map[string]any{"client": client, "path": targetPath, "changed": changed, "written": changed, "summary": summary})
	}
	fmt.Fprint(stdout, summary)
	if changed {
		fmt.Fprintf(stdout, "Configured %s MCP client in %s. Restart the client to connect.\n", client, targetPath)
	} else {
		fmt.Fprintf(stdout, "%s is already up to date for %s.\n", targetPath, client)
	}
	return nil
}

func validMCPClient(client string) bool {
	switch client {
	case "claude", "codex", "cursor", "opencode", "vscode":
		return true
	}
	return false
}

func clientConfigPath(client string, getenv func(string) string) (string, error) {
	home := strings.TrimSpace(getenv("HOME"))
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = h
	}
	xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME"))
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	switch client {
	case "claude":
		return filepath.Join(home, ".claude.json"), nil
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json"), nil
	case "opencode":
		return filepath.Join(xdg, "opencode", "opencode.json"), nil
	case "vscode":
		return filepath.Join(xdg, "Code", "User", "mcp.json"), nil
	case "codex":
		return filepath.Join(home, ".codex", "config.toml"), nil
	}
	return "", fmt.Errorf("unknown client %q", client)
}

func writeFileAtomic(path string, content []byte, _ bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Client config files carry the API token, so they never stay world-readable.
	mode := os.FileMode(0o600)
	tmp, err := os.CreateTemp(dir, ".mcp-install-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func mergeMCPJSON(client, existing, endpoint, token, project string) ([]byte, error) {
	root := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		if err := json.Unmarshal([]byte(existing), &root); err != nil {
			return nil, fmt.Errorf("existing config is not valid JSON")
		}
		if root == nil {
			return nil, fmt.Errorf("existing config is not a JSON object")
		}
	}
	headers := map[string]any{"Authorization": "Bearer " + token}
	if project != "" {
		headers["X-Crowsnest-Project"] = project
	}
	entry := map[string]any{
		"url":     endpoint,
		"headers": headers,
	}
	var containerKey, typeValue string
	switch client {
	case "claude", "cursor":
		containerKey, typeValue = "mcpServers", "http"
	case "vscode":
		containerKey, typeValue = "servers", "http"
	case "opencode":
		containerKey, typeValue = "mcp", "remote"
	default:
		return nil, fmt.Errorf("unsupported JSON client %q", client)
	}
	if typeValue == "http" {
		entry["type"] = "http"
	} else {
		entry["type"] = "remote"
		entry["enabled"] = true
	}
	container, ok := root[containerKey].(map[string]any)
	if !ok {
		if root[containerKey] != nil {
			return nil, fmt.Errorf("existing %q field is not an object", containerKey)
		}
		container = map[string]any{}
	}
	// Preserve any existing fields for our own entry (for example extra headers) while setting ours.
	if prior, ok := container["crowsnest"].(map[string]any); ok {
		for k, v := range prior {
			if _, ours := entry[k]; !ours {
				entry[k] = v
			}
		}
		entry["url"] = endpoint
		entry["type"] = typeValue
		if headers, ok := prior["headers"].(map[string]any); ok {
			for k, v := range headers {
				if k == "Authorization" || k == "X-Crowsnest-Project" {
					continue
				}
				if _, ours := entry["headers"].(map[string]any)[k]; !ours {
					entry["headers"].(map[string]any)[k] = v
				}
			}
		}
		entry["headers"].(map[string]any)["Authorization"] = "Bearer " + token
		if project != "" {
			entry["headers"].(map[string]any)["X-Crowsnest-Project"] = project
		} else {
			delete(entry["headers"].(map[string]any), "X-Crowsnest-Project")
		}
		if typeValue == "remote" {
			entry["enabled"] = true
		}
	}
	container["crowsnest"] = entry
	root[containerKey] = container
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func mergeCodexTOML(existing, serverRoot, token, project string) []byte {
	section := "[mcp_servers.crowsnest]"
	args := []string{"mcp", "stdio", "--server", serverRoot}
	if project != "" {
		args = append(args, "--project", project)
	}
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = strconv.Quote(arg)
	}
	block := section + "\n" + fmt.Sprintf("command = %s\nargs = [%s]\nenv = { CROWSNEST_TOKEN = %s }\n",
		strconv.Quote("crowsnest"), strings.Join(quotedArgs, ", "), strconv.Quote(token))
	lines := strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n")
	start, end := -1, len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == section {
			start = i
			continue
		}
		if start >= 0 && i > start && strings.HasPrefix(trimmed, "[") {
			end = i
			break
		}
	}
	if start >= 0 {
		before := append([]string{}, lines[:start]...)
		after := append([]string{}, lines[end:]...)
		out := strings.Join(before, "\n")
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if out != "" && !strings.HasSuffix(out, "\n\n") {
			out += "\n"
		}
		out += block
		if rest := strings.TrimLeft(strings.Join(after, "\n"), "\n"); rest != "" {
			out += "\n" + rest
		}
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		return []byte(out)
	}
	out := strings.TrimRight(existing, "\n")
	if out != "" {
		out += "\n\n"
	}
	out += block
	return []byte(out)
}

func safeDisplayURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[invalid URL]"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}

func priorMCPJSONEntry(client string, existing []byte) (present bool, priorToken string) {
	if len(existing) == 0 {
		return false, ""
	}
	var root map[string]any
	if json.Unmarshal(existing, &root) != nil || root == nil {
		return false, ""
	}
	containerKey := map[string]string{"claude": "mcpServers", "cursor": "mcpServers", "vscode": "servers", "opencode": "mcp"}[client]
	container, _ := root[containerKey].(map[string]any)
	entry, ok := container["crowsnest"].(map[string]any)
	if !ok {
		return false, ""
	}
	headers, _ := entry["headers"].(map[string]any)
	auth, _ := headers["Authorization"].(string)
	return true, strings.TrimPrefix(auth, "Bearer ")
}

func priorCodexEntry(existing []byte) (present bool, priorToken string) {
	lines := strings.Split(strings.ReplaceAll(string(existing), "\r\n", "\n"), "\n")
	inSection := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "[mcp_servers.crowsnest]" {
			inSection = true
			present = true
			continue
		}
		if inSection && strings.HasPrefix(trimmed, "[") {
			break
		}
		if inSection && strings.HasPrefix(trimmed, "env") {
			if idx := strings.Index(trimmed, "CROWSNEST_TOKEN"); idx >= 0 {
				rest := trimmed[idx:]
				if q1 := strings.Index(rest, "\""); q1 >= 0 {
					if q2 := strings.Index(rest[q1+1:], "\""); q2 >= 0 {
						if decoded, err := strconv.Unquote(rest[q1 : q1+1+q2+1]); err == nil {
							priorToken = decoded
						}
					}
				}
			}
		}
	}
	return present, priorToken
}

func mcpInstallSummary(client, path string, oldContent []byte, exists bool, serverRoot string, profile Profile, changed bool) string {
	var entryName, credentialName string
	present := false
	priorToken := ""
	if client == "codex" {
		entryName = "[mcp_servers.crowsnest]"
		credentialName = "CROWSNEST_TOKEN"
		present, priorToken = priorCodexEntry(oldContent)
	} else {
		switch client {
		case "vscode":
			entryName = "servers.crowsnest"
		case "opencode":
			entryName = "mcp.crowsnest"
		default:
			entryName = "mcpServers.crowsnest"
		}
		credentialName = "Authorization: Bearer"
		present, priorToken = priorMCPJSONEntry(client, oldContent)
	}
	action := "create"
	if exists {
		switch {
		case !changed:
			action = "unchanged"
		case present:
			action = "update"
		default:
			action = "add"
		}
	}
	credentialState := "new"
	if present {
		if priorToken == profile.Token {
			credentialState = "unchanged"
		} else {
			credentialState = "rotated"
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "client: %s\n", client)
	fmt.Fprintf(&b, "path: %s\n", path)
	fmt.Fprintf(&b, "entry: %s\n", entryName)
	fmt.Fprintf(&b, "action: %s\n", action)
	fmt.Fprintf(&b, "endpoint: %s\n", safeDisplayURL(serverRoot+"/api/v1/mcp"))
	if client == "codex" {
		fmt.Fprintf(&b, "command: crowsnest mcp stdio --server %s", safeDisplayURL(serverRoot))
		if profile.Project != "" {
			fmt.Fprintf(&b, " --project %s", profile.Project)
		}
		b.WriteString("\n")
	}
	if profile.Project != "" {
		fmt.Fprintf(&b, "project: %s\n", profile.Project)
	}
	fmt.Fprintf(&b, "credential: %s = cn_REDACTED (%s)\n", credentialName, credentialState)
	return b.String()
}

var _ = url.Values{}
