package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"

	"github.com/efangly/smtrack-backend/migrations"
)

const versionTable = "goose_db_version"

// Migrate brings the schema up to date and returns the names of the files it
// applied. A database Prisma migrated is adopted first: whatever Prisma
// finished is recorded as applied and not run again.
func Migrate(ctx context.Context, databaseURL string) ([]string, error) {
	db, err := openSQL(databaseURL)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if err := adoptPrisma(ctx, db); err != nil {
		return nil, fmt.Errorf("adopt prisma migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS,
		goose.WithAllowOutofOrder(true))
	if err != nil {
		return nil, err
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	applied := make([]string, 0, len(results))
	for _, r := range results {
		applied = append(applied, r.Source.Path)
	}
	return applied, nil
}

// adoptPrisma runs on every migrate, not only the first: until cutover the
// Prisma Job may still apply a migration before this one sees it.
func adoptPrisma(ctx context.Context, db *sql.DB) error {
	var present bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('_prisma_migrations') IS NOT NULL`).Scan(&present); err != nil {
		return err
	}
	if !present {
		return nil
	}

	finished := map[string]bool{}
	rows, err := db.QueryContext(ctx,
		`SELECT migration_name FROM _prisma_migrations WHERE finished_at IS NOT NULL AND rolled_back_at IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		finished[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	store, err := goosedb.NewStore(goosedb.DialectPostgres, versionTable)
	if err != nil {
		return err
	}
	var hasTable bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, versionTable).Scan(&hasTable); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	recorded := map[int64]bool{}
	if !hasTable {
		if err := store.CreateVersionTable(ctx, tx); err != nil {
			return err
		}
		// goose expects its version 0 row.
		if err := store.Insert(ctx, tx, goosedb.InsertRequest{Version: 0}); err != nil {
			return err
		}
	} else {
		list, err := store.ListMigrations(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range list {
			recorded[m.Version] = true
		}
	}

	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	for _, file := range files {
		name := strings.TrimSuffix(file, ".sql")
		prefix, _, _ := strings.Cut(name, "_")
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			return fmt.Errorf("migration %s has no version prefix", file)
		}
		if finished[name] && !recorded[version] {
			if err := store.Insert(ctx, tx, goosedb.InsertRequest{Version: version}); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
