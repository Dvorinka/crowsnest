package testdb

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/migrations"
)

func TestMigrationRoundTrip(t *testing.T) {
	pool := Empty(t)
	p, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatalf("down to zero: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
