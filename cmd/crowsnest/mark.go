package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func markCommand(ctx context.Context, args []string, pool *pgxpool.Pool, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "deploy" {
		return fmt.Errorf("usage: crowsnest mark deploy --version <v> [--title <t>] [--env <e>] [--project <id>]")
	}
	fs := flag.NewFlagSet("mark deploy", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	versionFlag := fs.String("version", "", "deployed version or commit SHA")
	titleFlag := fs.String("title", "", "change title")
	envFlag := fs.String("env", "production", "deployment environment")
	projectFlag := fs.String("project", store.DefaultProjectID, "target project id")
	entityFlag := fs.String("entity", "", "optional entity id")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	ver := strings.TrimSpace(*versionFlag)
	title := strings.TrimSpace(*titleFlag)
	if title == "" {
		if ver == "" {
			return errors.New("provide --version or --title")
		}
		title = "Deploy " + ver
	}
	_, scopeCtx, projectID, err := resolveProjectScope(ctx, pool, *projectFlag)
	if err != nil {
		return err
	}
	var entityID *string
	if eid := strings.TrimSpace(*entityFlag); eid != "" {
		entityID = &eid
	}
	now := time.Now().UTC()
	ce, err := entity.New(pool).RecordChangeEvent(scopeCtx, entity.ChangeInput{
		EntityID:    entityID,
		Kind:        "deploy",
		Title:       title,
		Version:     ver,
		Environment: strings.TrimSpace(*envFlag),
		OccurredAt:  &now,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "marked deploy %s (%s) in %s\n", ce.ID, ce.Title, projectID)
	return err
}
