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

// importBeszelCommand adopts a PocketBase backup through the scoped API and
// writes a human-readable summary. It never receives a job queue, so an import
// cannot enqueue checks or notification delivery.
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

	writeErr := writeReport(stdout, result, dryRun)
	return writeErr
}

func writeReport(out io.Writer, result api.BeszelImportResult, dryRun bool) error {
	for _, item := range result.Imported {
		fmt.Fprintf(out, "%s domain %s\n", actionLabel(item.Action, dryRun, true), item.Domain.Name)
	}
	for _, item := range result.ImportedMonitors {
		fmt.Fprintf(out, "%s monitor %s (%s)\n", actionLabel(item.Action, dryRun, true), item.Monitor.Name, item.Monitor.Type)
		for _, note := range item.Notes {
			fmt.Fprintf(out, "  note: %s\n", note)
		}
	}
	for _, item := range result.Skipped {
		fmt.Fprintf(out, "skipped %s: %s\n", item.Name, item.Reason)
	}
	for _, item := range result.SkippedMonitors {
		fmt.Fprintf(out, "skipped %s: %s\n", item.Name, item.Reason)
	}
	for _, item := range result.ImportedSystems {
		fmt.Fprintf(out, "%s system (host) %s\n", actionLabel(item.Action, dryRun, false), item.Host.Name)
	}
	for _, item := range result.ImportedAlerts {
		label := actionLabel(item.Action, false, false)
		if dryRun {
			label = "would import"
		}
		fmt.Fprintf(out, "%s alert threshold %s\n", label, item.Rule.Name)
	}
	for _, item := range result.SkippedUsers {
		fmt.Fprintf(out, "user %s: %s\n", item.Email, item.Reason)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(out, "warning: %s\n", warning)
	}

	fmt.Fprintf(out, "domains: %d changed, %d snapshots\n", result.Domains, result.Snapshots)
	fmt.Fprintf(out, "monitors: %d changed\n", result.Monitors)
	fmt.Fprintf(out, "systems: %d changed\n", result.Systems)
	fmt.Fprintf(out, "alerts: %d changed\n", result.Alerts)
	if dryRun {
		changed := len(result.Imported) + len(result.ImportedMonitors) + len(result.ImportedSystems) + len(result.ImportedAlerts)
		skipped := len(result.Skipped) + len(result.SkippedMonitors) + len(result.SkippedUsers)
		_, err := fmt.Fprintf(out, "dry run: %d would import, %d skipped\n", changed, skipped)
		return err
	}
	_, err := fmt.Fprintf(out, "imported: %d domains, %d monitors, %d systems, %d alerts, %d skipped\n",
		len(result.Imported), len(result.ImportedMonitors), len(result.ImportedSystems), len(result.ImportedAlerts),
		len(result.Skipped)+len(result.SkippedMonitors)+len(result.SkippedUsers))
	return err
}

func actionLabel(action string, dryRun, allowAdopt bool) string {
	switch action {
	case "", "created":
		action = "imported"
	}
	if !dryRun {
		return action
	}
	switch action {
	case "imported":
		return "would import"
	case "updated":
		return "would update"
	case "adopted":
		if allowAdopt {
			return "would adopt"
		}
		return "adopted"
	default:
		return action
	}
}
