package backend_test

import (
	"slices"
	"strings"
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
	for _, capability := range []string{"human_tx", "machine_tx", module.CapGroupsPublic} {
		if !manifest.Capabilities.Has(capability) {
			t.Errorf("manifest missing %s", capability)
		}
	}
	var wantPermissions []string
	for _, perm := range p.Permissions() {
		wantPermissions = append(wantPermissions, perm.Code)
	}
	if !slices.Equal(manifest.Capabilities.Permissions, wantPermissions) {
		t.Fatalf("Capabilities.Permissions = %v, want %v", manifest.Capabilities.Permissions, wantPermissions)
	}
}

func TestOpenAPIAndProtectedRoutes(t *testing.T) {
	p := &backend.Plugin{}
	var spec struct {
		Permissions []string `yaml:"x-permissions"`
		Paths       map[string]map[string]struct {
			Permission string `yaml:"x-permission"`
			Machine    bool   `yaml:"x-machine"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(p.OpenAPI(), &spec); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, perm := range p.Permissions() {
		want = append(want, perm.Code)
	}
	if !slices.Equal(spec.Permissions, want) {
		t.Fatalf("OpenAPI permissions = %v, want %v", spec.Permissions, want)
	}
	router := &stubRouter{}
	p.Routes(router)
	for _, route := range router.routes {
		if route.spec.Public || route.spec.Authenticated || len(route.spec.Perms) != 1 {
			t.Fatalf("unprotected route %s", route.path)
		}
		methods := spec.Paths[route.path]
		method := strings.ToLower(route.method)
		if methods[method].Permission != route.spec.Perms[0] {
			t.Errorf("%s %s permission differs", method, route.path)
		}
		if route.spec.Machine != (route.spec.Perms[0] == "cronhub:runner") || route.spec.Machine != methods[method].Machine {
			t.Errorf("incorrect machine route %s", route.path)
		}
		delete(methods, method)
		if len(methods) == 0 {
			delete(spec.Paths, route.path)
		}
	}
	if len(spec.Paths) != 0 {
		t.Errorf("OpenAPI advertises unregistered paths %v", spec.Paths)
	}
}
