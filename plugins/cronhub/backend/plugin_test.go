package backend_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
	"github.com/hieunyit/webkit/go/module"
)

type registeredRoute struct {
	method  string
	path    string
	handler http.HandlerFunc
	spec    module.RouteSpec
}

type stubRouter struct {
	module.Router
	routes []registeredRoute
}

func (s *stubRouter) GET(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	s.add(http.MethodGet, path, h, opts...)
}
func (s *stubRouter) POST(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	s.add(http.MethodPost, path, h, opts...)
}
func (s *stubRouter) PATCH(path string, h http.HandlerFunc, opts ...module.RouteOption) {
	s.add(http.MethodPatch, path, h, opts...)
}
func (s *stubRouter) add(method, path string, h http.HandlerFunc, opts ...module.RouteOption) {
	var spec module.RouteSpec
	for _, opt := range opts {
		if opt != nil {
			opt(&spec)
		}
	}
	s.routes = append(s.routes, registeredRoute{
		method:  method,
		path:    path,
		handler: h,
		spec:    spec,
	})
}

func TestManifestAndMetadata(t *testing.T) {
	p := backend.New()
	if p.Name() != "cronhub" {
		t.Fatalf("expected plugin name cronhub, got %q", p.Name())
	}

	manifest, err := module.ParseManifest(p.Manifest())
	if err != nil {
		t.Fatalf("ParseManifest failed: %v", err)
	}
	if manifest.ID != "cronhub" {
		t.Fatalf("expected manifest ID cronhub, got %q", manifest.ID)
	}

	perms := p.Permissions()
	if len(perms) != len(manifest.Capabilities.Permissions) || perms[0].Code != "cronhub:read" {
		t.Fatalf("unexpected permissions: %+v", perms)
	}
	if got := manifest.Capabilities.Datasets; !slices.Equal(got, []string{"cronhub.execution_daily", "cronhub.runner_health"}) {
		t.Fatalf("unexpected datasets capability: %v", got)
	}
	if got := manifest.Capabilities.DatasetsRead; !slices.Equal(got, manifest.Capabilities.Datasets) {
		t.Fatalf("expected read access to own datasets only, got %v", got)
	}
	if got := manifest.Capabilities.MCPTools; !slices.Equal(got, []string{"cronhub.list_failing_runs", "cronhub.list_offline_runners", "cronhub.list_incidents", "cronhub.get_incident", "cronhub.list_scripts", "cronhub.get_revision_summary"}) {
		t.Fatalf("unexpected MCP capability: %v", got)
	}

	entries, err := fs.ReadDir(p.Migrations(), ".")
	if err != nil {
		t.Fatalf("ReadDir migrations failed: %v", err)
	}
	if len(entries) < 1 || entries[0].Name() != "00001_create_runners.sql" {
		t.Fatalf("unexpected migration files: %+v", entries)
	}
}

func TestStatusRoute(t *testing.T) {
	p := backend.New()
	router := &stubRouter{}
	p.Routes(router)

	if len(router.routes) < 2 {
		t.Fatalf("expected 2 registered route, got %d", len(router.routes))
	}

	observations := router.routes[1]
	if observations.path != "/cronhub/observations" || observations.spec.AnyScopeKind != "cronhub.cronhub_group" {
		t.Fatalf("observations route does not use the qualified group scope: %#v", observations.spec)
	}

	route := router.routes[0]
	if route.method != http.MethodGet {
		t.Fatalf("expected GET method, got %s", route.method)
	}
	if route.path != "/cronhub/status" {
		t.Fatalf("expected path /cronhub/status, got %s", route.path)
	}
	if !slices.Contains(route.spec.Perms, "cronhub:read") {
		t.Fatalf("expected route perms to contain cronhub:read, got %+v", route.spec.Perms)
	}

	req := httptest.NewRequest(http.MethodGet, "/cronhub/status", nil)
	rec := httptest.NewRecorder()
	route.handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected Content-Type application/json, got %q", ct)
	}

	var body struct {
		Plugin   string `json:"plugin"`
		Status   string `json:"status"`
		ReadOnly bool   `json:"read_only"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode JSON response: %v", err)
	}
	if body.Plugin != "cronhub" || body.Status != "ok" || !body.ReadOnly {
		t.Fatalf("unexpected status payload: %+v", body)
	}
}
