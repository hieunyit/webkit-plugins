package backend

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	"github.com/hieunyit/plugins/cronhub"
	"github.com/hieunyit/webkit/go/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type statusResponse struct {
	Plugin   string `json:"plugin"`
	Status   string `json:"status"`
	ReadOnly bool   `json:"read_only"`
}

// Plugin implements module.Plugin for CronHub.
type Plugin struct {
	module.Base
	deps module.Deps
}

// Init initializes the CronHub plugin with runtime dependencies.
func (p *Plugin) Init(_ context.Context, d module.Deps) error {
	p.deps = d
	return nil
}

// New constructs the CronHub plugin.
func New() module.Plugin {
	return &Plugin{}
}

// Name returns the plugin identifier.
func (p *Plugin) Name() string {
	return "cronhub"
}

// Manifest returns the embedded plugin.yaml bytes.
func (p *Plugin) Manifest() []byte {
	return cronhub.Manifest
}

// Migrations returns the embedded SQL migrations filesystem.
func (p *Plugin) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic(err)
	}
	return sub
}

// Permissions declares the permissions required by CronHub.
func (p *Plugin) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("cronhub:read", "Xem trạng thái CronHub", "Read CronHub status"),
	}
}

// Routes registers the CronHub HTTP endpoints.
func (p *Plugin) Routes(r module.Router) {
	r.GET(
		"/cronhub/status",
		p.handleStatus,
		module.Require("cronhub:read"),
		module.Summary("Get CronHub read-only status"),
	)
	r.GET(
		"/cronhub/observations",
		p.handleGetObservations,
		module.Require("cronhub:read"),
		module.AnyScope("cronhub."+cronhubScopeKind),
		module.Summary("Get CronHub observations"),
	)
}

func (p *Plugin) handleStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(statusResponse{
		Plugin:   "cronhub",
		Status:   "ok",
		ReadOnly: true,
	})
}
