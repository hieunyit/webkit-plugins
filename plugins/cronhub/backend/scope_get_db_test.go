package backend

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Get is a keyed lookup (the host calls it for every authorization check): it finds a live group, refuses an id that
// only runners know and an unknown id.
func TestScopeProviderGetIsKeyed(t *testing.T) {
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	known, other := uuid.New(), uuid.New()
	for _, sc := range []uuid.UUID{known, other} {
		if _, err := db.Exec(t.Context(), `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES(gen_random_uuid(),$1,'r','test')`, sc); err != nil {
			t.Fatal(err)
		}
	}
	defer db.Exec(t.Context(), `DELETE FROM cronhub.runners WHERE scope_id IN($1,$2)`, known, other)
	insertGroup(t, db, known, "known-group")
	p := &Plugin{}
	p.deps.DB = db
	s := &cronhubGroupScopeProvider{p: p}
	info, err := s.Get(t.Context(), known)
	if err != nil || info.ID != known || info.Name != "known-group" {
		t.Fatalf("Get(known) = %+v, %v", info, err)
	}
	if _, err := s.Get(t.Context(), other); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get(runners only, no group) = %v, want ErrNotFound", err)
	}
	if _, err := s.Get(t.Context(), uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get(unknown) = %v, want ErrNotFound", err)
	}
}
