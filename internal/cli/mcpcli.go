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
	"regexp"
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
	client := newClient(profile)
	client.HTTPClient.Timeout = 0
	endpoint := strings.TrimRight(profile.Server, "/") + "/api/v1/mcp"

	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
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
	if err := scanner.Err(); err != nil {
		return exitErr(1, "mcp stdio: %v", err)
	}
	return nil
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

var secretTokenPattern = regexp.MustCompile(`cn_[A-Za-z0-9_-]{12,}`)

func redactSecrets(text, token string) string {
	if token != "" {
		text = strings.ReplaceAll(text, token, "cn_REDACTED")
	}
	return secretTokenPattern.ReplaceAllString(text, "cn_REDACTED")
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
		server := strings.TrimSpace(opts.server)
		if server == "" {
			server = strings.TrimSpace(getenv("CROWSNEST_SERVER"))
		}
		if server == "" {
			if name := opts.profile; name != "" {
				server = cfg.Profiles[name].Server
			} else if cfg.Current != "" {
				server = cfg.Profiles[cfg.Current].Server
			}
		}
		if server == "" {
			return exitErr(2, "mcp install --token-stdin needs --server URL or a saved profile")
		}
		profile = Profile{Server: strings.TrimRight(server, "/"), Token: token, Project: opts.project}
	} else {
		cfg2, _, err := loadConfig(getenv)
		if err != nil {
			return exitErr(1, "%v", err)
		}
		_, profile, err = resolveProfile(getenv, cfg2, opts.profile, opts.server, opts.project)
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
	endpoint := strings.TrimRight(profile.Server, "/") + "/api/v1/mcp"
	var newContent []byte
	if client == "codex" {
		newContent = mergeCodexTOML(string(oldContent), strings.TrimRight(profile.Server, "/"), profile.Token)
	} else {
		newContent, err = mergeMCPJSON(client, string(oldContent), endpoint, profile.Token)
		if err != nil {
			return exitErr(1, "%s: %v; leaving it unchanged", targetPath, err)
		}
	}
	changed := !exists || string(oldContent) != string(newContent)
	diff := unifiedDiff(redactSecrets(string(oldContent), profile.Token), redactSecrets(string(newContent), profile.Token), targetPath)
	if opts.dryRun {
		if opts.jsonMode {
			return writeJSON(stdout, map[string]any{"client": client, "path": targetPath, "dryRun": true, "changed": changed, "diff": diff})
		}
		fmt.Fprint(stdout, diff)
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
		return writeJSON(stdout, map[string]any{"client": client, "path": targetPath, "changed": changed, "written": changed, "diff": diff})
	}
	if diff != "" {
		fmt.Fprint(stdout, diff)
	}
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

func mergeMCPJSON(client, existing, endpoint, token string) ([]byte, error) {
	root := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		if err := json.Unmarshal([]byte(existing), &root); err != nil {
			return nil, fmt.Errorf("existing config is not valid JSON")
		}
		if root == nil {
			return nil, fmt.Errorf("existing config is not a JSON object")
		}
	}
	entry := map[string]any{
		"url":     endpoint,
		"headers": map[string]any{"Authorization": "Bearer " + token},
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
				if _, ours := entry["headers"].(map[string]any)[k]; !ours {
					entry["headers"].(map[string]any)[k] = v
				}
			}
		}
		entry["headers"].(map[string]any)["Authorization"] = "Bearer " + token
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

func mergeCodexTOML(existing, endpoint, token string) []byte {
	section := "[mcp_servers.crowsnest]"
	block := section + "\n" + fmt.Sprintf("command = %s\nargs = [%s, %s, %s, %s]\nenv = { CROWSNEST_TOKEN = %s }\n",
		strconv.Quote("crowsnest"),
		strconv.Quote("mcp"), strconv.Quote("stdio"), strconv.Quote("--server"), strconv.Quote(endpoint),
		strconv.Quote(token))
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

func unifiedDiff(oldText, newText, path string) string {
	if oldText == newText {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", path, path)
	oldLines := strings.Split(strings.TrimSuffix(oldText, "\n"), "\n")
	newLines := strings.Split(strings.TrimSuffix(newText, "\n"), "\n")
	if oldText == "" {
		oldLines = []string{}
	}
	if newText == "" {
		newLines = []string{}
	}
	// Simple LCS diff; config files are small.
	n, m := len(oldLines), len(newLines)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && oldLines[i] == newLines[j]:
			fmt.Fprintf(&b, " %s\n", oldLines[i])
			i++
			j++
		case j < m && (i >= n || lcs[i][j+1] >= lcs[i+1][j]):
			fmt.Fprintf(&b, "+%s\n", newLines[j])
			j++
		default:
			fmt.Fprintf(&b, "-%s\n", oldLines[i])
			i++
		}
	}
	return b.String()
}

var _ = url.Values{}
