package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const flagsImportUsage = `usage: crowsnest flags import --file <path|-> [--dry-run] [--json]

Imports PostHog feature flag definitions from a JSON export (a flag array, a
PostHog /feature_flags response {results:[...]}, or a single flag object).
Idempotent upsert by flag key. --file - reads the export from stdin.
--dry-run prints the plan without writing. Unsupported PostHog constructs are
reported per flag and skipped.`

func runFlagsImport(ctx context.Context, args []string, opts globals, getenv func(string) string, stdin io.Reader, stdout io.Writer) error {
	if opts.help {
		fmt.Fprintln(stdout, flagsImportUsage)
		return nil
	}
	flags, rest, err := localFlag(args, "file")
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		return exitErr(2, "usage: crowsnest flags import --file <path|-> [--dry-run]")
	}
	path := strings.TrimSpace(flags["file"])
	if path == "" && len(rest) == 1 {
		path = strings.TrimSpace(rest[0])
	}
	if path == "" {
		return exitErr(2, "flags import needs --file <path|-> (or a path argument)")
	}
	var raw []byte
	if path == "-" {
		raw, err = io.ReadAll(io.LimitReader(stdin, 8<<20))
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return exitErr(2, "read export: %v", err)
	}
	entries, err := flagImportArray(raw)
	if err != nil {
		return exitErr(2, "flags import: %v", err)
	}
	client, err := settingsClient(opts, getenv)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"flags": entries, "dryRun": opts.dryRun})
	if err != nil {
		return exitErr(2, "encode import request: %v", err)
	}
	resp, respRaw, err := client.APICall(ctx, "POST", "/flags/import", nil, body, nil)
	if err != nil {
		return err
	}
	if opts.jsonMode {
		return writeResponse(stdout, respRaw, resp.Header.Get("Content-Type"), true, resp.StatusCode)
	}
	var parsed struct {
		DryRun    bool `json:"dryRun"`
		Total     int  `json:"total"`
		Created   int  `json:"created"`
		Updated   int  `json:"updated"`
		Unchanged int  `json:"unchanged"`
		Skipped   int  `json:"skipped"`
		Results   []struct {
			Key        string `json:"key"`
			Action     string `json:"action"`
			Type       string `json:"type"`
			SkipReason string `json:"skipReason"`
			Issues     []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"issues"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respRaw, &parsed); err != nil {
		return writeResponse(stdout, respRaw, resp.Header.Get("Content-Type"), false, resp.StatusCode)
	}
	mode := "imported"
	if parsed.DryRun {
		mode = "preview (dry run)"
	}
	fmt.Fprintf(stdout, "flags import %s: %d total, %d created, %d updated, %d unchanged, %d skipped\n",
		mode, parsed.Total, parsed.Created, parsed.Updated, parsed.Unchanged, parsed.Skipped)
	for _, r := range parsed.Results {
		line := fmt.Sprintf("%-9s %s", r.Action, r.Key)
		if r.Type != "" {
			line += " (" + r.Type + ")"
		}
		if r.SkipReason != "" {
			line += " [" + r.SkipReason + "]"
		}
		fmt.Fprintln(stdout, line)
		for _, issue := range r.Issues {
			if issue.Code == r.SkipReason {
				fmt.Fprintf(stdout, "          %s\n", issue.Message)
				continue
			}
			fmt.Fprintf(stdout, "          note %s: %s\n", issue.Code, issue.Message)
		}
	}
	return nil
}

// flagImportArray normalises supported PostHog export shapes into a JSON array.
func flagImportArray(raw []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("the export is empty")
	}
	switch trimmed[0] {
	case '[':
		return json.RawMessage(trimmed), nil
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, fmt.Errorf("parse export object: %w", err)
		}
		for _, field := range []string{"results", "flags"} {
			if fieldRaw, ok := obj[field]; ok {
				var entries []json.RawMessage
				if err := json.Unmarshal(fieldRaw, &entries); err != nil {
					return nil, fmt.Errorf("parse export %q: %w", field, err)
				}
				out, _ := json.Marshal(entries)
				return out, nil
			}
		}
		if _, ok := obj["key"]; ok {
			out, _ := json.Marshal([]json.RawMessage{trimmed})
			return out, nil
		}
		return nil, fmt.Errorf("expected a flag array, an object with results, or a single flag object")
	default:
		return nil, fmt.Errorf("expected JSON (a PostHog flag export array or object)")
	}
}
