package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The runner list carries enrolled_by (the id, kept) and enrolled_by_name (core_api.users_public); a user that no longer
// exists, or a runner without an enrolling user, gives a null name.
func TestRunnerListCarriesTheEnrollingUsersName(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	scope, user, gone := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users(id,email,name) VALUES($1,$2,'Alice Admin')`, user, user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, user); err != nil {
			t.Errorf("cleanup core.users: %v", err)
		}
	})
	for name, by := range map[string]*uuid.UUID{"by-user": &user, "by-gone": &gone, "by-nobody": nil} {
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO cronhub.runners(id,scope_id,name,env) VALUES($1,$2,$3,'test')`, id, scope, name); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO cronhub.runner_bindings(runner_id,enrolled_by,generation) VALUES($1,$2,1)`, id, by); err != nil {
			t.Fatal(err)
		}
	}
	p := &Plugin{}
	if err := p.Init(ctx, module.Deps{DB: pool, Authz: &mockAuthz{}, Pages: pagination.NewKeysetCodec([]byte("0123456789abcdef0123456789abcdef"))}); err != nil {
		t.Fatal(err)
	}
	var handler http.HandlerFunc
	for _, spec := range listSpecs {
		if spec.path == "runners" {
			handler = p.listHandler(spec)
		}
	}
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodGet, "/?"+url.Values{"scope_id": {scope.String()}}.Encode(), nil))
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Items) != 3 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	for _, it := range page.Items {
		name, by := it["enrolled_by_name"], it["enrolled_by"]
		switch it["name"] {
		case "by-user":
			if name != "Alice Admin" || by != user.String() {
				t.Fatalf("by-user: name %v, id %v", name, by)
			}
		case "by-gone":
			if name != nil || by != gone.String() {
				t.Fatalf("by-gone: name %v, id %v (the id stays, the name is null)", name, by)
			}
		default:
			if name != nil || by != nil {
				t.Fatalf("by-nobody: name %v, id %v", name, by)
			}
		}
	}
}
