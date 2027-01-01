package backend

import (
	"context"
	"errors"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestScopeDatabase(t *testing.T) {
	dsn := testdb.Reset(t)
	testdb.Seed(t, dsn)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	insertGroup(t, pool, uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"), "alpha")
	insertGroup(t, pool, uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"), "beta")
	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool}); err != nil {
		t.Fatal(err)
	}
	provider := p.Extensions().Scope[0]
	id1 := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1")
	got, err := provider.Get(ctx, id1)
	if err != nil || got.ID != id1 {
		t.Fatalf("Get(id1) = %v, %v", got, err)
	}
	if _, err := provider.Get(ctx, uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get(random) err = %v, want ErrNotFound", err)
	}
	for _, tc := range []struct {
		q     string
		limit int
		want  int
	}{
		{"", 10, 2},
		{"aaaaa", 10, 1},
		{"%", 10, 0},
		{"_", 10, 0},
		{"", 1, 1},
	} {
		list, err := provider.List(ctx, tc.q, tc.limit)
		if err != nil || len(list) != tc.want {
			t.Fatalf("List(%q, %d) = %d, %v; want %d", tc.q, tc.limit, len(list), err, tc.want)
		}
	}
}
