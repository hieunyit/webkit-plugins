package backend

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// insertGroup creates a live IAM group (core.groups, read through core_api.groups_public) and removes it at the end of
// the test. A deleted group is a DELETE of the same row, which is all the core does before it publishes scope.deleted.
func insertGroup(t *testing.T, db *pgxpool.Pool, id uuid.UUID, name string) {
	t.Helper()
	if _, err := db.Exec(t.Context(), `INSERT INTO core.groups(id,name) VALUES($1,$2)`, id, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // the test's pool may be closed already (defer db.Close()), and t.Context() is cancelled
		ctx := context.Background()
		c, err := pgx.Connect(ctx, os.Getenv("WEBKIT_TEST_DB"))
		if err != nil {
			t.Errorf("cleanup core.groups: %v", err)
			return
		}
		defer c.Close(ctx)
		if _, err := c.Exec(ctx, `DELETE FROM core.groups WHERE id=$1`, id); err != nil {
			t.Errorf("cleanup core.groups: %v", err)
		}
	})
}

func deleteGroup(t *testing.T, db *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	if _, err := db.Exec(t.Context(), `DELETE FROM core.groups WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
}
