package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// workspaceAuthz models a user whose only role binding is a workspace (cronhub_group) scope: every permission is
// granted on that exact scope and nowhere else, and nothing is granted system-wide (nil scope).
type workspaceAuthz struct {
	module.Authz
	workspace uuid.UUID
	checks    int
}

func (a *workspaceAuthz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	a.checks++
	if scope != nil && scope.Module == "cronhub" && scope.Kind == cronhubScopeKind && scope.ID == a.workspace {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}

func (a *workspaceAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{IDs: []uuid.UUID{a.workspace}}, nil
}

type capturedRoute struct {
	method, path string
	handler      http.HandlerFunc
	spec         module.RouteSpec
}

type captureRouter struct {
	module.Router
	routes []capturedRoute
}

func (c *captureRouter) add(method, path string, h http.HandlerFunc, opts []module.RouteOption) {
	var spec module.RouteSpec
	for _, o := range opts {
		if o != nil {
			o(&spec)
		}
	}
	c.routes = append(c.routes, capturedRoute{method, path, h, spec})
}
func (c *captureRouter) GET(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	c.add(http.MethodGet, path, h, opts)
}
func (c *captureRouter) POST(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	c.add(http.MethodPost, path, h, opts)
}
func (c *captureRouter) PATCH(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	c.add(http.MethodPatch, path, h, opts)
}

// A workspace-bound role must be admitted by the router on every human route: the route declares AnyScope of the
// plugin's scope kind (a system-wide Require alone would answer 403 before the handler runs), and exactly one permission.
func TestEveryHumanRouteAdmitsWorkspaceBoundRoles(t *testing.T) {
	router := &captureRouter{}
	(&Plugin{}).Routes(router)
	human := 0
	for _, route := range router.routes {
		if route.spec.Machine {
			if route.spec.Perms[0] != "cronhub:runner" {
				t.Errorf("%s %s: machine route must need cronhub:runner", route.method, route.path)
			}
			continue
		}
		if route.spec.Public { // the anonymous downloads of the one-line install: no role, no workspace
			continue
		}
		human++
		if route.spec.AnyScopeKind != "cronhub."+cronhubScopeKind || route.spec.ScopeFn != nil {
			t.Errorf("%s %s: a workspace-bound role is refused by the router (AnyScopeKind=%q)", route.method, route.path, route.spec.AnyScopeKind)
		}
	}
	if human < 20 {
		t.Fatalf("only %d human routes registered", human)
	}
}

// Every human GET handler authorizes against the exact workspace named by scope_id: the workspace-bound user is let
// through (never 403) and another workspace is a 403, with no system-wide fallback.
func TestReadHandlersAuthorizeOnTheExactWorkspace(t *testing.T) {
	workspace, other := uuid.New(), uuid.New()
	router := &captureRouter{}
	(&Plugin{}).Routes(router)
	tested := 0
	for _, route := range router.routes {
		if route.spec.Machine || route.spec.Public || route.method != http.MethodGet || route.path == "/cronhub/status" || route.path == "/cronhub/scopes" {
			continue
		}
		tested++
		for _, tc := range []struct {
			name  string
			scope uuid.UUID
			deny  bool
		}{{"own workspace", workspace, false}, {"other workspace", other, true}} {
			t.Run(route.path+" "+tc.name, func(t *testing.T) {
				authz := &workspaceAuthz{workspace: workspace}
				p := &Plugin{deps: module.Deps{Authz: authz}}
				bound := &captureRouter{}
				p.Routes(bound) // handlers are bound to the plugin that carries the authz
				var handler http.HandlerFunc
				for _, rr := range bound.routes {
					if rr.method == route.method && rr.path == route.path {
						handler = rr.handler
					}
				}
				req := httptest.NewRequest(route.method, "/?scope_id="+tc.scope.String(), nil)
				for _, name := range []string{"id", "revision"} {
					req.SetPathValue(name, uuid.NewString())
				}
				rec := httptest.NewRecorder()
				func() {
					defer func() { _ = recover() }() // a handler past authorization may touch the absent database
					handler(rec, req)
				}()
				if tc.deny && rec.Code != http.StatusForbidden {
					t.Fatalf("status = %d, want 403 for a workspace the role is not bound to", rec.Code)
				}
				if !tc.deny && rec.Code == http.StatusForbidden {
					t.Fatalf("workspace-bound role refused on its own workspace: %s", rec.Body.String())
				}
				if authz.checks == 0 && tc.deny {
					t.Fatal("handler answered without an authorization check")
				}
			})
		}
	}
	if tested < 10 {
		t.Fatalf("only %d read routes exercised", tested)
	}
}
