// Package store is the only package that talks SQL to Postgres.
package store

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool *pgxpool.Pool
}

// Open creates a connection pool. It does not require the database to be
// reachable yet: connections are established lazily, so the server can start
// and report 503 from /health while the database is down.
func Open(ctx context.Context, databaseURL string) (*DB, error) {
	pcfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Do not wrap err: pgx parse errors can echo the connection string.
		return nil, fmt.Errorf("parse DATABASE_URL: invalid connection string")
	}
	pcfg.MaxConns = 10
	pcfg.MinConns = 0
	pcfg.MaxConnIdleTime = 5 * time.Minute
	pcfg.HealthCheckPeriod = 30 * time.Second
	pcfg.ConnConfig.ConnectTimeout = 5 * time.Second

	// Supabase's transaction pooler (port 6543) does not support prepared
	// statements; fall back to the simple protocol there. The session pooler
	// (port 5432) is the recommended connection for this app.
	if u, err := url.Parse(databaseURL); err == nil && u.Port() == "6543" {
		pcfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return &DB{Pool: pool}, nil
}

// Check runs SELECT 1 against the database.
func (db *DB) Check(ctx context.Context) error {
	var one int
	if err := db.Pool.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		return err
	}
	if one != 1 {
		return fmt.Errorf("unexpected SELECT 1 result: %d", one)
	}
	return nil
}

func (db *DB) Close() { db.Pool.Close() }
