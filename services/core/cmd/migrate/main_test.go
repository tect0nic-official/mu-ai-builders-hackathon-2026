package main

import (
	"context"
	"fmt"
	neturl "net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func setup(t *testing.T, files map[string]string) (url, dir string, conn *pgx.Conn) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	// Isolated throwaway database so shared test schemas are never touched.
	name := fmt.Sprintf("migtest_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, _ := neturl.Parse(base)
	u.Path = "/" + name
	url = u.String()
	conn, err = pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close(ctx)
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	dir = t.TempDir()
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func versions(t *testing.T, c *pgx.Conn) []string {
	rows, err := c.Query(context.Background(), `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var v []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		v = append(v, s)
	}
	return v
}

var set = map[string]string{
	"0001_a.sql": `CREATE TABLE incidents (id text PRIMARY KEY);`,
	"0002_b.sql": `CREATE TABLE mt_a (id int);`,
	"0003_c.sql": `CREATE TABLE mt_b (id int);`,
	"0004_d.sql": `ALTER TABLE mt_b ADD COLUMN x int;`,
}

func TestFreshAndRerun(t *testing.T) {
	url, dir, c := setup(t, set)
	got, err := Run(context.Background(), url, dir)
	if err != nil || len(got) != 4 {
		t.Fatalf("fresh: %v %v", got, err)
	}
	got, err = Run(context.Background(), url, dir)
	if err != nil || len(got) != 0 {
		t.Fatalf("rerun should be no-op: %v %v", got, err)
	}
	if len(versions(t, c)) != 4 {
		t.Fatal("versions")
	}
}

func TestBaselineExistingDB(t *testing.T) {
	url, dir, c := setup(t, set)
	ctx := context.Background()
	if _, err := c.Exec(ctx, `CREATE TABLE incidents (id text PRIMARY KEY); CREATE TABLE mt_a (id int); CREATE TABLE mt_b (id int)`); err != nil {
		t.Fatal(err)
	}
	got, err := Run(ctx, url, dir)
	if err != nil || !reflect.DeepEqual(got, []string{"0004_d"}) {
		t.Fatalf("baseline: %v %v", got, err)
	}
}

func TestFailingMigrationRollsBack(t *testing.T) {
	bad := map[string]string{
		"0001_a.sql": `CREATE TABLE incidents (id text PRIMARY KEY);`,
		"0002_b.sql": `CREATE TABLE mt_a (id int); SELECT 1/0;`,
	}
	url, dir, c := setup(t, bad)
	got, err := Run(context.Background(), url, dir)
	if err == nil || !reflect.DeepEqual(got, []string{"0001_a"}) {
		t.Fatalf("expected failure after 0001: %v %v", got, err)
	}
	var ex bool
	if err := c.QueryRow(context.Background(), `SELECT to_regclass('mt_a') IS NOT NULL`).Scan(&ex); err != nil {
		t.Fatal(err)
	}
	if ex || !reflect.DeepEqual(versions(t, c), []string{"0001_a"}) {
		t.Fatal("failed migration was not rolled back")
	}
}
