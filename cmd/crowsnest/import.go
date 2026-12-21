package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/api"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/migrations"
)

const kumaImportUsage = "usage: crowsnest import uptime-kuma --sqlite FILE [--dry-run]"
const beszelImportUsage = "usage: crowsnest import beszel --sqlite FILE [--dry-run]"

func importCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: crowsnest import uptime-kuma|beszel --sqlite FILE [--dry-run]")
	}
	switch args[0] {
	case "uptime-kuma":
		return importUptimeKumaCommand(ctx, args[1:], pool, stdout)
	case "beszel":
		return importBeszelCommand(ctx, args[1:], pool, stdout)
	default:
		return fmt.Errorf("unknown import %q\nusage: crowsnest import uptime-kuma|beszel --sqlite FILE [--dry-run]", args[0])
	}
}

func importUptimeKumaCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	dryRun := false
	path := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--sqlite":
			if path != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", kumaImportUsage)
			}
			i++
			path = args[i]
		case strings.HasPrefix(arg, "--sqlite="):
			if path != "" {
				return fmt.Errorf("%s", kumaImportUsage)
			}
			path = strings.TrimPrefix(arg, "--sqlite=")
		default:
			return fmt.Errorf("unknown import argument %q\n%s", arg, kumaImportUsage)
		}
	}
	if path == "" {
		return fmt.Errorf("%s", kumaImportUsage)
	}
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return fmt.Errorf("database has pending migrations; run `crowsnest migrate up` first")
	}
	result, err := api.ImportKumaSQLite(ctx, store.New(pool), jobs.NewQueue(pool), path, dryRun)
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
		_, _ = fmt.Fprintf(stdout, "%s %s (%s)\n", action, item.Monitor.Name, item.Monitor.Type)
		for _, note := range item.Notes {
			_, _ = fmt.Fprintf(stdout, "  note: %s\n", note)
		}
	}
	for _, skip := range result.Skipped {
		_, _ = fmt.Fprintf(stdout, "skipped %s: %s\n", skip.Name, skip.Reason)
	}
	for _, warning := range result.Warnings {
		_, _ = fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	_, _ = fmt.Fprintf(stdout, "related: %d tags, %d groups, %d associations, %d removed\n", result.Tags, result.Groups, result.Associations, result.AssociationsRemoved)
	_, _ = fmt.Fprintf(stdout, "notifications: %d channels, %d associations, %d removed\n", result.NotificationChannels, result.NotificationAssociations, result.NotificationAssociationsRemoved)
	_, _ = fmt.Fprintf(stdout, "status pages: %d pages, %d groups, %d associations, %d removed\n", result.StatusPages, result.StatusPageGroups, result.StatusPageAssociations, result.StatusPageAssociationsRemoved)
	_, _ = fmt.Fprintf(stdout, "maintenance: %d windows (%d removed), %d monitor links (%d removed), %d status-page links (%d removed)\n", result.MaintenanceWindows, result.MaintenanceWindowsRemoved, result.MaintenanceAssociations, result.MaintenanceAssociationsRemoved, result.MaintenanceStatusPageAssociations, result.MaintenanceStatusPageAssociationsRemoved)
	_, _ = fmt.Fprintf(stdout, "history: %d heartbeats\n", result.HeartbeatResults)
	if dryRun {
		_, err = fmt.Fprintf(stdout, "dry run: %d would import, %d skipped\n", len(result.Imported), len(result.Skipped))
	} else {
		_, err = fmt.Fprintf(stdout, "imported: %d monitors, %d skipped\n", len(result.Imported), len(result.Skipped))
	}
	return err
}
