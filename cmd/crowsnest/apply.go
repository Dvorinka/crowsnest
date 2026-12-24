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
	"github.com/Dvorinka/crowsnest/migrations"
)

func applyConfig(ctx context.Context, args []string, pool *pgxpool.Pool, getenv func(string) string, stdout io.Writer) error {
	dryRun := false
	projectID := ""
	files := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dry-run":
			dryRun = true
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
	if len(files) != 1 {
		return fmt.Errorf("apply needs exactly one YAML file\n%s", usage)
	}
	pending, err := migrations.Pending(ctx, pool)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return fmt.Errorf("database has pending migrations; run `crowsnest migrate up` first")
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		return fmt.Errorf("read %s: %w", files[0], err)
	}
	parsed, err := configfile.Parse(data, getenv)
	if err != nil {
		return err
	}
	scoped, scopedCtx, resolvedProject, err := resolveProjectScope(ctx, pool, projectID)
	if err != nil {
		return err
	}
	summary, err := configfile.Apply(scopedCtx, scoped, parsed, dryRun)
	if err != nil {
		return err
	}
	if !dryRun && (summary.Created > 0 || summary.Updated > 0) {
		if _, err := entity.New(pool).RecordChangeEvent(scopedCtx, entity.ChangeInput{
			Kind:  "config",
			Title: fmt.Sprintf("Applied %s to %s (%d created, %d updated)", filepath.Base(files[0]), resolvedProject, summary.Created, summary.Updated),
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
