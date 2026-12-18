package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Apply executes embedded SQL migrations once, recording each successful
// migration in the same transaction as its schema changes.
func Apply(ctx context.Context, db *sql.DB) error {
	var historyExists, accountsExist bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&historyExists); err != nil {
		return fmt.Errorf("check migration history table: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('accounts') IS NOT NULL`).Scan(&accountsExist); err != nil {
		return fmt.Errorf("check existing account schema: %w", err)
	}
	if accountsExist && !historyExists {
		return fmt.Errorf("accounts table exists without migration history; refusing to replay migrations over an existing schema")
	}
	if historyExists && accountsExist {
		var applied int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
			return fmt.Errorf("check existing migration records: %w", err)
		}
		if applied == 0 {
			return fmt.Errorf("accounts table exists but migration history is empty; refusing to replay migrations over an existing schema")
		}
	}

	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("create migration history: %w", err)
	}

	files, err := fs.Glob(Files, "*.sql")
	if err != nil {
		return fmt.Errorf("list embedded migrations: %w", err)
	}
	sort.Strings(files)
	for _, file := range files {
		version := strings.TrimSuffix(file, ".sql")
		var applied bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM schema_migrations WHERE version = $1
		)`, version).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		if applied {
			continue
		}
		script, err := Files.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %s: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", version, err)
		}
	}
	return nil
}
