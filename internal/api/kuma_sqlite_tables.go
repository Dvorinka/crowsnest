package api

import (
	"context"
	"database/sql"
	"fmt"
)

// kumaSQLiteTableExists checks a fixed Kuma table name in the read-only SQLite
// snapshot. Table names are never taken from request input.
func kumaSQLiteTableExists(ctx context.Context, db *sql.DB, table string) (bool, error) {
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = $1`, table).Scan(&exists); err != nil {
		return false, fmt.Errorf("inspect Kuma SQLite table %s: %w", table, err)
	}
	return exists > 0, nil
}

// kumaSQLiteTableColumns returns the column names for a fixed SQLite table.
// It is used to distinguish older, incompatible optional tables from a table
// that this importer can actually decode.
func kumaSQLiteTableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	// The table name comes only from the fixed decoder list.
	rows, err := db.QueryContext(ctx, `SELECT * FROM "`+table+`" LIMIT 0`)
	if err != nil {
		return nil, fmt.Errorf("inspect Kuma %s columns: %w", table, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("inspect Kuma %s columns: %w", table, err)
	}
	out := make(map[string]bool, len(columns))
	for _, column := range columns {
		out[column] = true
	}
	return out, rows.Err()
}

// readKumaSQLiteTable reads a fixed table into the same row representation used
// by the monitor importer. The limit keeps a malformed or oversized SQLite file
// from creating an unbounded import plan.
func readKumaSQLiteTable(ctx context.Context, db *sql.DB, table string, limit int) ([]map[string]any, error) {
	return readSQLiteTable(ctx, db, table, limit, "Kuma", true)
}

// readSQLiteTable is the shared read-only row reader. Kuma opts into its
// legacy column aliases; other importers retain their own schema verbatim.
func readSQLiteTable(ctx context.Context, db *sql.DB, table string, limit int, label string, normalize bool) ([]map[string]any, error) {
	// The table name comes only from the fixed decoder list above.
	rows, err := db.QueryContext(ctx, `SELECT * FROM "`+table+`"`)
	if err != nil {
		return nil, fmt.Errorf("read %s %s table: %w", label, table, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("read %s %s columns: %w", label, table, err)
	}
	list := []map[string]any{}
	for rows.Next() {
		if len(list) >= limit {
			return nil, fmt.Errorf("import at most %d rows from %s %s table", limit, label, table)
		}
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, fmt.Errorf("read %s %s row: %w", label, table, err)
		}
		row := make(map[string]any, len(columns))
		for i, column := range columns {
			value := values[i]
			if raw, ok := value.([]byte); ok {
				value = string(raw)
			}
			row[column] = value
		}
		if normalize {
			row = normalizeKumaSQLiteRow(row)
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s %s rows: %w", label, table, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close %s %s rows: %w", label, table, err)
	}
	return list, nil
}
