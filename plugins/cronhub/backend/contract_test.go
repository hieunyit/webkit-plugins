package backend_test

import (
	"slices"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
	"github.com/hieunyit/webkit/go/module"
	"gopkg.in/yaml.v3"
)

func TestPluginContract(t *testing.T) {
	var p module.Plugin = backend.New()
	if p == nil {
		t.Fatal("backend.New() returned nil")
	}

	provider, ok := p.(module.OpenAPIProvider)
	if !ok {
		t.Fatalf("plugin %T does not implement module.OpenAPIProvider", p)
	}
	if len(provider.OpenAPI()) == 0 {
		t.Fatal("OpenAPI() returned empty bytes")
	}

	manifest, err := module.ParseManifest(p.Manifest())
	if err != nil {
		t.Fatalf("ParseManifest() error = %v", err)
	}
	if manifest.DefaultEnabled {
		t.Fatalf("DefaultEnabled = true, want false")
	}
	if got := manifest.EffectiveIsolation(); got != "isolated" {
		t.Fatalf("EffectiveIsolation() = %q, want %q", got, "isolated")
	}
	wantPermissions := []string{"cronhub:read"}
	if !slices.Equal(manifest.Capabilities.Permissions, wantPermissions) {
		t.Fatalf("Capabilities.Permissions = %v, want %v", manifest.Capabilities.Permissions, wantPermissions)
	}
}

// CH05 keeps CronHub read-only until the host can prove the session in the
// mutation transaction. Check what generated clients see alongside the router.
func TestReadOnlyOpenAPIAndRoutes(t *testing.T) {
	p := &backend.Plugin{}
	var spec struct {
		Permissions []string `yaml:"x-permissions"`
		Paths       map[string]map[string]struct {
			Permission string `yaml:"x-permission"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(p.OpenAPI(), &spec); err != nil {
		t.Fatal(err)
	}
	want := []string{"cronhub:read"}
	if !slices.Equal(spec.Permissions, want) {
		t.Fatalf("OpenAPI permissions = %v, want %v", spec.Permissions, want)
	}
	router := &stubRouter{}
	p.Routes(router)
	for _, route := range router.routes {
		if route.method != "GET" || route.spec.Public || route.spec.Authenticated || !slices.Equal(route.spec.Perms, want) {
			t.Errorf("expected protected read route for %s, got %+v", route.path, route.spec)
		}
		methods := spec.Paths[route.path]
		if len(methods) != 1 || methods["get"].Permission != "cronhub:read" {
			t.Errorf("expected only GET with cronhub:read for %s, got %v", route.path, methods)
		}
		delete(spec.Paths, route.path)
	}
	if len(spec.Paths) != 0 {
		t.Errorf("OpenAPI advertises unregistered paths %v", spec.Paths)
	}
}
