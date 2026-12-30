package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"text/tabwriter"

	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/surface"
)

func settingsUsage() string {
	return `usage: crowsnest settings <verb> [args] [flags]
  list                                Effective settings with source, restart and ENV sync state
  get <key>                           One effective runtime setting
  set <key> <value>                   Save an explicit override (secret keys read the value from stdin)
  unset <key> --yes                   Remove an override and its managed ENV entry
  sync [--dry-run] --yes              Reconcile the managed ENV file from persisted overrides
  diff                                Show drift between overrides and the managed ENV file
  schema [key]                        Typed registry metadata and bootstrap-only exceptions
  info                                Legacy organisation settings summary
  update                              Legacy organisation settings update

Keys are ENV variable names such as CROWSNEST_DNS_RESOLVER. Global flags: --json, --dry-run, --yes, --profile, --server.`
}

func settingsClient(opts globals, getenv func(string) string) (*Client, error) {
	cfg, _, err := loadConfig(getenv)
	if err != nil {
		return nil, exitErr(1, "%v", err)
	}
	_, profile, err := resolveProfile(getenv, cfg, opts.profile, opts.server, opts.project)
	if err != nil {
		return nil, exitErr(3, "%v", err)
	}
	return newClient(profile), nil
}

func settingsFetch(ctx context.Context, client *Client, method, path string, body []byte) (map[string]any, error) {
	resp, raw, err := client.APICall(ctx, method, path, nil, body, nil)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed == nil {
		parsed = map[string]any{}
	}
	parsed["__raw"] = string(raw)
	parsed["__content_type"] = resp.Header.Get("Content-Type")
	parsed["__status"] = float64(resp.StatusCode)
	return parsed, nil
}

func settingsEmit(stdout io.Writer, res map[string]any, opts globals) error {
	raw, _ := res["__raw"].(string)
	contentType, _ := res["__content_type"].(string)
	status := 200
	if code, ok := res["__status"].(float64); ok {
		status = int(code)
	}
	return writeResponse(stdout, []byte(raw), contentType, opts.jsonMode, status)
}

func settingsJSONPayload(res map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range res {
		if strings.HasPrefix(k, "__") {
			continue
		}
		out[k] = v
	}
	return out
}

func envSyncError(res map[string]any) error {
	sync, _ := res["envSync"].(map[string]any)
	if sync == nil {
		return nil
	}
	if status, _ := sync["status"].(string); status == "error" {
		msg, _ := sync["lastError"].(string)
		if msg == "" {
			msg = "managed ENV file write failed"
		}
		return exitErr(1, "managed ENV file not updated: %s", msg)
	}
	return nil
}

func printSettingsList(stdout io.Writer, res map[string]any) error {
	rows, _ := res["settings"].([]any)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tSOURCE\tRESTART\tVALUE")
	for _, item := range rows {
		entry, _ := item.(map[string]any)
		if entry == nil {
			continue
		}
		key, _ := entry["key"].(string)
		source, _ := entry["source"].(string)
		secret, _ := entry["secret"].(bool)
		isSet, _ := entry["isSet"].(bool)
		restart := "-"
		if hot, _ := entry["hotReload"].(bool); !hot {
			restart = "restart"
		}
		value := ""
		if secret {
			value = "(secret not set)"
			if isSet {
				value = "(secret set)"
			}
		} else if v, ok := entry["value"].(string); ok {
			value = v
		}
		if drift, _ := entry["drift"].(bool); drift {
			value += " (ENV drift)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", key, source, restart, value)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if sync, ok := res["envSync"].(map[string]any); ok {
		status, _ := sync["status"].(string)
		path, _ := sync["path"].(string)
		fmt.Fprintf(stdout, "env sync: %s (%s)\n", status, path)
		if msg, _ := sync["lastError"].(string); msg != "" {
			fmt.Fprintf(stdout, "env sync error: %s\n", msg)
		}
	}
	return nil
}

func printSettingsSchema(stdout io.Writer, res map[string]any, onlyKey string) error {
	defs, _ := res["settings"].([]any)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tTYPE\tGROUP\tDEFAULT\tSECRET\tHOT")
	for _, item := range defs {
		def, _ := item.(map[string]any)
		if def == nil {
			continue
		}
		key, _ := def["key"].(string)
		if onlyKey != "" && key != onlyKey {
			continue
		}
		secret, _ := def["secret"].(bool)
		hot, _ := def["hotReload"].(bool)
		fmt.Fprintf(tw, "%s\t%v\t%v\t%v\t%t\t%t\n", key, def["type"], def["group"], def["default"], secret, hot)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if onlyKey != "" {
		return nil
	}
	if boot, ok := res["bootstrapOnly"].([]any); ok && len(boot) > 0 {
		fmt.Fprintln(stdout, "\nENV-only bootstrap exceptions:")
		for _, item := range boot {
			entry, _ := item.(map[string]any)
			fmt.Fprintf(stdout, "  %v: %v\n", entry["name"], entry["reason"])
		}
	}
	return nil
}

func runSettings(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stdout, settingsUsage())
		if len(args) == 0 {
			return exitErr(2, "choose a settings verb")
		}
		return nil
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "list", "get", "set", "unset", "sync", "diff", "schema":
	default:
		for _, op := range surface.Operations() {
			if op.CLICommand == "settings "+verb {
				if opts.help {
					printOperationHelp(stdout, op)
					return nil
				}
				return runOperation(ctx, op, rest, opts, getenv, stdin, stdout)
			}
		}
		return exitErr(2, "unknown settings verb %q; run `crowsnest settings --help`", verb)
	}
	if opts.help {
		fmt.Fprintln(stdout, settingsUsage())
		return nil
	}
	client, err := settingsClient(opts, getenv)
	if err != nil {
		return err
	}
	switch verb {
	case "list":
		res, err := settingsFetch(ctx, client, "GET", "/settings/runtime", nil)
		if err != nil {
			return err
		}
		if opts.jsonMode {
			if err := writeJSON(stdout, settingsJSONPayload(res)); err != nil {
				return err
			}
		} else if err := printSettingsList(stdout, settingsJSONPayload(res)); err != nil {
			return err
		}
		return envSyncError(res)
	case "get":
		if len(rest) != 1 {
			return exitErr(2, "usage: crowsnest settings get <key>")
		}
		res, err := settingsFetch(ctx, client, "GET", "/settings/runtime/"+url.PathEscape(rest[0]), nil)
		if err != nil {
			return err
		}
		if err := settingsEmit(stdout, res, opts); err != nil {
			return err
		}
		return envSyncError(res)
	case "diff":
		res, err := settingsFetch(ctx, client, "GET", "/settings/diff", nil)
		if err != nil {
			return err
		}
		if err := settingsEmit(stdout, res, opts); err != nil {
			return err
		}
		return envSyncError(res)
	case "schema":
		if len(rest) > 1 {
			return exitErr(2, "usage: crowsnest settings schema [key]")
		}
		onlyKey := ""
		if len(rest) == 1 {
			onlyKey = strings.TrimSpace(rest[0])
			if _, ok := settings.Lookup(onlyKey); !ok {
				return exitErr(4, "setting %q does not exist", onlyKey)
			}
		}
		res, err := settingsFetch(ctx, client, "GET", "/settings/schema", nil)
		if err != nil {
			return err
		}
		if opts.jsonMode {
			payload := settingsJSONPayload(res)
			if onlyKey != "" {
				filtered := []any{}
				if defs, ok := payload["settings"].([]any); ok {
					for _, item := range defs {
						if def, ok := item.(map[string]any); ok && def["key"] == onlyKey {
							filtered = append(filtered, def)
						}
					}
				}
				payload = map[string]any{"settings": filtered}
			}
			return writeJSON(stdout, payload)
		}
		return printSettingsSchema(stdout, settingsJSONPayload(res), onlyKey)
	case "set":
		key, value, err := settingsSetArguments(rest, stdin)
		if err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{"values": map[string]string{key: value}, "dryRun": opts.dryRun})
		res, err := settingsFetch(ctx, client, "PATCH", "/settings/runtime", body)
		if err != nil {
			return err
		}
		if err := settingsEmit(stdout, res, opts); err != nil {
			return err
		}
		if opts.dryRun {
			return nil
		}
		return envSyncError(res)
	case "unset":
		if len(rest) != 1 {
			return exitErr(2, "usage: crowsnest settings unset <key> --yes")
		}
		key := strings.TrimSpace(rest[0])
		if _, ok := settings.Lookup(key); !ok {
			return exitErr(4, "setting %q does not exist", key)
		}
		path := "/settings/runtime/" + url.PathEscape(key)
		if opts.dryRun {
			preview := map[string]any{"dryRun": true, "method": "DELETE", "path": "/api/v1" + path, "body": nil}
			if opts.jsonMode {
				return writeJSON(stdout, preview)
			}
			return writePrettyJSON(stdout, preview)
		}
		if !opts.yes {
			return exitErr(2, "settings unset is destructive; pass --yes to run it or --dry-run to preview the request")
		}
		res, err := settingsFetch(ctx, client, "DELETE", path, nil)
		if err != nil {
			return err
		}
		if err := settingsEmit(stdout, res, opts); err != nil {
			return err
		}
		return envSyncError(res)
	case "sync":
		if len(rest) > 0 {
			return exitErr(2, "usage: crowsnest settings sync [--dry-run] --yes")
		}
		if !opts.dryRun && !opts.yes {
			return exitErr(2, "settings sync rewrites the managed ENV file; pass --yes to run it or --dry-run to preview the changes")
		}
		body, _ := json.Marshal(map[string]any{"dryRun": opts.dryRun})
		res, err := settingsFetch(ctx, client, "POST", "/settings/runtime/sync", body)
		if err != nil {
			return err
		}
		if err := settingsEmit(stdout, res, opts); err != nil {
			return err
		}
		if opts.dryRun {
			return nil
		}
		return envSyncError(res)
	}
	return nil
}

func settingsSetArguments(rest []string, stdin io.Reader) (string, string, error) {
	positional := []string{}
	useStdin := false
	for _, arg := range rest {
		if arg == "--stdin" {
			useStdin = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			return "", "", exitErr(2, "unknown settings set flag %q", arg)
		}
		positional = append(positional, arg)
	}
	if len(positional) == 0 {
		return "", "", exitErr(2, "usage: crowsnest settings set <key> <value> (secrets read stdin)")
	}
	key := strings.TrimSpace(positional[0])
	def, ok := settings.Lookup(key)
	if !ok {
		return "", "", exitErr(4, "setting %q does not exist; run `crowsnest settings schema`", key)
	}
	if def.BootstrapOnly {
		return "", "", exitErr(2, "setting %s is bootstrap-only; configure it through ENV", key)
	}
	if def.Secret {
		if len(positional) > 1 {
			return "", "", exitErr(2, "secret values are not accepted as arguments; pipe the value to `crowsnest settings set %s` on stdin", key)
		}
		value, err := readSecretLine(stdin)
		if err != nil {
			return "", "", exitErr(2, "read secret value from stdin: %v", err)
		}
		return key, value, nil
	}
	if len(positional) > 2 {
		return "", "", exitErr(2, "usage: crowsnest settings set <key> <value>")
	}
	if len(positional) == 2 {
		return key, positional[1], nil
	}
	if useStdin {
		raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if err != nil {
			return "", "", exitErr(2, "read value from stdin: %v", err)
		}
		value := strings.TrimSpace(string(raw))
		if value == "" {
			return "", "", exitErr(2, "no value received on stdin")
		}
		return key, value, nil
	}
	return "", "", exitErr(2, "settings set needs a value")
}
