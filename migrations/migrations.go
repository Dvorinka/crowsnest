// Package migrations holds crowsnest's goose migrations, embedded in the binary.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var files embed.FS

var (
	schemaHashOnce sync.Once
	schemaHashVal  string
)

// SchemaHash returns a deterministic 12-hex-character digest of all embedded
// SQL migrations, used to key reusable test database templates.
func SchemaHash() string {
	schemaHashOnce.Do(func() {
		entries, err := fs.ReadDir(files, ".")
		if err != nil {
			panic(fmt.Sprintf("migrations: read embedded dir: %v", err))
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		h := sha256.New()
		for _, name := range names {
			h.Write([]byte(name))
			h.Write([]byte{0})
			data, err := fs.ReadFile(files, name)
			if err != nil {
				panic(fmt.Sprintf("migrations: read %s: %v", name, err))
			}
			h.Write(data)
			h.Write([]byte{0})
		}
		schemaHashVal = hex.EncodeToString(h.Sum(nil))[:12]
	})
	return schemaHashVal
}

// Provider runs the embedded migrations against pool. Close it when done;
// that releases its connections back to the pool, not the pool itself.
func Provider(pool *pgxpool.Pool) (*goose.Provider, error) {
	p, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), files)
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	return p, nil
}

// Pending reports whether the database is behind the binary.
func Pending(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	p, err := Provider(pool)
	if err != nil {
		return false, err
	}
	defer p.Close()
	return p.HasPending(ctx)
}
