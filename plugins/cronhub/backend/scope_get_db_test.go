package backend

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Get is a keyed lookup (the host calls it for every authorization check): it finds a scope that only runners know,
// refuses an unknown id, and does not read the other scopes' rows.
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
	p := &Plugin{}
	p.deps.DB = db
	s := &cronhubGroupScopeProvider{p: p}
	info, err := s.Get(t.Context(), known)
	if err != nil || info.ID != known || info.Name != known.String() {
		t.Fatalf("Get(known) = %+v, %v", info, err)
	}
	if _, err := s.Get(t.Context(), uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get(unknown) = %v, want ErrNotFound", err)
	}
}

// With groups_public the group wins over the runner rows of the same id (its name is the group name, not the id), a
// group without runners is found, a runner-only scope still resolves, and an id in neither is not found. Get stays
// keyed here too: another group's row and another scope's runner never leak into the answer. (The plan of the inline
// query is not asserted: the SQL is not exposed, and the 4 ms vs keyed difference was measured in the load run.)
func TestScopeProviderGetPrefersTheGroupWithGroupsPublic(t *testing.T) {
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(t.Context(), `CREATE SCHEMA IF NOT EXISTS core_api`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), `CREATE TABLE core_api.groups_public(id uuid PRIMARY KEY, name text NOT NULL)`); err != nil {
		t.Skipf("core_api.groups_public already exists in this database, not replacing it: %v", err)
	}
	defer db.Exec(t.Context(), `DROP TABLE core_api.groups_public`)

	both, groupOnly, runnerOnly, otherGroup := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for id, name := range map[uuid.UUID]string{both: "Payments", groupOnly: "Platform", otherGroup: "Other"} {
		if _, err := db.Exec(t.Context(), `INSERT INTO core_api.groups_public(id,name) VALUES($1,$2)`, id, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, sc := range []uuid.UUID{both, runnerOnly, otherGroup} {
		if _, err := db.Exec(t.Context(), `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES(gen_random_uuid(),$1,'r','test')`, sc); err != nil {
			t.Fatal(err)
		}
	}
	defer db.Exec(t.Context(), `DELETE FROM cronhub.runners WHERE scope_id IN($1,$2,$3)`, both, runnerOnly, otherGroup)

	p := &Plugin{}
	p.deps.DB = db
	p.deps.Capabilities = module.NewCapabilitySet(func(name string) bool { return name == module.CapGroupsPublic })
	s := &cronhubGroupScopeProvider{p: p}
	for _, tc := range []struct {
		id   uuid.UUID
		name string
	}{{both, "Payments"}, {groupOnly, "Platform"}, {otherGroup, "Other"}, {runnerOnly, runnerOnly.String()}} {
		info, err := s.Get(t.Context(), tc.id)
		if err != nil || info.ID != tc.id || info.Name != tc.name {
			t.Fatalf("Get(%s) = %+v, %v, want name %q", tc.id, info, err, tc.name)
		}
	}
	if _, err := s.Get(t.Context(), uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("Get(unknown) = %v, want ErrNotFound", err)
	}
}
