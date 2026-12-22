package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/configfile"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/migrations"
)

func applyConfig(ctx context.Context, args []string, pool *pgxpool.Pool, getenv func(string) string, stdout io.Writer) error {
	dryRun := false
	files := []string{}
	for _, arg := range args {
		if arg == "--dry-run" {
			dryRun = true
			continue
		}
		files = append(files, arg)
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
	summary, err := configfile.Apply(ctx, store.New(pool), parsed, dryRun)
	if err != nil {
		return err
	}
	if !dryRun && (summary.Created > 0 || summary.Updated > 0) {
		_, _ = entity.New(pool).RecordChangeEvent(store.WithProject(ctx, store.DefaultProjectID), entity.ChangeInput{
			Kind:  "config",
			Title: fmt.Sprintf("Applied %s (%d created, %d updated)", filepath.Base(files[0]), summary.Created, summary.Updated),
		})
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
