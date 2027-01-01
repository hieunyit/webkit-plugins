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

// The group lookup is spelled once: the groups_public view runs core.plugin_may_read() on every reference.
func TestScopeGetSQLReadsGroupsPublicOnce(t *testing.T) {
	if n := strings.Count(scopeGetSQL, "groups_public"); n != 1 {
		t.Fatalf("groups_public appears %d times in the Get query, want 1:\n%s", n, scopeGetSQL)
	}
	if strings.Contains(scopeGetSQL, "cronhub.runners") || strings.Contains(groupsSQL, "cronhub.runners") {
		t.Fatal("a scope that only runners know (a deleted group) must not be listed or resolved")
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
//	both       a group that also has runners (the group name, in every env row)
//	group      a group without runners
//	selfnamed  a group whose name is its own id text, with a runner
//	historic   runners only, no group ever (a phantom scope): hidden
//	deleted    runners left behind after the group was deleted: hidden
//	reborn     a deleted group id that was created again afterwards (the group is live again)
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
		add("historic", id, "")

		id = uuid.New()
		group(id, fmt.Sprintf("gone-%d-%s", i, id))
		runners(id)
		if _, err := db.Exec(t.Context(), `DELETE FROM core.groups WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		add("deleted", id, "")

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

func (f *scopeFixture) provider() *cronhubGroupScopeProvider {
	p := &Plugin{}
	p.deps.DB = f.db
	return &cronhubGroupScopeProvider{p: p}
}

// Get against the real core_api.groups_public view pins the tricky scope kinds.
func TestScopeProviderGetSemanticsOnRealGroupsPublic(t *testing.T) {
	f := seedScopes(t, 3, 1)
	s := f.provider()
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
}

// The view's capability check is in the Get path: a webkit_plugin_* session without a grant reads no groups, so no
// group answers at all, whether it has runners or not (the lookup goes through the view, not around it).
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
	privileged, ungranted := f.provider(), f.provider()
	ungranted.p.deps.DB = restricted

	if info, err := privileged.Get(ctx, both); err != nil || info.Name != f.want[both] {
		t.Fatalf("core session: Get(both) = %+v, %v, want the group name %q", info, err, f.want[both])
	}
	if info, err := ungranted.Get(ctx, both); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("ungranted plugin role: Get(group with runners) = %+v, %v, want ErrNotFound", info, err)
	}
	if _, err := ungranted.Get(ctx, groupOnly); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("ungranted plugin role: Get(group without runners) = %v, want ErrNotFound", err)
	}
}
