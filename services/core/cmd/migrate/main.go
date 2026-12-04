// Command migrate applies db/postgres/migrations/*.sql in order, recording versions in schema_migrations.
// Connects as the owner role: DATABASE_MIGRATE_URL, falling back to DATABASE_URL.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// baselineMax: migrations up to this version were applied by docker-entrypoint-initdb.d on
// databases that predate schema_migrations.
const baselineMax = "0003"

const lockKey int64 = 7_250_075

type migration struct{ version, sql string }

func main() {
	url := os.Getenv("DATABASE_MIGRATE_URL")
	if url == "" {
		url = os.Getenv("DATABASE_URL")
	}
	if url == "" {
		fmt.Fprintln(os.Stderr, "migrate: DATABASE_MIGRATE_URL or DATABASE_URL required")
		os.Exit(1)
	}
	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = "/migrations"
		if _, err := os.Stat(dir); err != nil {
			dir = "../../db/postgres/migrations"
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	applied, err := Run(ctx, url, dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	fmt.Printf("migrate: done, %d applied\n", len(applied))
}

func load(dir string) ([]migration, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := make([]migration, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		out = append(out, migration{strings.TrimSuffix(filepath.Base(f), ".sql"), string(b)})
	}
	return out, nil
}

func inTx(ctx context.Context, conn *pgx.Conn, fn func(pgx.Tx) error) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Run applies pending migrations and returns the versions it executed (baselined ones excluded).
func Run(ctx context.Context, url, dir string) ([]string, error) {
	migs, err := load(dir)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close(ctx) }()

	err = inTx(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		var n int
		var hasIncidents bool
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM schema_migrations),
			to_regclass('public.incidents') IS NOT NULL`).Scan(&n, &hasIncidents); err != nil {
			return err
		}
		if n == 0 && hasIncidents {
			for _, m := range migs {
				if strings.SplitN(m.version, "_", 2)[0] <= baselineMax {
					if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, m.version); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("init: %w", err)
	}

	var done []string
	for _, m := range migs {
		ran := false
		err := inTx(ctx, conn, func(tx pgx.Tx) error {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)`, m.version).Scan(&exists); err != nil || exists {
				return err
			}
			if _, err := tx.Exec(ctx, m.sql); err != nil {
				return err
			}
			ran = true
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, m.version)
			return err
		})
		if err != nil {
			return done, fmt.Errorf("%s: %w", m.version, err)
		}
		if ran {
			done = append(done, m.version)
			fmt.Println("applied", m.version)
		}
	}
	return done, nil
}
