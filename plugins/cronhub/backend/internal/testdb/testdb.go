// Package testdb gives CronHub database tests a clean, self-contained schema.
//
// CI runs against an empty PostgreSQL and applies no migrations itself, so every
// DB test calls Reset (drop + re-migrate the cronhub schema through the Webkit
// testkit) and, when it needs the shared scopes, Seed. Packages run sequentially
// (-p 1), so resetting per test is safe and tests never see each other's rows.
package testdb

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/jackc/pgx/v5/pgxpool"
)

// stub satisfies module.Module for testkit.ResetModuleSchema using the on-disk migrations.
type stub struct{ module.Module }

func (stub) Name() string { return "cronhub" }

func (stub) Migrations() fs.FS {
	_, file, _, _ := runtime.Caller(0)
	return os.DirFS(filepath.Join(filepath.Dir(file), "..", "..", "migrations"))
}

// DSN returns WEBKIT_TEST_DB, skipping the test when it is unset.
func DSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	return dsn
}

// Reset drops and re-creates the cronhub schema from the plugin migrations and returns the DSN.
func Reset(t *testing.T) string {
	t.Helper()
	dsn := DSN(t)
	pool := testkit.ConnectDB(t)
	testkit.ResetModuleSchema(t, pool, stub{})
	return dsn
}

// Seed loads testdata/scopes.sql (scopes aaaaaaaa-...-a1 and bbbbbbbb-...-b2 with one runner each).
func Seed(t *testing.T, dsn string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	sql, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "scopes.sql"))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), string(sql)); err != nil {
		t.Fatal(err)
	}
}
