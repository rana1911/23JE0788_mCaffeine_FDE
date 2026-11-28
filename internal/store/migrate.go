package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Arbitrary constant key for pg_advisory_xact_lock so that two instances
// starting at once cannot apply migrations concurrently.
const migrationLockKey int64 = 7_412_300_001

// Migrate applies every embedded migrations/NNNN_name.sql that has not been
// applied yet, in filename order, inside a single transaction. Migrations are
// forward-only; an applied file must never be edited.
func (db *DB) Migrate(ctx context.Context) (applied []string, err error) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLockKey); err != nil {
			return fmt.Errorf("acquire migration lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			CREATE SCHEMA IF NOT EXISTS app;
			CREATE TABLE IF NOT EXISTS app.schema_migrations (
				version    text        PRIMARY KEY,
				applied_at timestamptz NOT NULL DEFAULT now()
			);
			ALTER TABLE app.schema_migrations ENABLE ROW LEVEL SECURITY;`); err != nil {
			return fmt.Errorf("create schema_migrations: %w", err)
		}

		done := map[string]bool{}
		rows, err := tx.Query(ctx, "SELECT version FROM app.schema_migrations")
		if err != nil {
			return err
		}
		versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, v := range versions {
			done[v] = true
		}

		for _, name := range names {
			version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
			if done[version] {
				continue
			}
			sql, err := migrationFiles.ReadFile(name)
			if err != nil {
				return err
			}
			// No arguments => simple protocol, which allows multi-statement SQL.
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("apply migration %s: %w", version, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO app.schema_migrations (version) VALUES ($1)", version); err != nil {
				return fmt.Errorf("record migration %s: %w", version, err)
			}
			applied = append(applied, version)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return applied, nil
}
