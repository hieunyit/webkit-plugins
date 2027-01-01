package backend

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"time"

	"github.com/hieunyit/plugins/cronhub"
	"github.com/hieunyit/plugins/cronhub/backend/internal/logstore"
	"github.com/hieunyit/webkit/go/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Job leases (module.JobHandler.Lease, Webkit #183). The per-minute jobs use 20 s; archive_reconcile keeps the default.
const (
	dispatchLease  = 20 * time.Second
	incidentsLease = 20 * time.Second
)

type statusResponse struct {
	Plugin   string `json:"plugin"`
	Status   string `json:"status"`
	ReadOnly bool   `json:"read_only"`
}

// Plugin implements module.Plugin for CronHub.
type Plugin struct {
	module.Base
	deps    module.Deps
	archive *logstore.Service
	// gate bounds the transactions that call into the host while holding a pool connection (txgate.go).
	gate gateState
	// incidentRebuild makes a young process rebuild the incident state tables on every pass (incidents.go).
	incidentRebuild incidentRebuildPolicy
	// install is the runner packages and the installer this build embeds (install.go). Nil means none.
	install *installKit
}

// Init initializes the CronHub plugin with runtime dependencies.
func (p *Plugin) Init(ctx context.Context, d module.Deps) error {
	d.Tx = withAutoPlan(d.Tx)
	p.deps = d
	if d.Log != nil {
		unavailableLog.Store(d.Log)
	}
	p.incidentRebuild.start(p.now())
	if d.Log != nil && p.install != nil && !p.install.Available() {
		// The plugin runs without the one-line install: its routes answer 404 and info says available=false. The error
		// names build files only (keys reason and err are the ones the plugin already logs with).
		d.Log.Info("cronhub: one-line install is unavailable (no runner packages embedded in this build)", "reason", "install_unavailable", "err", p.install.Why())
	}
	p.sizeGate()
	if d.DB == nil || d.Storage == nil || !d.Capabilities.Has("storage") {
		return nil // Control-plane operations use PostgreSQL independently of archive storage.
	}
	objects, err := newStorageObjects(d.Storage)
	if err != nil {
		return err // fail closed: never accept archive writes without the durable deletion fence.
	}
	usage, err := d.Storage.Usage(ctx)
	if err != nil {
		return err
	}
	maxObjectBytes := min(int64(16<<20), usage.MaxObjectBytes)
	quotaBytes := min(int64(1024<<20), usage.QuotaBytes)
	quotaObjects := min(int64(100_000), usage.MaxCount)
	if maxObjectBytes < 1 || quotaBytes < maxObjectBytes || quotaObjects < 1 {
		return module.ErrStorageNotDeclared
	}
	repo, err := logstore.NewPostgresRepository(d.DB)
	if err != nil {
		return err
	}
	p.archive, err = logstore.New(repo, objects, logstore.Limits{
		MaxRawBytes: 64 << 20, MaxObjectBytes: maxObjectBytes, QuotaBytes: quotaBytes,
		QuotaObjects: quotaObjects, PendingTTL: 15 * time.Minute, Retention: ledgerRetention,
	}, func() time.Time {
		if d.Clock != nil {
			return d.Clock.Now().UTC()
		}
		return time.Now().UTC()
	})
	if err != nil {
		return err
	}
	return nil
}

// Jobs reconciles online schedules, archived log objects and the lease renewal ledger, and derives incidents.
func (p *Plugin) Jobs() []module.JobHandler {
	return []module.JobHandler{{
		// Per-minute jobs get a short lease (Webkit renews it every Lease/3 while Handle runs), so a run orphaned by a
		// replica crash is taken over after about 20 s instead of after the 5 min default. dispatch and incidents are
		// idempotent per tick, and incidents takes about 0.1 s per run at 1000 runners.
		Name: "cronhub.dispatch", Schedule: "* * * * *", Handle: p.dispatch, Lease: dispatchLease,
	}, {
		// Left at jobs.lease_duration: the reconcile can be long (object store round trips) and runs every 5 minutes.
		Name: "cronhub.archive_reconcile", Schedule: "*/5 * * * *", Obligation: true, Handle: p.archiveReconcile,
	}, {Name: "cronhub.incidents", Schedule: "* * * * *", Handle: p.incidentJob, Lease: incidentsLease}}
}

// New constructs the CronHub plugin.
func New() module.Plugin {
	return &Plugin{install: loadEmbeddedInstallKit()}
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
	// Default role grants (least privilege): viewer reads status and logs only; editor drafts and runs; owner also
	// approves, publishes, cancels and manages. cronhub:runner is the machine protocol and goes to no human role.
	return []module.Permission{
		module.Perm("cronhub:read", "Xem trạng thái CronHub", "Read CronHub status", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		module.Perm("cronhub:write", "Soạn công việc", "Draft jobs", module.RoleOwner, module.RoleEditor),
		module.Perm("cronhub:approve", "Duyệt công việc", "Approve revisions", module.RoleOwner),
		module.Perm("cronhub:publish", "Phát hành công việc", "Publish revisions", module.RoleOwner),
		module.Perm("cronhub:run", "Chạy công việc", "Run jobs", module.RoleOwner, module.RoleEditor),
		module.Perm("cronhub:cancel", "Hủy lần chạy", "Cancel attempts", module.RoleOwner),
		module.Perm("cronhub:manage", "Quản trị CronHub", "Manage scope settings and runners", module.RoleOwner),
		module.Perm("cronhub:runner", "Chạy tác vụ", "Machine protocol"),
		module.Perm("cronhub:logs", "Xem nhật ký", "Read attempt output", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		// Download exports the stored output as a file, so it is not part of the viewer role (plugin-cronhub.md line 98).
		module.Perm("cronhub:download", "Tải nhật ký", "Download attempt output", module.RoleOwner, module.RoleEditor),
	}
}

// Routes registers the CronHub HTTP endpoints.
func (p *Plugin) Routes(r module.Router) {
	r.GET(
		"/cronhub/status",
		p.handleStatus,
		module.Require("cronhub:read"),
		module.AnyScope("cronhub."+cronhubScopeKind),
		module.Summary("Get CronHub plugin status"),
	)
	r.GET(
		"/cronhub/observations",
		p.handleGetObservations,
		module.Require("cronhub:read"),
		module.AnyScope("cronhub."+cronhubScopeKind),
		module.Summary("Get CronHub observations"),
	)
	r.GET(
		"/cronhub/scopes",
		p.listScopes,
		module.Require("cronhub:read"),
		module.AnyScope("cronhub."+cronhubScopeKind),
		module.Summary("List workspaces the caller can read"),
	)
	p.controlReads(r)
	p.controlWrites(r)
	p.machineRoutes(r)
	p.installRoutes(r)
}

// Settings declares the plugin-wide settings (install_settings.go).
func (p *Plugin) Settings() []module.SettingDef {
	return installSettings()
}

func (p *Plugin) handleStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(statusResponse{
		Plugin:   "cronhub",
		Status:   "ok",
		ReadOnly: p.deps.Human == nil || p.deps.Machines == nil || p.deps.Tx == nil || p.deps.Audit == nil,
	})
}
