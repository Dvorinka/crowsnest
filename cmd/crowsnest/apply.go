package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/configfile"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/migrations"
)

func applyConfig(ctx context.Context, args []string, pool *pgxpool.Pool, getenv func(string) string, rt *settings.Service, stdout io.Writer) error {
	dryRun := false
	builtins := false
	projectID := ""
	files := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--builtins":
			builtins = true
		case arg == "--project":
			if projectID != "" || i+1 >= len(args) {
				return fmt.Errorf("apply needs one --project value\n%s", usage)
			}
			i++
			projectID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--project="):
			if projectID != "" {
				return fmt.Errorf("apply needs one --project value\n%s", usage)
			}
			projectID = strings.TrimSpace(strings.TrimPrefix(arg, "--project="))
		default:
			files = append(files, arg)
		}
	}
	if builtins && len(files) > 0 {
		return fmt.Errorf("apply --builtins does not take a YAML file\n%s", usage)
	}
	if !builtins && len(files) != 1 {
		return fmt.Errorf("apply needs exactly one YAML file or --builtins\n%s", usage)
	}
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return fmt.Errorf("database has pending migrations; run `crowsnest migrate up` first")
	}
	sourceName := "built-in dashboards"
	var parsed *configfile.File
	var parseErr error
	if builtins {
		parsed, parseErr = configfile.AllBuiltinDashboardsFile()
	} else {
		sourceName = filepath.Base(files[0])
		data, readErr := os.ReadFile(files[0])
		if readErr != nil {
			return fmt.Errorf("read %s: %w", files[0], readErr)
		}
		parsed, parseErr = configfile.Parse(data, getenv)
	}
	if parseErr != nil {
		return parseErr
	}
	scoped, scopedCtx, resolvedProject, err := resolveProjectScope(ctx, pool, projectID)
	if err != nil {
		return err
	}
	summary, err := configfile.Apply(scopedCtx, scoped, parsed, dryRun)
	if err != nil {
		return err
	}
	runtimeChanged := 0
	if len(parsed.RuntimeSettings) > 0 {
		if rt == nil {
			return fmt.Errorf("runtime settings service is unavailable")
		}
		if dryRun {
			preview, err := rt.Preview(ctx, parsed.RuntimeSettings)
			if err != nil {
				return err
			}
			for _, ch := range preview.Applied {
				if ch.Changed {
					runtimeChanged++
					fmt.Fprintf(stdout, "would set runtime setting %s (%s)\n", ch.Key, ch.Source)
				}
			}
		} else {
			res, err := rt.Set(ctx, parsed.RuntimeSettings, settings.Actor{Type: "apply", ID: "config-as-code"})
			if err != nil {
				return err
			}
			for _, ch := range res.Applied {
				if ch.Changed {
					runtimeChanged++
				}
				fmt.Fprintf(stdout, "applied runtime setting %s\n", ch.Key)
			}
			if res.EnvSync.Status == "error" {
				fmt.Fprintf(stdout, "warning: managed ENV file not updated: %s\n", res.EnvSync.LastError)
			}
		}
	}
	if !dryRun && (summary.Created > 0 || summary.Updated > 0 || runtimeChanged > 0) {
		if _, err := entity.New(pool).RecordChangeEvent(scopedCtx, entity.ChangeInput{
			Kind:  "config",
			Title: fmt.Sprintf("Applied %s to %s (%d created, %d updated, %d settings)", sourceName, resolvedProject, summary.Created, summary.Updated, runtimeChanged),
		}); err != nil {
			return fmt.Errorf("record config change: %w", err)
		}
	}
	for _, line := range summary.Lines {
		fmt.Fprintln(stdout, line)
	}
	verb := "applied"
	if dryRun {
		verb = "dry run"
	}
	_, err = fmt.Fprintf(stdout, "%s: %d created, %d updated, %d unchanged\n", verb, summary.Created, summary.Updated, summary.Unchanged)
	return err
}
