// Ported from Dvorinka/beszel PocketBase domains import semantics (MIT, henrygd).
package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/api"
	"github.com/Dvorinka/crowsnest/migrations"
)

// importBeszelCommand reads the hub database directly. It intentionally does
// not receive a jobs queue, so an import cannot trigger checks or delivery.
func importBeszelCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	dryRun := false
	path := ""
	projectID := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--sqlite":
			if path != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", beszelImportUsage)
			}
			i++
			path = args[i]
		case strings.HasPrefix(arg, "--sqlite="):
			if path != "" {
				return fmt.Errorf("%s", beszelImportUsage)
			}
			path = strings.TrimPrefix(arg, "--sqlite=")
		case arg == "--project":
			if projectID != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", beszelImportUsage)
			}
			i++
			projectID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--project="):
			if projectID != "" {
				return fmt.Errorf("%s", beszelImportUsage)
			}
			projectID = strings.TrimSpace(strings.TrimPrefix(arg, "--project="))
		default:
			return fmt.Errorf("unknown import argument %q\n%s", arg, beszelImportUsage)
		}
	}
	if path == "" {
		return fmt.Errorf("%s", beszelImportUsage)
	}
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return fmt.Errorf("database has pending migrations; run `crowsnest migrate up` first")
	}
	scoped, scopeCtx, _, err := resolveProjectScope(ctx, pool, projectID)
	if err != nil {
		return err
	}
	result, err := api.ImportBeszelSQLite(scopeCtx, scoped, path, dryRun)
	if err != nil {
		return err
	}
	for _, item := range result.Imported {
		action := item.Action
		if action == "" || action == "created" {
			action = "imported"
		}
		if dryRun {
			switch action {
			case "imported":
				action = "would import"
			case "updated":
				action = "would update"
			case "adopted":
				action = "would adopt"
			}
		}
		_, _ = fmt.Fprintf(stdout, "%s domain %s\n", action, item.Domain.Name)
	}
	for _, item := range result.ImportedMonitors {
		action := item.Action
		if action == "" || action == "created" {
			action = "imported"
		}
		if dryRun {
			switch action {
			case "imported":
				action = "would import"
			case "updated":
				action = "would update"
			case "adopted":
				action = "would adopt"
			}
		}
		_, _ = fmt.Fprintf(stdout, "%s monitor %s (%s)\n", action, item.Monitor.Name, item.Monitor.Type)
		for _, note := range item.Notes {
			_, _ = fmt.Fprintf(stdout, "  note: %s\n", note)
		}
	}
	for _, skipped := range result.Skipped {
		_, _ = fmt.Fprintf(stdout, "skipped %s: %s\n", skipped.Name, skipped.Reason)
	}
	for _, skipped := range result.SkippedMonitors {
		_, _ = fmt.Fprintf(stdout, "skipped %s: %s\n", skipped.Name, skipped.Reason)
	}
	for _, item := range result.ImportedSystems {
		action := item.Action
		if action == "" || action == "created" {
			action = "imported"
		}
		if dryRun {
			switch action {
			case "imported":
				action = "would import"
			case "updated":
				action = "would update"
			}
		}
		_, _ = fmt.Fprintf(stdout, "%s system (host) %s\n", action, item.Host.Name)
	}
	for _, item := range result.ImportedAlerts {
		action := item.Action
		if action == "" || action == "created" {
			action = "imported"
		}
		if dryRun {
			action = "would import"
		}
		_, _ = fmt.Fprintf(stdout, "%s alert threshold %s\n", action, item.Rule.Name)
	}
	for _, skipped := range result.SkippedUsers {
		_, _ = fmt.Fprintf(stdout, "user %s: %s\n", skipped.Email, skipped.Reason)
	}
	for _, warning := range result.Warnings {
		_, _ = fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	_, _ = fmt.Fprintf(stdout, "domains: %d changed, %d snapshots\n", result.Domains, result.Snapshots)
	_, _ = fmt.Fprintf(stdout, "monitors: %d changed\n", result.Monitors)
	_, _ = fmt.Fprintf(stdout, "systems: %d changed\n", result.Systems)
	_, _ = fmt.Fprintf(stdout, "alerts: %d changed\n", result.Alerts)
	if dryRun {
		_, err = fmt.Fprintf(stdout, "dry run: %d would import, %d skipped\n",
			len(result.Imported)+len(result.ImportedMonitors)+len(result.ImportedSystems)+len(result.ImportedAlerts),
			len(result.Skipped)+len(result.SkippedMonitors)+len(result.SkippedUsers))
	} else {
		_, err = fmt.Fprintf(stdout, "imported: %d domains, %d monitors, %d systems, %d alerts, %d skipped\n",
			len(result.Imported), len(result.ImportedMonitors), len(result.ImportedSystems), len(result.ImportedAlerts),
			len(result.Skipped)+len(result.SkippedMonitors)+len(result.SkippedUsers))
	}
	return err
}
