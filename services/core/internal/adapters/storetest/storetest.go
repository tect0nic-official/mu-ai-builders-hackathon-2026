// Package storetest is the test-only store matrix: every store-backed test can run against the
// in-memory store and, when TEST_DATABASE_URL is set, against a fresh, fully migrated Postgres
// database created just for that test (so parallel packages and tests never share state).
package storetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	neturl "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/postgres"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const (
	Mem = "memstore"
	PG  = "postgres"
)

const (
	migrateLock int64 = 7_250_139
	dbLock      int64 = 7_250_140
)

// Kinds lists the store kinds to exercise.
func Kinds() []string { return []string{Mem, PG} }

// ForEach runs fn once per store kind as a subtest. The Postgres leg skips when TEST_DATABASE_URL is unset.
func ForEach(t *testing.T, clock ports.Clock, fn func(t *testing.T, st ports.Store)) {
	t.Helper()
	for _, kind := range Kinds() {
		t.Run(kind, func(t *testing.T) { fn(t, New(t, kind, clock)) })
	}
}

// New returns a store of the given kind, or skips the test when Postgres is requested without a database.
func New(t *testing.T, kind string, clock ports.Clock) ports.Store {
	t.Helper()
	if kind != PG {
		return memstore.New(clock)
	}
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("postgres leg skipped: TEST_DATABASE_URL not set (point it at a throwaway Postgres to run it)")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	url := database(t, admin, base)
	st, err := postgres.Open(ctx, url, clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.Close()
		_, _ = admin.Exec(ctx, "SELECT pg_advisory_unlock_all()") // releases the database for the next test
		_ = admin.Close(ctx)
	})
	return st
}

// database returns the URL of this package's scratch database, emptied and re-seeded. It is cloned
// from the migrated template on first use and reused afterwards (a clone per test costs seconds);
// a session advisory lock held on admin until cleanup keeps concurrent test runs from sharing it.
func database(t *testing.T, admin *pgx.Conn, base string) string {
	t.Helper()
	ctx := context.Background()
	tpl := template(t, admin, base)
	wd, _ := os.Getwd()
	sum := sha256.Sum256([]byte(wd))
	name := "storetest_" + hex.EncodeToString(sum[:])[:10]
	// first free slot: a test may hold several stores at once, and other test processes may be running
	slot := 0
	for ; ; slot++ {
		var got bool
		if err := admin.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", dbLock+int64(slot)).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got {
			break
		}
	}
	name = fmt.Sprintf("%s_%d", name, slot)
	var exists bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+tpl); err != nil {
			t.Fatal(err)
		}
	}
	u, err := neturl.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	c, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	rows, err := c.Query(ctx, "SELECT quote_ident(tablename) FROM pg_tables WHERE schemaname='public' AND tablename <> 'schema_migrations'")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	if len(tables) > 0 {
		if _, err := c.Exec(ctx, "TRUNCATE "+strings.Join(tables, ",")+" RESTART IDENTITY CASCADE"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Exec(ctx, "INSERT INTO control (singleton) VALUES (true) ON CONFLICT DO NOTHING"); err != nil {
		t.Fatal(err)
	}
	return u.String()
}

func migrationsDir(t *testing.T) string {
	if d := os.Getenv("MIGRATIONS_DIR"); d != "" {
		return d
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for d := wd; ; d = filepath.Dir(d) {
		m := filepath.Join(d, "db", "postgres", "migrations")
		if _, err := os.Stat(m); err == nil {
			return m
		}
		if filepath.Dir(d) == d {
			t.Fatal("db/postgres/migrations not found above " + wd)
		}
	}
}

// template returns a migrated template database named after the migration contents, building it once
// (under an advisory lock, so parallel test packages agree) and reusing it for every later test.
func template(t *testing.T, admin *pgx.Conn, base string) string {
	t.Helper()
	ctx := context.Background()
	files, err := filepath.Glob(filepath.Join(migrationsDir(t), "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(filepath.Base(f)))
		h.Write(b)
	}
	name := "mu_storetest_tpl_" + hex.EncodeToString(h.Sum(nil))[:12]
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", migrateLock); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.Exec(ctx, "SELECT pg_advisory_unlock($1)", migrateLock) }()
	var exists bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		return name
	}
	tmp := name + "_build"
	_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+tmp+" WITH (FORCE)")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+tmp); err != nil {
		t.Fatal(err)
	}
	u, err := neturl.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + tmp
	c, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if _, err := c.Exec(ctx, string(b)); err != nil {
			_ = c.Close(ctx)
			t.Fatalf("migration %s: %v", filepath.Base(f), err)
		}
	}
	_ = c.Close(ctx)
	// publish atomically: the template name only exists once fully migrated
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+tmp+" RENAME TO "+name); err != nil {
		t.Fatal(err)
	}
	return name
}
