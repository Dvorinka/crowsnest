package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/api"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/migrations"
)

const kumaImportUsage = "usage: crowsnest import uptime-kuma --sqlite FILE [--dry-run] [--project ID]"
const beszelImportUsage = "usage: crowsnest import beszel --sqlite FILE [--dry-run] [--project ID]"
const prometheusImportUsage = "usage: crowsnest import prometheus --rules|--scrape|--alertmanager FILE [--dry-run] [--project ID]"

func importCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: crowsnest import uptime-kuma|beszel|prometheus ...")
	}
	switch args[0] {
	case "uptime-kuma":
		return importUptimeKumaCommand(ctx, args[1:], pool, stdout)
	case "beszel":
		return importBeszelCommand(ctx, args[1:], pool, stdout)
	case "prometheus":
		return importPrometheusCommand(ctx, args[1:], pool, stdout)
	default:
		return fmt.Errorf("unknown import %q\nusage: crowsnest import uptime-kuma|beszel|prometheus ...", args[0])
	}
}

func importPrometheusCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	kind, path, projectID := "", "", ""
	dryRun := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--rules" || arg == "--scrape" || arg == "--alertmanager":
			if kind != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", prometheusImportUsage)
			}
			kind = strings.TrimPrefix(arg, "--")
			i++
			path = args[i]
		case arg == "--project":
			if projectID != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", prometheusImportUsage)
			}
			i++
			projectID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--project="):
			if projectID != "" {
				return fmt.Errorf("%s", prometheusImportUsage)
			}
			projectID = strings.TrimSpace(strings.TrimPrefix(arg, "--project="))
		default:
			return fmt.Errorf("unknown argument %q\n%s", arg, prometheusImportUsage)
		}
	}
	if kind == "" || path == "" {
		return fmt.Errorf("%s", prometheusImportUsage)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	st, pCtx, _, err := resolveProjectScope(ctx, pool, projectID)
	if err != nil {
		return err
	}
	switch kind {
	case "rules":
		rules, warns, err := metrics.ParsePrometheusRulesYAML(raw)
		if err != nil {
			return err
		}
		for _, w := range warns {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		if !dryRun {
			for _, r := range rules {
				if _, err := st.CreateMetricAlertRule(pCtx, store.MetricAlertRule{
					Name: r.Name, Expr: r.Expr, ForSeconds: r.ForSeconds, Severity: r.Severity,
					Labels: r.Labels, Annotations: r.Annotations, Enabled: true,
				}); err != nil {
					return err
				}
			}
		}
		_, err = fmt.Fprintf(stdout, "%s: %d alert rules\n", map[bool]string{true: "dry run", false: "imported"}[dryRun], len(rules))
		return err
	case "scrape":
		targets, warns, err := metrics.ParsePrometheusScrapeYAML(raw)
		if err != nil {
			return err
		}
		for _, w := range warns {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		if !dryRun {
			for _, t := range targets {
				if _, err := st.CreateScrapeTarget(pCtx, store.ScrapeTarget{
					Name: t.Name, Job: t.Job, URL: t.URL,
					IntervalSeconds: t.IntervalSeconds, TimeoutSeconds: t.TimeoutSeconds,
					Labels: t.Labels, Enabled: true,
				}); err != nil {
					return err
				}
			}
		}
		_, err = fmt.Fprintf(stdout, "%s: %d scrape targets\n", map[bool]string{true: "dry run", false: "imported"}[dryRun], len(targets))
		return err
	case "alertmanager":
		recs, routes, warns, err := metrics.ParseAlertmanagerYAML(raw)
		if err != nil {
			return err
		}
		for _, w := range warns {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		if !dryRun {
			byName := map[string]string{}
			for _, r := range recs {
				cfg := []byte("{}")
				if r.Config != nil {
					cfg, _ = json.Marshal(r.Config)
				}
				ch, err := st.CreateNotificationChannel(pCtx, store.NotificationChannel{
					Name: r.Name, Kind: r.Kind, Target: r.Target, Events: []string{"down", "expiry", "change"}, Enabled: true, Config: cfg,
				})
				if err != nil {
					return err
				}
				byName[r.Name] = ch.ID
			}
			for _, rt := range routes {
				if chID, ok := byName[rt.Receiver]; ok {
					_, _ = st.CreateNotificationRule(pCtx, store.NotificationRule{
						Name: "Imported: " + rt.Receiver, Event: "down", MatchType: "all", ChannelID: chID, Enabled: true,
					})
				}
			}
		}
		_, err = fmt.Fprintf(stdout, "%s: %d receivers, %d routes\n", map[bool]string{true: "dry run", false: "imported"}[dryRun], len(recs), len(routes))
		return err
	default:
		return fmt.Errorf("%s", prometheusImportUsage)
	}
}

func importUptimeKumaCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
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
				return fmt.Errorf("%s", kumaImportUsage)
			}
			i++
			path = args[i]
		case strings.HasPrefix(arg, "--sqlite="):
			if path != "" {
				return fmt.Errorf("%s", kumaImportUsage)
			}
			path = strings.TrimPrefix(arg, "--sqlite=")
		case arg == "--project":
			if projectID != "" || i+1 >= len(args) {
				return fmt.Errorf("%s", kumaImportUsage)
			}
			i++
			projectID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--project="):
			if projectID != "" {
				return fmt.Errorf("%s", kumaImportUsage)
			}
			projectID = strings.TrimSpace(strings.TrimPrefix(arg, "--project="))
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
	scoped, scopeCtx, _, err := resolveProjectScope(ctx, pool, projectID)
	if err != nil {
		return err
	}
	result, err := api.ImportKumaSQLite(scopeCtx, scoped, jobs.NewQueue(pool), path, dryRun)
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
