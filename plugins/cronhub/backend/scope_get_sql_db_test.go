package backend

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// legacyScopeGetSQL is the Get query before the groups_public guard was shared: the NOT EXISTS read the view a second
// time. It is kept verbatim as the reference for the equivalence check below.
const legacyScopeGetSQL = `SELECT id,name FROM (SELECT id,name FROM core_api.groups_public WHERE id=$1 UNION ALL ` +
	`SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE scope_id=$1 ` +
	`AND NOT EXISTS (SELECT FROM core_api.groups_public g WHERE g.id=$1)) groups LIMIT 1`

const legacyScopeGetRunnersOnlySQL = `SELECT id,name FROM (SELECT scope_id AS id,scope_id::text AS name FROM cronhub.runners WHERE scope_id=$1) groups LIMIT 1`

// The point of the rewrite: the group lookup (and with it the view's core.plugin_may_read() check) is spelled once.
func TestScopeGetSQLReadsGroupsPublicOnce(t *testing.T) {
	if n := strings.Count(scopeGetSQL(true), "groups_public"); n != 1 {
		t.Fatalf("groups_public appears %d times in the Get query, want 1:\n%s", n, scopeGetSQL(true))
	}
	if strings.Contains(scopeGetSQL(false), "groups_public") {
		t.Fatalf("the runners-only Get query must not read groups_public:\n%s", scopeGetSQL(false))
	}
	if n := strings.Count(legacyScopeGetSQL, "groups_public"); n != 2 {
		t.Fatalf("reference query changed: %d groups_public reads", n)
	}
}

type scopeFixture struct {
	db *pgxpool.Pool
	// want is the scope name Get must answer, "" when the id must be not found.
	want map[uuid.UUID]string
	kind map[uuid.UUID]string
	ids  []uuid.UUID
}

// seedScopes builds, through the real core_api.groups_public view (core.groups), one scope of every kind Get meets:
//
//	both       a group that also has runners (the group name wins, in every env row)
//	group      a group without runners
//	selfnamed  a group whose name is its own id text, with a runner
//	historic   runners only, no group ever (a phantom scope)
//	deleted    runners left behind after the group was deleted (answers with the id as name, like historic)
//	reborn     a deleted group id that was created again afterwards (the group wins again)
//	unknown    in neither place
func seedScopes(t *testing.T, perKind int, seed int64) *scopeFixture {
	t.Helper()
	dsn := testdb.Reset(t)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	f := &scopeFixture{db: db, want: map[uuid.UUID]string{}, kind: map[uuid.UUID]string{}}
	rng := rand.New(rand.NewSource(seed))
	var groupIDs []uuid.UUID
	t.Cleanup(func() { // t.Context() is already cancelled here
		if _, err := db.Exec(context.Background(), `DELETE FROM core.groups WHERE id = ANY($1)`, groupIDs); err != nil {
			t.Errorf("cleanup core.groups: %v", err)
		}
		if _, err := db.Exec(context.Background(), `DELETE FROM cronhub.runners`); err != nil {
			t.Errorf("cleanup cronhub.runners: %v", err)
		}
	})
	runners := func(id uuid.UUID) {
		for i, n := 0, 1+rng.Intn(3); i < n; i++ { // several env rows of one scope: duplicates must not change the answer
			if _, err := db.Exec(t.Context(), `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES(gen_random_uuid(),$1,$2,$3)`,
				id, fmt.Sprintf("r%d", i), fmt.Sprintf("env%d", i)); err != nil {
				t.Fatal(err)
			}
		}
	}
	group := func(id uuid.UUID, name string) {
		groupIDs = append(groupIDs, id)
		if _, err := db.Exec(t.Context(), `INSERT INTO core.groups(id,name) VALUES($1,$2)`, id, name); err != nil {
			t.Fatal(err)
		}
	}
	add := func(kind string, id uuid.UUID, want string) {
		f.want[id], f.kind[id] = want, kind
		f.ids = append(f.ids, id)
	}
	for i := 0; i < perKind; i++ {
		id := uuid.New()
		group(id, fmt.Sprintf("both-%d-%s", i, id))
		runners(id)
		add("both", id, fmt.Sprintf("both-%d-%s", i, id))

		id = uuid.New()
		group(id, fmt.Sprintf("group-%d-%s", i, id))
		add("group", id, fmt.Sprintf("group-%d-%s", i, id))

		id = uuid.New()
		group(id, id.String())
		runners(id)
		add("selfnamed", id, id.String())

		id = uuid.New()
		runners(id)
		add("historic", id, id.String())

		id = uuid.New()
		group(id, fmt.Sprintf("gone-%d-%s", i, id))
		runners(id)
		if _, err := db.Exec(t.Context(), `DELETE FROM core.groups WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		add("deleted", id, id.String())

		id = uuid.New()
		group(id, fmt.Sprintf("tmp-%d-%s", i, id))
		runners(id)
		if _, err := db.Exec(t.Context(), `DELETE FROM core.groups WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `INSERT INTO core.groups(id,name) VALUES($1,$2)`, id, fmt.Sprintf("reborn-%d-%s", i, id)); err != nil {
			t.Fatal(err)
		}
		add("reborn", id, fmt.Sprintf("reborn-%d-%s", i, id))

		id = uuid.New()
		add("unknown", id, "")
	}
	rng.Shuffle(len(f.ids), func(i, j int) { f.ids[i], f.ids[j] = f.ids[j], f.ids[i] })
	return f
}

func (f *scopeFixture) provider(withGroups bool) *cronhubGroupScopeProvider {
	p := &Plugin{}
	p.deps.DB = f.db
	p.deps.Capabilities = module.NewCapabilitySet(func(name string) bool { return withGroups && name == module.CapGroupsPublic })
	return &cronhubGroupScopeProvider{p: p}
}

// Get against the real core_api.groups_public view pins the tricky scope kinds.
func TestScopeProviderGetSemanticsOnRealGroupsPublic(t *testing.T) {
	f := seedScopes(t, 3, 1)
	s := f.provider(true)
	for _, id := range f.ids {
		info, err := s.Get(t.Context(), id)
		if f.want[id] == "" {
			if !errors.Is(err, module.ErrNotFound) {
				t.Fatalf("Get(%s %s) = %+v, %v, want ErrNotFound", f.kind[id], id, info, err)
			}
			continue
		}
		if err != nil || info.ID != id || info.Name != f.want[id] {
			t.Fatalf("Get(%s %s) = %+v, %v, want name %q", f.kind[id], id, info, err, f.want[id])
		}
	}

	// Without the groups_public capability only the runners answer, with the id as name, group or not.
	s = f.provider(false)
	for _, id := range f.ids {
		info, err := s.Get(t.Context(), id)
		switch f.kind[id] {
		case "group", "unknown":
			if !errors.Is(err, module.ErrNotFound) {
				t.Fatalf("no capability: Get(%s %s) = %+v, %v, want ErrNotFound", f.kind[id], id, info, err)
			}
		default:
			if err != nil || info.ID != id || info.Name != id.String() {
				t.Fatalf("no capability: Get(%s %s) = %+v, %v, want the id as name", f.kind[id], id, info, err)
			}
		}
	}
}

// Old and new SQL answer the same row (or no row) for every id of a seeded set covering every scope kind.
func TestScopeGetSQLEquivalentToLegacy(t *testing.T) {
	f := seedScopes(t, 40, 20261225)
	type row struct {
		found bool
		id    uuid.UUID
		name  string
	}
	run := func(sql string, id uuid.UUID) row {
		var r row
		err := f.db.QueryRow(t.Context(), sql, id).Scan(&r.id, &r.name)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("%s: %v", sql, err)
		}
		r.found = err == nil
		return r
	}
	kinds := map[string]int{}
	for _, id := range f.ids {
		kinds[f.kind[id]]++
		if old, nw := run(legacyScopeGetSQL, id), run(scopeGetSQL(true), id); old != nw {
			t.Fatalf("%s %s: legacy %+v, new %+v", f.kind[id], id, old, nw)
		}
		if old, nw := run(legacyScopeGetRunnersOnlySQL, id), run(scopeGetSQL(false), id); old != nw {
			t.Fatalf("runners only, %s %s: legacy %+v, new %+v", f.kind[id], id, old, nw)
		}
	}
	if len(kinds) != 7 || len(f.ids) != 7*40 {
		t.Fatalf("seed does not cover every kind: %v", kinds)
	}
}

// The view's capability check is in the Get path: a webkit_plugin_* session without a grant reads no groups, so a group
// id falls through to the runners branch and answers with the id as its name. (The group lookup is the CTE, so this also
// proves the shared lookup still goes through the view and not around it.)
func TestScopeProviderGetHonoursGroupsPublicCapability(t *testing.T) {
	f := seedScopes(t, 1, 7)
	const role = "webkit_plugin_scopetest_nogrant"
	ctx := context.Background()
	for _, q := range []string{
		`DROP ROLE IF EXISTS ` + role,
		`CREATE ROLE ` + role + ` NOLOGIN`,
		`GRANT USAGE ON SCHEMA cronhub, core_api TO ` + role,
		`GRANT SELECT ON cronhub.runners TO ` + role,
		`GRANT SELECT ON core_api.groups_public TO ` + role,
	} {
		if _, err := f.db.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() {
		for _, q := range []string{`REVOKE ALL ON cronhub.runners, core_api.groups_public FROM ` + role,
			`REVOKE ALL ON SCHEMA cronhub, core_api FROM ` + role, `DROP ROLE ` + role} {
			if _, err := f.db.Exec(ctx, q); err != nil {
				t.Errorf("cleanup %s: %v", q, err)
			}
		}
	})
	cfg, err := pgxpool.ParseConfig(os.Getenv("WEBKIT_TEST_DB"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `SET SESSION AUTHORIZATION `+role)
		return err
	}
	restricted, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restricted.Close)

	var whoami string
	if err := restricted.QueryRow(ctx, `SELECT session_user`).Scan(&whoami); err != nil || whoami != role {
		t.Fatalf("session_user = %q, %v, want %q", whoami, err, role)
	}
	var both, groupOnly uuid.UUID
	for id, kind := range f.kind {
		switch kind {
		case "both":
			both = id
		case "group":
			groupOnly = id
		}
	}
	privileged, ungranted := f.provider(true), f.provider(true)
	ungranted.p.deps.DB = restricted

	if info, err := privileged.Get(ctx, both); err != nil || info.Name != f.want[both] {
		t.Fatalf("core session: Get(both) = %+v, %v, want the group name %q", info, err, f.want[both])
	}
	if info, err := ungranted.Get(ctx, both); err != nil || info.Name != both.String() {
		t.Fatalf("ungranted plugin role: Get(group with runners) = %+v, %v, want the id %q as name", info, err, both)
	}
	if _, err := ungranted.Get(ctx, groupOnly); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("ungranted plugin role: Get(group without runners) = %v, want ErrNotFound", err)
	}
}
