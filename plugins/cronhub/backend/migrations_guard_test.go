package backend_test

import (
	"testing"

	"github.com/hieunyit/plugins/cronhub/backend"
	"github.com/hieunyit/webkit/go/testkit"
)

// plugins/AGENTS.md: run the server's migration guard (own schema only, no DO/EXECUTE/GRANT/core.*) without a database.
func TestPluginMigrationsPassServerGuard(t *testing.T) {
	testkit.CheckPluginMigrations(t, backend.New())
}
