package backend_test

import (
	"slices"
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
	"github.com/hieunyit/webkit/go/module"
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
