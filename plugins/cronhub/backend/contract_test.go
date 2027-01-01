package backend_test

import (
	"net/http"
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
	// Every subscription the plugin registers is declared (an undeclared one marks the plugin failed at load).
	for _, sub := range p.Events() {
		if !module.MatchCapability(manifest.Capabilities.EventsSubscribe, sub.Event) {
			t.Errorf("manifest capabilities.events_subscribe %v does not declare %q", manifest.Capabilities.EventsSubscribe, sub.Event)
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
			Security   *[]any `yaml:"security"`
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
	// The only anonymous routes are the three downloads of the one-line install (capabilities.public_routes). The
	// contract marks them security: [] and gives them no permission.
	publicRoutes := []string{"/cronhub/install.sh", "/cronhub/install/ca.pem", "/cronhub/install/packages/{name}"}
	for _, route := range router.routes {
		methods := spec.Paths[route.path]
		method := strings.ToLower(route.method)
		if route.spec.Public {
			op := methods[method]
			if !slices.Contains(publicRoutes, route.path) || route.method != http.MethodGet || len(route.spec.Perms) != 0 || route.spec.Authenticated ||
				op.Permission != "" || op.Security == nil || len(*op.Security) != 0 {
				t.Fatalf("public route %s %s is not one of the three downloads, or its contract is not security: []", route.method, route.path)
			}
			delete(methods, method)
			if len(methods) == 0 {
				delete(spec.Paths, route.path)
			}
			continue
		}
		if route.spec.Authenticated || len(route.spec.Perms) != 1 {
			t.Fatalf("unprotected route %s", route.path)
		}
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

// Every 4xx/5xx response of the contract is application/problem+json with the shared Problem schema (rule #16).
func TestOpenAPIErrorResponsesAreProblemJSON(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Content map[string]struct {
					Schema struct {
						Ref string `yaml:"$ref"`
					} `yaml:"schema"`
				} `yaml:"content"`
			} `yaml:"responses"`
		} `yaml:"paths"`
		Components struct {
			Schemas map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal((&backend.Plugin{}).OpenAPI(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Problem", "FieldError"} {
		if spec.Components.Schemas[name] == nil {
			t.Errorf("components.schemas.%s missing", name)
		}
	}
	for path, methods := range spec.Paths {
		for method, op := range methods {
			for status, resp := range op.Responses {
				if status[0] != '4' && status[0] != '5' {
					continue
				}
				// net/http writes the 416 of a Range it cannot satisfy as plain text; the three public install routes document it so.
				if status == "416" && (path == "/cronhub/install.sh" || path == "/cronhub/install/ca.pem" || path == "/cronhub/install/packages/{name}") && len(resp.Content) == 1 && resp.Content["text/plain"].Schema.Ref == "" {
					continue
				}
				if got := resp.Content["application/problem+json"].Schema.Ref; got != "#/components/schemas/Problem" || len(resp.Content) != 1 {
					t.Errorf("%s %s %s: error body must be application/problem+json -> Problem, got %v", method, path, status, resp.Content)
				}
			}
		}
	}
}

// The four list endpoints follow the standard keyset contract: page_size / page_token / include_total
// parameters and a next_page_token in the response (rule #17).
func TestOpenAPIListsArePaginated(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name string `yaml:"name"`
				Ref  string `yaml:"$ref"`
			} `yaml:"parameters"`
			Responses map[string]struct {
				Content map[string]struct {
					Schema struct {
						Ref string `yaml:"$ref"`
					} `yaml:"schema"`
				} `yaml:"content"`
			} `yaml:"responses"`
		} `yaml:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal((&backend.Plugin{}).OpenAPI(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"jobs", "runs", "runners", "catalog", "jobs/{id}/revisions"} {
		op := spec.Paths["/cronhub/"+path]["get"]
		var refs []string
		for _, p := range op.Parameters {
			refs = append(refs, p.Ref)
		}
		for _, want := range []string{"PageSize", "PageToken", "IncludeTotal"} {
			if !slices.Contains(refs, "#/components/parameters/"+want) {
				t.Errorf("GET /cronhub/%s lacks the %s parameter", path, want)
			}
		}
		ref := op.Responses["200"].Content["application/json"].Schema.Ref
		schema := spec.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]
		if schema.Properties["next_page_token"] == nil || schema.Properties["total_size"] == nil {
			t.Errorf("GET /cronhub/%s response %s lacks next_page_token / total_size", path, ref)
		}
	}
}
