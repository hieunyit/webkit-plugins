package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

type scopeSetAuthz struct {
	module.Authz
	set module.ScopeSet
	err error
}

func (a scopeSetAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return a.set, a.err
}

func TestListScopesIsLimitedToTheCallersWorkspaces(t *testing.T) {
	dsn := testdb.Reset(t)
	testdb.Seed(t, dsn)
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	insertGroup(t, db, uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"), "alpha")
	insertGroup(t, db, uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"), "beta")
	a1 := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1")
	list := func(authz module.Authz, query string) (int, map[string]any) {
		t.Helper()
		p := &Plugin{deps: module.Deps{Authz: authz, DB: db}}
		w := httptest.NewRecorder()
		p.listScopes(w, httptest.NewRequest(http.MethodGet, "/cronhub/scopes"+query, nil))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	ids := func(body map[string]any) []string {
		var out []string
		for _, it := range body["items"].([]any) {
			out = append(out, it.(map[string]any)["id"].(string))
		}
		return out
	}

	code, body := list(scopeSetAuthz{set: module.ScopeSet{IDs: []uuid.UUID{a1}}}, "")
	if got := ids(body); code != 200 || len(got) != 1 || got[0] != a1.String() || body["has_more"] != false {
		t.Fatalf("workspace-bound role: %d %v", code, body)
	}
	code, body = list(scopeSetAuthz{set: module.ScopeSet{All: true}}, "")
	if code != 200 || len(ids(body)) != 2 {
		t.Fatalf("system-wide role must see every workspace: %d %v", code, body)
	}
	if code, body = list(scopeSetAuthz{set: module.ScopeSet{All: true}}, "?page_size=1"); code != 200 || len(ids(body)) != 1 || body["has_more"] != true {
		t.Fatalf("page_size=1 must cut the list and say so: %d %v", code, body)
	}
	if code, body = list(scopeSetAuthz{set: module.ScopeSet{All: true}}, "?q=aaaaa"); code != 200 || len(ids(body)) != 1 {
		t.Fatalf("q narrows: %d %v", code, body)
	}
	if code, _ = list(scopeSetAuthz{}, ""); code != http.StatusForbidden {
		t.Fatalf("no permission on any workspace = %d, want 403", code)
	}
	for _, q := range []string{"?page_size=0", "?page_size=101", "?page_size=x"} {
		if code, _ = list(scopeSetAuthz{set: module.ScopeSet{All: true}}, q); code != http.StatusUnprocessableEntity {
			t.Fatalf("%s = %d, want 422", q, code)
		}
	}
	if code, _ = list(scopeSetAuthz{err: context.DeadlineExceeded}, ""); code != http.StatusServiceUnavailable {
		t.Fatalf("authz failure = %d, want 503", code)
	}
}
